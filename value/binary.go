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
	switch operator {
	case "<", "<=", ">", ">=":
		a, aBit := left.(Bit)
		b, bBit := right.(Bit)
		if aBit && bBit {
			return binary(operator, []bool{bool(a)}, []bool{bool(b)})
		}
	case "&", "|", "^":
		if a, ok := left.(Bit); ok {
			if b, ok := right.([]bool); ok && len(b) == 1 {
				left = []bool{bool(a)}
			}
		}
		if b, ok := right.(Bit); ok {
			if a, ok := left.([]bool); ok && len(a) == 1 {
				right = []bool{bool(b)}
			}
		}
	case "**":
		for _, operand := range []any{left, right} {
			switch operand.(type) {
			case Bit, []bool, *angle.Angle, bool:
				return nil, fmt.Errorf("invalid exponentiation operand %T", operand)
			}
		}
	}

	_, leftSized := left.(sizedInteger)
	_, rightSized := right.(sizedInteger)
	l, lw := integerOperand(left)
	r, rw := integerOperand(right)
	if _, ok := r.(*angle.Angle); ok && operator == "/" && lw > 0 {
		return nil, fmt.Errorf("cannot divide an integer by an angle")
	}
	// Keep angle arithmetic in the encoded domain, including comparisons.
	if a, ok := l.(*angle.Angle); ok {
		if b, ok := r.(*angle.Angle); ok {
			width := max(a.Bits, b.Bits)
			x := a.K << (width - a.Bits)
			y := b.K << (width - b.Bits)
			switch operator {
			case "+":
				return encodedAngle(width, x+y), nil
			case "-":
				return encodedAngle(width, x-y), nil
			case "/":
				if y == 0 {
					return nil, fmt.Errorf("division by zero")
				}
				return CastOperand(x/y, "uint", int(width))
			case "<", "<=", ">", ">=", "==", "!=":
				return binary(operator, x, y)
			}
		}
		if operator == "/" && rw > 0 {
			divisor, unsigned := r.(uint)
			if !unsigned {
				n, _ := Integer(r)
				if n < 0 {
					return nil, fmt.Errorf("negative angle divisor")
				}
				divisor = uint(n)
			}
			if divisor == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return encodedAngle(a.Bits, a.K/divisor), nil
		}
	}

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
	if bit, ok := result.(bool); ok {
		switch operator {
		case "&", "|", "^", "<<", ">>":
			_, leftBit := left.(Bit)
			_, rightBit := right.(Bit)
			if leftBit || rightBit {
				return Bit(bit), nil
			}
		}
	}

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
	case Bit:
		return bool(n), 0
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
	switch operator {
	case "&", "|", "^":
		a, leftAngle := left.(*angle.Angle)
		b, rightAngle := right.(*angle.Angle)
		if leftAngle && rightAngle {
			if a.Bits != b.Bits {
				return nil, fmt.Errorf("angle width mismatch: %d and %d", a.Bits, b.Bits)
			}

			k, err := binary(operator, a.K, b.K)
			if err != nil {
				return nil, err
			}

			return encodedAngle(a.Bits, k.(uint)), nil
		}
	}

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
		return encodedAngle(a.Bits, a.K*uint(n))
	case int64:
		return encodedAngle(a.Bits, a.K*uint(n))
	case uint:
		return encodedAngle(a.Bits, a.K*uint(n))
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

	return power, nil
}
