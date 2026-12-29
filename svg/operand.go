package svg

import (
	"github.com/itsubaki/qasm/value"
)

func isScalarBit(v any) bool {
	switch v := v.(type) {
	case value.Bit:
		return true
	case runtimeValue:
		return v.kind == "bit" && v.array == nil && v.width == value.Unsized && !v.dynamicWidth
	}

	return false
}

// Normalize the types that the executor reads from classical registers.
// Keep the encoding of scalar bits and machine-sized angles.
func runtimeOperand(v any) runtimeValue {
	src, ok := v.(runtimeValue)
	if !ok {
		if isScalarBit(v) {
			return runtimeValue{
				kind:  "bit",
				width: value.Unsized,
			}
		}

		kind, width := value.OperandType(v)
		return runtimeValue{
			kind:  kind,
			width: width,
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
	}
}

func inferred(t value.Type, err error) (runtimeValue, error) {
	return runtimeValue{
		kind:         t.Kind,
		width:        t.Width,
		dynamicWidth: t.DynamicWidth,
	}, err
}

func runtimeUnary(op string, src runtimeValue) (runtimeValue, error) {
	return inferred(value.UnaryType(op, src.scalar()))
}

func operand(v any) value.Operand {
	out := value.Operand{Type: runtimeOperand(v).scalar()}
	if isStatic(v) {
		out.Constant = v
	}

	return out
}

func runtimeBinary(op string, left, right any) (runtimeValue, error) {
	return inferred(value.BinaryType(op, operand(left), operand(right)))
}
