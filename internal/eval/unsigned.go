package eval

import (
	"fmt"
	"math"
)

type sized struct {
	n     uint
	width int
}

// newUnsigned truncates n to the declared width. Native uint already has the full width.
func newUnsigned(n uint, width int) any {
	if width == 64 {
		return n
	}

	return sized{n: n & ((uint(1) << width) - 1), width: width}
}

// Unwrap returns the underlying value for conversions and result snapshots.
func Unwrap(v any) any {
	if x, ok := v.(sized); ok {
		return x.n
	}
	return v
}

func width(v any) int {
	switch x := v.(type) {
	case sized:
		return x.width
	case uint:
		return 64
	}
	return 0
}

// unsignedResult restores the width of an unsigned expression before its next use.
// A shift count or exponent does not widen the left operand.
func unsignedResult(result, left, right any, op string) any {
	n, ok := result.(uint)
	if !ok {
		return result
	}

	bits := width(left)
	if op != "<<" && op != ">>" && op != "**" {
		bits = max(bits, width(right))
	}
	if bits == 0 {
		return n
	}
	return newUnsigned(n, bits)
}

// CastInteger applies the declared width without rounding integer values through float64.
func CastInteger(val any, width int, unsigned bool) (any, error) {
	if width < 1 || width > 64 {
		return nil, fmt.Errorf("unsupported integer width %d", width)
	}

	var bits uint64
	switch val := Unwrap(val).(type) {
	case int64:
		bits = uint64(val)
	case uint:
		bits = uint64(val)
	case []bool:
		for _, bit := range val {
			bits <<= 1
			if bit {
				bits++
			}
		}
	default:
		n, err := Number(val)
		if err != nil {
			return nil, err
		}
		if n < math.MinInt64 || n >= math.Exp2(64) {
			return nil, fmt.Errorf("integer out of range")
		}

		if n < 0 {
			bits = uint64(int64(n))
		} else {
			bits = uint64(n)
		}
	}

	if unsigned {
		return newUnsigned(uint(bits), width), nil
	}

	bits &= math.MaxUint64 >> (64 - width)
	if width < 64 && bits&(1<<(width-1)) != 0 {
		bits |= math.MaxUint64 << width
	}

	return int64(bits), nil
}
