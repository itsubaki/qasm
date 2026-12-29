package svg

import "github.com/itsubaki/qasm/internal/value"

// Normalize the types that the executor reads from classical registers.
// Keep the encoding of scalar bits and machine-sized angles.
func runtimeOperand(v any) runtimeValue {
	src, ok := v.(runtimeValue)
	if !ok {
		typ := value.OperandOf(v)
		return runtimeValue{
			kind:  typ.Kind,
			width: typ.Width,
		}
	}

	if src.isBitArray() {
		width := src.array.shape[0]
		return runtimeValue{
			kind:         "bit",
			width:        width,
			dynamicWidth: width == value.Unsized,
		}
	}

	if src.kind == "angle" && src.array == nil && src.width == value.Unsized && !src.dynamicWidth {
		src.width = value.DefaultAngleWidth
	}

	return src
}

func (v runtimeValue) scalar() value.Type {
	if v.array != nil {
		return value.Type{
			Kind:  "array",
			Width: value.Unsized,
		}
	}

	return value.Type{
		Kind:         v.kind,
		Width:        v.width,
		DynamicWidth: v.dynamicWidth,
		MayFloat:     v.mayFloat,
	}
}

func inferred(t value.Type, err error) (runtimeValue, error) {
	return runtimeValue{
		kind:         t.Kind,
		width:        t.Width,
		dynamicWidth: t.DynamicWidth,
		mayFloat:     t.MayFloat,
	}, err
}

func runtimeUnary(op string, src runtimeValue) (runtimeValue, error) {
	dst, err := inferred(value.UnaryType(op, src.scalar()))
	if err != nil || op != "~" {
		return dst, err
	}

	dst.bits = src.bits.invert()
	return dst, nil
}

func operand(v any) value.Operand {
	out := value.Operand{Type: runtimeOperand(v).scalar()}
	if isStatic(v) {
		out.Constant = v
	}

	return out
}

func runtimeBinary(op string, left, right any) (any, error) {
	dst, err := inferred(value.BinaryType(op, operand(left), operand(right)))
	if err != nil || dst.dynamicWidth || dst.mayFloat {
		return dst, err
	}

	width := dst.width
	if dst.scalar().ScalarBit() {
		width = 1
	} else if !dst.isBitVector() && !dst.isWord() {
		return dst, nil
	}

	switch op {
	case "&", "|", "^":
		a, b := knownBits(left), knownBits(right)
		if a == nil && b == nil {
			return dst, nil
		}

		// Do not assume bit positions survive integer promotion.
		if a != nil && len(a) != width || b != nil && len(b) != width {
			return dst, nil
		}

		dst.bits = make(bits, width)
		for i := range dst.bits {
			dst.bits[i] = a.at(i).binary(op, b.at(i))
		}
	case "<<", ">>":
		if !isStatic(right) {
			return dst, nil
		}

		n, err := value.ShiftCount(right)
		if err != nil {
			return nil, err
		}

		dst.bits = knownBits(left).shift(width, n, op == "<<", dst.kind == "int")
	default:
		return dst, nil
	}

	if dst.scalar().ScalarBit() {
		return dst.bits[0].scalar(), nil
	}

	encoded := dst.bits.pack()
	if dst.isBitVector() {
		return encoded, nil
	}

	if isStatic(encoded) {
		return value.CastOperand(encoded, dst.kind, dst.width)
	}

	return dst, nil
}
