// Package eval implements classical operations shared by compilation, lowering and execution.
package eval

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/value"
)

func Number(val any) (float64, error) {
	switch val := Unwrap(val).(type) {
	case *angle.Angle:
		return val.Radian(), nil
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return 0, fmt.Errorf("non-finite number")
		}

		return val, nil
	case int:
		return float64(val), nil
	case int64:
		return float64(val), nil
	case uint:
		return float64(val), nil
	case bool:
		if val {
			return 1, nil
		}

		return 0, nil
	case []bool:
		var n float64
		for _, bit := range val {
			n *= 2
			if bit {
				n++
			}
		}

		return n, nil
	default:
		return 0, fmt.Errorf("expected a number, got %T", val)
	}
}

func Integer(val any) (int64, error) {
	switch val := Unwrap(val).(type) {
	case int64:
		return val, nil
	case int:
		return int64(val), nil
	case uint:
		if val > math.MaxInt64 {
			return 0, fmt.Errorf("integer out of range")
		}

		return int64(val), nil
	default:
		return 0, fmt.Errorf("expected an integer, got %T", val)
	}
}

func Boolean(val any) (bool, error) {
	if val, ok := val.(bool); ok {
		return val, nil
	}

	if bits, ok := val.([]bool); ok {
		return slices.Contains(bits, true), nil
	}

	n, err := Number(val)
	return n != 0, err
}

func Unary(operand any, operator string) (any, error) {
	if phase, ok := operand.(*angle.Angle); ok {
		switch operator {
		case "+":
			return phase, nil
		case "-":
			return phase.Neg(), nil
		case "~":
			return angle.FromBits(phase.Bits, ^phase.K), nil
		}

		operand = phase.Radian()
	}

	v := value.New(Unwrap(operand))
	var result *value.Value
	var err error
	switch operator {
	case "+":
		result, err = v.Positive()
	case "-":
		result, err = v.Negative()
	case "!":
		result, err = v.BoolNot()
	case "~":
		result, err = v.BitNot()
	default:
		return nil, fmt.Errorf("unsupported unary operator %q", operator)
	}

	if err != nil {
		return nil, err
	}

	return unsignedResult(result.Value(), operand, nil, operator), nil
}

func Binary(left, right any, operator string) (any, error) {
	result, err := binaryValues(Unwrap(left), Unwrap(right), operator)
	if err != nil {
		return nil, err
	}

	return unsignedResult(result, left, right, operator), nil
}

// Nonnegative integer literals use int64 until promoted.
func angleFactor(v any) (uint, bool) {
	switch n := v.(type) {
	case uint:
		return n, true
	case int64:
		return uint(n), n >= 0
	}

	return 0, false
}

