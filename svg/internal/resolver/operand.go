package resolver

import "github.com/itsubaki/qasm/internal/value"

// Normalize the types that the executor reads from classical registers.
// Keep the encoding of scalar bits and machine-sized angles.
func runtimeOperand(v any) runtimeValue {
	src, ok := v.(runtimeValue)
	if !ok {
		return runtimeValue{typ: value.OperandOf(v)}
	}

	if src.isBitArray() {
		return runtimeVector(src.array.shape[0])
	}

	if src.typ.Kind == "angle" && src.array == nil && src.typ.Width == value.Unsized && !src.typ.DynamicWidth {
		src.typ.Width = value.DefaultAngleWidth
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

	return v.typ
}

func inferred(t value.Type, err error) (runtimeValue, error) {
	return runtimeValue{typ: t}, err
}

func runtimeUnary(op string, src runtimeValue) (any, error) {
	dst, err := inferred(value.UnaryType(op, src.scalar()))
	if err != nil {
		return dst, err
	}

	switch op {
	case "!":
		if b, known, err := knownBoolean(src); err != nil {
			return nil, err
		} else if known {
			return !b, nil
		}
	case "+":
		dst.knownValue = src.knownValue
	case "-":
		if src.isNonzero() {
			dst.nonzero = nonzeroSet{}
		}
	case "~":
		dst.bits = src.bits.invert()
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

func operandBits(v any, width int) knownValue {
	b := knowledge(v)
	t := runtimeOperand(v).scalar()
	if t.CanBeInteger() {
		return b.resize(t.IntegerWidth(), width, t.Kind == "int")
	}

	return b
}

func runtimeBinary(op string, left, right any) (any, error) {
	dst, err := inferred(value.BinaryType(op, operand(left), operand(right)))
	if err != nil || dst.typ.DynamicWidth || dst.typ.MayFloat {
		return dst, err
	}

	// eval.Binary only evaluates the right side when it determines the result.
	if op == "&&" || op == "||" {
		b, known, err := knownBoolean(right)
		if known || err != nil {
			return b, err
		}

		return dst, nil
	}

	if op == "==" || op == "!=" {
		if isStatic(left) {
			left, right = right, left
		}

		if src, ok := left.(runtimeValue); ok && src.canBeInteger() && src.isNonzero() {
			if n, err := value.Integer(right); err == nil && n == 0 {
				return op == "!=", nil
			}
		}
	}

	width := dst.typ.Width
	if dst.scalar().ScalarBit() {
		width = 1
	} else if dst.canBeInteger() {
		width = dst.scalar().IntegerWidth()
	} else if !dst.isBitVector() && !dst.isWord() {
		return dst, nil
	}

	switch op {
	case "&", "|", "^":
		a, b := operandBits(left, width), operandBits(right, width)
		if a.bits == nil && b.bits == nil && a.nonzero == nil && b.nonzero == nil {
			return dst, nil
		}

		dst.bits = make(bits, width)
		for i := range dst.bits {
			dst.bits[i] = a.bits.at(i).binary(op, b.bits.at(i))
		}

		dst.nonzero = a.nonzero.masked(op, b.bits)
		if dst.nonzero == nil {
			dst.nonzero = b.nonzero.masked(op, a.bits)
		}
	case "<<", ">>":
		if !isStatic(right) {
			return dst, nil
		}

		n, err := value.ShiftCount(right)
		if err != nil {
			return nil, err
		}

		if n == 0 {
			dst.knownValue = knowledge(left)
			return dst.resolveBits()
		}

		k := knowledge(left)
		dst.bits = k.bits.shift(width, n, op == "<<", dst.typ.Kind == "int")
		delta := int(min(n, uint64(width)))
		if op == "<<" {
			delta = -delta
		}

		dst.nonzero = k.nonzero.offset(width, delta)
	default:
		return dst, nil
	}

	return dst.resolveBits()
}
