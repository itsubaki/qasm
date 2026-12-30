package value

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/angle"
)

// Unsized distinguishes a scalar type with no explicit width from a zero width.
const Unsized = -1

// Literal decodes a scalar literal or a quoted bit string.
func Literal(kind string, v any) (any, error) {
	switch kind {
	case "":
		return v, nil
	case "bitstring":
		text, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("invalid bitstring %T", v)
		}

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
	default:
		return nil, fmt.Errorf("unsupported literal kind %q", kind)
	}
}

func angleToRadians(v any) any {
	if a, ok := v.(*angle.Angle); ok {
		return a.Radian()
	}

	return v
}

// Number converts a scalar or bit vector to a numeric value.
func Number(val any) (float64, error) {
	switch val := angleToRadians(Unwrap(val)).(type) {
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
		// Round once, after collecting all significant bits. Rounding each
		// prefix to float64 loses low bits that can break a tie.
		if len(val) <= 64 {
			n, err := bitInteger(val)
			return float64(n), err
		}

		var n big.Int
		for i, bit := range val {
			if bit {
				position := len(val) - 1 - i
				if position >= 1024 {
					return math.Inf(1), nil
				}

				n.SetBit(&n, position, 1)
			}
		}

		result, _ := n.Float64()
		return result, nil
	default:
		return 0, fmt.Errorf("expected a number, got %T", val)
	}
}

// Integer requires an integer representable as int64.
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

// Boolean reports whether a scalar or bit vector is nonzero.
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

// Keep integer widths during expression evaluation. Public results still
// expose ordinary int64 and uint values.
type sizedInteger struct {
	value any
	width int
}

// Bit preserves the one-bit encoding of scalar bit operands during evaluation.
type Bit bool

// Unsized integer operands use the same width for casts and arithmetic.
const defaultIntegerWidth = 64

// DefaultAngleWidth is the precision used for machine-sized angle operands.
const DefaultAngleWidth = 64

// OperandOf keeps the distinction between a scalar bit and a boolean.
func OperandOf(v any) Type {
	kind, width := OperandType(v)
	if _, bit := v.(Bit); bit {
		kind = "bit"
	}

	return Type{
		Kind:  kind,
		Width: width,
	}
}

// CastOperand preserves scalar bits, integer widths and angle encodings for subsequent operators.
func CastOperand(val any, kind string, width int) (any, error) {
	if kind == "angle" && width == Unsized {
		width = DefaultAngleWidth
	}

	v, err := cast(val, kind, width, true)
	if err != nil {
		return nil, err
	}

	switch {
	case kind == "bit" && width == Unsized:
		return Bit(v.(bool)), nil
	case (kind == "int" || kind == "uint") && width != Unsized:
		return sizedInteger{
			value: v,
			width: width,
		}, nil
	default:
		return v, nil
	}
}

// OperandType returns the kind and explicit width of an evaluated operand.
// It returns an empty kind for unsupported values.
func OperandType(v any) (string, int) {
	width := Unsized
	if n, ok := v.(sizedInteger); ok {
		width = n.width
		v = n.value
	}

	switch v := v.(type) {
	case int, int64:
		return "int", width
	case uint:
		return "uint", width
	case float64:
		return "float", Unsized
	case *angle.Angle:
		if v == nil {
			return "", Unsized
		}

		return "angle", int(v.Bits)
	case bool, Bit:
		return "bool", Unsized
	case []bool:
		return "bit", len(v)
	default:
		return "", Unsized
	}
}

// Unwrap returns the underlying scalar of a bit or sized integer.
func Unwrap(v any) any {
	if bit, ok := v.(Bit); ok {
		return bool(bit)
	}

	if n, ok := v.(sizedInteger); ok {
		return n.value
	}

	return v
}

// Cast converts a value to a classical scalar or bit vector.
// Pass Unsized when no width was specified and nil for default initialization.
func Cast(val any, kind string, width int) (any, error) {
	return cast(val, kind, width, false)
}

