package svg

import (
	"slices"

	"github.com/itsubaki/qasm/internal/value"
)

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
	if err != nil || op != "~" || !dst.isBitVector() {
		return dst, err
	}

	dst.bits = slices.Clone(src.bits)
	for i, item := range dst.bits {
		if bit, ok := item.(value.Bit); ok {
			dst.bits[i] = !bit
		}
	}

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
	if err != nil || !dst.isBitVector() || dst.dynamicWidth {
		return dst, err
	}

	switch op {
	case "&", "|", "^":
		a, b := knownBits(left), knownBits(right)
		if a == nil && b == nil {
			return dst, nil
		}

		items := make([]any, dst.width)
		for i := range items {
			items[i], err = binaryBit(op, a, b, i)
			if err != nil {
				return nil, err
			}
		}

		return packBits(items), nil
	}

	return dst, nil
}

// A zero mask determines AND and a one mask determines OR, even if
// the other bit is measured. XOR always needs both inputs.
func binaryBit(op string, a, b []any, i int) (any, error) {
	var x, y any
	if a != nil {
		x = a[i]
	}

	if b != nil {
		y = b[i]
	}

	if op == "&" && (x == value.Bit(false) || y == value.Bit(false)) {
		return value.Bit(false), nil
	}

	if op == "|" && (x == value.Bit(true) || y == value.Bit(true)) {
		return value.Bit(true), nil
	}

	left, knownLeft := x.(value.Bit)
	right, knownRight := y.(value.Bit)
	if knownLeft && knownRight {
		return value.Binary(op, left, right)
	}

	return runtimeValue{
		kind:  "bit",
		width: value.Unsized,
	}, nil
}