func binaryValues(left, right any, operator string) (any, error) {
	if phase, ok := left.(*angle.Angle); ok {
		if operator == "<<" || operator == ">>" {
			n, ok := angleFactor(right)
			if !ok {
				return nil, fmt.Errorf("angle shift requires a nonnegative integer count")
			}

			if operator == "<<" {
				return angle.FromBits(phase.Bits, phase.K<<n), nil
			}

			return angle.FromBits(phase.Bits, phase.K>>n), nil
		}

		if other, ok := right.(*angle.Angle); ok {
			switch operator {
			case "&", "|", "^":
				if phase.Bits != other.Bits {
					return nil, fmt.Errorf("bitwise angles have different widths: %d and %d", phase.Bits, other.Bits)
				}

				switch operator {
				case "&":
					return angle.FromBits(phase.Bits, phase.K&other.K), nil
				case "|":
					return angle.FromBits(phase.Bits, phase.K|other.K), nil
				default:
					return angle.FromBits(phase.Bits, phase.K^other.K), nil
				}
			case "+":
				return phase.Add(other), nil
			case "-":
				return phase.Sub(other), nil
			case "*":
				return nil, fmt.Errorf("cannot multiply two angles")
			case "/":
				if other.K == 0 {
					return nil, fmt.Errorf("division by zero")
				}
				bits := max(phase.Bits, other.Bits)
				quotient := phase.Resize(bits).K / other.Resize(bits).K
				return newUnsigned(quotient, int(bits)), nil
			case "==", "!=", "<", "<=", ">", ">=":
				return Binary(int64(phase.Compare(other)), int64(0), operator)
			}
		}

		if n, ok := angleFactor(right); ok {
			switch operator {
			case "*":
				return phase.Mul(n), nil
			case "/":
				return phase.Div(n)
			}
		}

		left = phase.Radian()
	}

	if phase, ok := right.(*angle.Angle); ok {
		if operator == "/" {
			switch left.(type) {
			case int, int64, uint:
				return nil, fmt.Errorf("cannot divide an integer by an angle")
			}
		}

		if n, ok := angleFactor(left); ok && operator == "*" {
			return phase.Mul(n), nil
		}

		right = phase.Radian()
	}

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

	if operator == "==" || operator == "!=" {
		if _, ok := left.([]bool); ok {
			if bits, ok := right.([]bool); ok {
				return reflect.DeepEqual(left, bits) == (operator == "=="), nil
			}

			n, err := BitInteger(left.([]bool))
			if err != nil {
				return nil, err
			}

			left = n
		}

		if _, ok := right.([]bool); ok {
			n, err := BitInteger(right.([]bool))
			if err != nil {
				return nil, err
			}

			right = n
		}
	}

	if operator == "==" || operator == "!=" {
		if x, ok := left.(bool); ok {
			if _, ok := right.(bool); !ok {
				left = int64(0)
				if x {
					left = int64(1)
				}
			}
		}

		if x, ok := right.(bool); ok {
			if _, ok := left.(bool); !ok {
				right = int64(0)
				if x {
					right = int64(1)
				}
			}
		}
	}

	if _, ok := left.(uint); ok {
		if n, ok := right.(int64); ok && n >= 0 {
			right = uint(n)
		}
	}

	if _, ok := right.(uint); ok {
		if n, ok := left.(int64); ok && n >= 0 {
			left = uint(n)
		}
	}

	a, b := value.New(left), value.New(right)
	switch operator {
	case "+":
		result, err := a.Add(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "-":
		result, err := a.Sub(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "*":
		result, err := a.Mul(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "/", "%":
		if n, err := Number(right); err == nil && n == 0 {
			return nil, fmt.Errorf("division by zero")
		}

		if operator == "/" {
			result, err := a.Div(b)
			if err != nil {
				return nil, err
			}

			return result.Value(), nil
		}

		result, err := a.Mod(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "**":
		switch x := left.(type) {
		case int64:
			if y, ok := right.(int64); ok && y >= 0 {
				return value.Pow(x, y), nil
			}
		case uint:
			if y, ok := right.(uint); ok {
				return value.Pow(x, y), nil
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
	case "==":
		result, err := a.Eq(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "!=":
		result, err := a.NotEq(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "<":
		result, err := a.LessThan(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "<=":
		result, err := a.LessThanOrEqual(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case ">":
		result, err := a.GreaterThan(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case ">=":
		result, err := a.GreaterThanOrEqual(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "&":
		result, err := a.BitAnd(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "|":
		result, err := a.BitOr(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "^":
		result, err := a.BitXor(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case "<<":
		result, err := a.ShiftLeft(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	case ">>":
		result, err := a.ShiftRight(b)
		if err != nil {
			return nil, err
		}

		return result.Value(), nil
	default:
		return nil, fmt.Errorf("unsupported binary operator %q", operator)
	}
}

// CastAngle preserves the encoded fraction when converting between widths.
func CastAngle(val any, size int) (*angle.Angle, error) {
	if size < 1 || size > 64 {
		return nil, fmt.Errorf("unsupported angle width %d", size)
	}

	if bits, ok := val.([]bool); ok {
		if len(bits) != size {
			return nil, fmt.Errorf("bit to angle width mismatch: got=%d, want=%d", len(bits), size)
		}

		encoded, err := BitInteger(bits)
		if err != nil {
			return nil, err
		}

		return angle.FromBits(uint(size), encoded), nil
	}

	if phase, ok := val.(*angle.Angle); ok {
		return phase.Resize(uint(size)), nil
	}

	n, err := Number(val)
	if err != nil {
		return nil, err
	}

	return angle.New(uint(size), n), nil
}

// ParseBitString decodes a bit string in most-significant-bit order.
func ParseBitString(text string) ([]bool, error) {
	var bits []bool
	for _, char := range strings.Trim(text, "\"") {
		switch char {
		case '0', '1':
			bits = append(bits, char == '1')
		case '_':
		default:
			return nil, fmt.Errorf("invalid bitstring %q", text)
		}
	}

	return bits, nil
}

// CastBits converts an integer or a bit array to a register of the given size.
func CastBits(val any, size int) ([]bool, error) {
	if size < 0 {
		return nil, fmt.Errorf("invalid bit width %d", size)
	}

	bits := make([]bool, size)
	if val == nil {
		return bits, nil
	}

	if src, ok := val.([]bool); ok {
		if len(src) != size {
			return nil, fmt.Errorf("bit array size mismatch: got=%d, want=%d", len(src), size)
		}

		copy(bits, src)
		return bits, nil
	}

	var n uint64
	if unsigned, ok := val.(uint); ok {
		n = uint64(unsigned)
	} else {
		signed, err := Integer(val)
		if err != nil {
			return nil, err
		}
		n = uint64(signed)
	}

	for i := range size {
		bits[size-1-i] = i < 64 && (n>>i)&1 != 0
	}

	return bits, nil
}

func BitInteger(bits []bool) (uint, error) {
	if len(bits) > 64 {
		return 0, fmt.Errorf("bit register exceeds 64-bit numeric capacity")
	}

	var n uint
	for _, bit := range bits {
		n <<= 1
		if bit {
			n++
		}
	}

	return n, nil
}