func cast(val any, kind string, width int, operand bool) (any, error) {
	if width < Unsized {
		return nil, fmt.Errorf("invalid size %d", width)
	}

	if phase, ok := val.(*angle.Angle); ok && phase == nil {
		return nil, fmt.Errorf("nil angle")
	}

	// The low-level Cast API also accepts raw numeric encodings. Expressions
	// additionally enforce OpenQASM's bit-to-float and angle-to-integer rules.
	if val != nil {
		src := OperandOf(val)
		dst := Type{
			Kind:  kind,
			Width: width,
		}

		integerBits := src.Kind == "bit" && dst.CanBeInteger() || src.CanBeInteger() && dst.Kind == "bit"
		if operand || integerBits || src.ScalarBit() && kind == "float" {
			if err := CheckCast(src, dst); err != nil {
				return nil, err
			}
		}

		if bit, ok := val.(Bit); ok && kind == "angle" {
			val = []bool{bool(bit)}
		}
	}

	val = Unwrap(val)
	if val == nil {
		val = int64(0)
	}

	switch kind {
	case "bit":
		return castBit(val, width)
	case "bool":
		return Boolean(val)
	case "int", "uint":
		return castInteger(val, kind, width)
	case "float":
		n, err := Number(val)
		if err != nil {
			return nil, err
		}

		switch width {
		case Unsized, 64:
			return n, nil
		case 32:
			return float64(float32(n)), nil
		default:
			return nil, fmt.Errorf("unsupported float width %d", width)
		}
	case "angle":
		return castAngle(val, width)
	default:
		return nil, fmt.Errorf("unsupported runtime type %q", kind)
	}
}

func castBit(val any, width int) (any, error) {
	if _, ok := val.(float64); ok && width == Unsized {
		return nil, fmt.Errorf("cannot convert float to bit")
	}

	if phase, ok := val.(*angle.Angle); ok {
		if width == Unsized {
			return nil, fmt.Errorf("angle to bit requires an explicit width")
		}

		if width != int(phase.Bits) {
			return nil, fmt.Errorf("angle to bit width mismatch: got=%d, want=%d", phase.Bits, width)
		}

		bits := make([]bool, width)
		for i := range width {
			bits[width-1-i] = phase.K>>i&1 != 0
		}

		return bits, nil
	}

	if width == Unsized {
		if bits, ok := val.([]bool); ok {
			if len(bits) != 1 {
				return nil, fmt.Errorf("expected scalar bit")
			}

			return bits[0], nil
		}

		return Boolean(val)
	}

	if b, ok := val.(bool); ok {
		if width != 1 {
			return nil, fmt.Errorf("bool to bit requires width 1")
		}

		return []bool{b}, nil
	}

	bits := make([]bool, width)
	if src, ok := val.([]bool); ok {
		if len(src) != width {
			return nil, fmt.Errorf("bit array size mismatch: got=%d, want=%d", len(src), width)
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

	for i := range width {
		bits[width-1-i] = i < 64 && (n>>i)&1 != 0
	}

	return bits, nil
}

func castAngle(val any, width int) (any, error) {
	if width == Unsized {
		return Number(val)
	}

	if width < 1 || width > 64 {
		return nil, fmt.Errorf("unsupported angle width %d", width)
	}

	if bits, ok := val.([]bool); ok {
		if len(bits) != width {
			return nil, fmt.Errorf("bit to angle width mismatch: got=%d, want=%d", len(bits), width)
		}

		encoded, err := bitInteger(bits)
		if err != nil {
			return nil, err
		}

		return encodedAngle(uint(width), encoded), nil
	}

	if phase, ok := val.(*angle.Angle); ok {
		bits := uint(width)
		if bits == phase.Bits {
			return phase, nil
		}

		if bits > phase.Bits {
			return encodedAngle(bits, phase.K<<(bits-phase.Bits)), nil
		}

		shift := phase.Bits - bits
		k := phase.K >> shift
		rest := phase.K - (k << shift)
		half := uint(1) << (shift - 1)
		if rest > half || rest == half && k&1 != 0 {
			k++
		}

		return encodedAngle(bits, k), nil
	}

	n, err := Number(val)
	if err != nil {
		return nil, err
	}

	return angle.New(uint(width), n), nil
}

func castInteger(val any, kind string, width int) (any, error) {
	if width == Unsized {
		width = defaultIntegerWidth
	}

	if width < 1 || width > 64 {
		return nil, fmt.Errorf("unsupported integer width %d", width)
	}

	var bits uint64
	switch val := val.(type) {
	case int:
		bits = uint64(val)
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

	bits &= math.MaxUint64 >> (64 - width)
	if kind == "uint" {
		return uint(bits), nil
	}

	if width < 64 && bits&(1<<(width-1)) != 0 {
		bits |= math.MaxUint64 << width
	}

	return int64(bits), nil
}

func bitInteger(bits []bool) (uint, error) {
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

// encodedAngle keeps the low width bits without converting through radians.
func encodedAngle(width, k uint) *angle.Angle {
	k &= (1 << width) - 1
	return &angle.Angle{
		Bits:      width,
		K:         k,
		BitString: fmt.Sprintf("%0*b", width, k),
	}
}
