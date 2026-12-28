package value

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/qasm/angle"
)

// Binary evaluates an operator on two values. Callers handle short-circuit
// evaluation before evaluating the right operand of && or ||.
func Binary(operator string, left, right any) (any, error) {
	_, leftSized := left.(sizedInteger)
	_, rightSized := right.(sizedInteger)
	l, lw := integerOperand(left)
	r, rw := integerOperand(right)
	if operator == "**" {
		if n, err := Integer(r); err == nil && n < 0 {
			return power(l, r)
		}
	}

	width := max(lw, rw)
	if operator == "<<" || operator == ">>" {
		width = lw
		if phase, ok := l.(*angle.Angle); ok {
			k, err := binary(operator, phase.K, r)
			if err != nil {
				return nil, err
			}

			return encodedAngle(phase.Bits, k.(uint)), nil
		}
	} else if lw > 0 && rw > 0 {
		// A wider signed type represents every value of the unsigned
		// operand. Otherwise convert both to the unsigned width.
		if u, ok := l.(uint); ok {
			if _, unsigned := r.(uint); !unsigned {
				l, r = mixedIntegers(u, lw, r, rw)
			}
		} else if u, ok := r.(uint); ok {
			r, l = mixedIntegers(u, rw, l, lw)
		}
	}

	result, err := binary(operator, l, r)
	if err != nil || width == 0 || (!leftSized && !rightSized) {
		return result, err
	}

	return sizedResult(result, width)
}

func sizedResult(result any, width int) (any, error) {
	switch result.(type) {
	case uint:
		return CastOperand(result, "uint", width)
	case int64:
		return CastOperand(result, "int", width)
	default:
		return result, nil
	}
}

func integerOperand(v any) (any, int) {
	switch n := v.(type) {
	case sizedInteger:
		return n.value, n.width
	case int, int64, uint:
		return n, 64
	default:
		return v, 0
	}
}

func mixedIntegers(u uint, uw int, signed any, nw int) (any, any) {
	n, _ := Integer(signed)
	if nw > uw {
		return int64(u), n
	}

	return u, uint(n) & (1<<uw - 1)
}

func binary(operator string, left, right any) (any, error) {
	if result := binaryAngle(operator, left, right); result != nil {
		return result, nil
	}

	left, right = angleToRadians(left), angleToRadians(right)
	if operator == "&&" || operator == "||" {
		a, err := Boolean(left)
		if err != nil {
			return nil, err
		}

		b, err := Boolean(right)
		if err != nil {
			return nil, err
		}

		if operator == "&&" {
			return a && b, nil
		}

		return a || b, nil
	}

	if a, ok := left.([]bool); ok {
		if b, ok := right.([]bool); ok {
			switch operator {
			case "==", "!=":
				return slices.Equal(a, b) == (operator == "=="), nil
			case "<", "<=", ">", ">=":
				if len(a) != len(b) {
					return nil, fmt.Errorf("bit comparison requires equal widths")
				}

				// Registers store the most significant bit first. Compare
				// directly so vectors wider than a machine word work too.
				order := slices.CompareFunc(a, b, func(x, y bool) int {
					if x == y {
						return 0
					}
					if x {
						return 1
					}

					return -1
				})

				left, right = order, 0
			}
		}
	}

	if operator == "==" || operator == "!=" {
		var err error
		left, err = comparisonValue(left)
		if err != nil {
			return nil, err
		}

		right, err = comparisonValue(right)
		if err != nil {
			return nil, err
		}

		// Equality can introduce an unsigned value from a bit vector.
		if _, ok := left.(uint); ok {
			right = promoteUnsigned(right)
		}

		if _, ok := right.(uint); ok {
			left = promoteUnsigned(left)
		}
	}

	a, b := New(left), New(right)
	var result *Value
	var err error
	switch operator {
	case "+":
		result, err = a.Add(b)
	case "-":
		result, err = a.Sub(b)
	case "*":
		result, err = a.Mul(b)
	case "/", "%":
		if n, err := Number(right); err == nil && n == 0 {
			return nil, fmt.Errorf("division by zero")
		}

		if operator == "/" {
			result, err = a.Div(b)
		} else {
			result, err = a.Mod(b)
		}
	case "**":
		return power(left, right)
	case "==":
		result, err = a.Eq(b)
	case "!=":
		result, err = a.NotEq(b)
	case "<":
		result, err = a.LessThan(b)
	case "<=":
		result, err = a.LessThanOrEqual(b)
	case ">":
		result, err = a.GreaterThan(b)
	case ">=":
		result, err = a.GreaterThanOrEqual(b)
	case "&":
		result, err = a.BitAnd(b)
	case "|":
		result, err = a.BitOr(b)
	case "^":
		result, err = a.BitXor(b)
	case "<<":
		result, err = a.ShiftLeft(b)
	case ">>":
		result, err = a.ShiftRight(b)
	default:
		return nil, fmt.Errorf("unsupported binary operator %q", operator)
	}

	if err != nil {
		return nil, err
	}

	return result.Value(), nil
}

// binaryAngle returns nil when the operator uses ordinary numeric promotion.
func binaryAngle(op string, left, right any) *angle.Angle {
	a, _ := left.(*angle.Angle)
	b, _ := right.(*angle.Angle)
	if a != nil && b != nil {
		width := max(a.Bits, b.Bits)
		switch op {
		case "+":
			return angle.New(width, a.Radian()+b.Radian())
		case "-":
			return angle.New(width, a.Radian()-b.Radian())
		}
	}

	if op != "*" {
		return nil
	}

	if a == nil {
		a, right = b, left
	}

	if a == nil {
		return nil
	}

	switch n := right.(type) {
	case int:
		return angle.New(a.Bits, a.Radian()*float64(n))
	case int64:
		return angle.New(a.Bits, a.Radian()*float64(n))
	case uint:
		return angle.New(a.Bits, a.Radian()*float64(n))
	}

	return nil
}

func promoteUnsigned(v any) any {
	switch n := v.(type) {
	case int:
		if n >= 0 {
			return uint(n)
		}
	case int64:
		if n >= 0 {
			return uint(n)
		}
	}
	return v
}

func comparisonValue(v any) (any, error) {
	switch v := v.(type) {
	case []bool:
		return bitInteger(v)
	case bool:
		if v {
			return int64(1), nil
		}
		return int64(0), nil
	default:
		return v, nil
	}
}

func power(left, right any) (any, error) {
	if x, ok := left.(uint); ok {
		if y, ok := right.(uint); ok {
			if y == 0 {
				return uint(1), nil
			}

			return Pow(x, y), nil
		}
	}

	if x, ok := left.(int64); ok {
		if y, ok := right.(int64); ok && y >= 0 {
			if y == 0 {
				return int64(1), nil
			}

			return Pow(x, y), nil
		}
	}

	x, err := Number(left)
	if err != nil {
		return nil, err
	}

	y, err := Number(right)
	if err != nil {
		return nil, err
	}

	power := math.Pow(x, y)
	if math.IsNaN(power) || math.IsInf(power, 0) {
		return nil, fmt.Errorf("invalid power")
	}

	if _, ok := left.(int64); ok && y >= 0 && math.Trunc(y) == y && power < math.MaxInt64 && power >= math.MinInt64 {
		return int64(power), nil
	}

	return power, nil
}
