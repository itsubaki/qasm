package value

import (
	"fmt"

	"github.com/itsubaki/qasm/angle"
)

// Unary evaluates a unary operator on an already evaluated operand.
func Unary(op string, operand any) (any, error) {
	if n, ok := operand.(sizedInteger); ok {
		result, err := Unary(op, n.value)
		if err != nil {
			return nil, err
		}

		return sizedResult(result, n.width)
	}

	if a, ok := operand.(*angle.Angle); ok {
		switch op {
		case "+":
			return a, nil
		case "-":
			return angle.New(a.Bits, -a.Radian()), nil
		}

		operand = a.Radian()
	}

	v := New(operand)
	var result *Value
	var err error
	switch op {
	case "+":
		result, err = v.Positive()
	case "-":
		result, err = v.Negative()
	case "!":
		result, err = v.BoolNot()
	case "~":
		result, err = v.BitNot()
	default:
		return nil, fmt.Errorf("unsupported unary operator %q", op)
	}

	if err != nil {
		return nil, err
	}

	return result.Value(), nil
}
