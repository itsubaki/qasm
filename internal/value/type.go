package value

import "fmt"

// Type describes a scalar or bit vector without requiring its value.
// DynamicWidth distinguishes an unresolved explicit size from an omitted size.
type Type struct {
	Kind         string
	Width        int
	DynamicWidth bool
	// A negative exponent can produce a float. Kind and Width describe
	// the other possible result, including angle after multiplication.
	MayFloat bool
}

// Operand optionally supplies a known constant for value-dependent rules.
type Operand struct {
	Type     Type
	Constant any
}

// MatchesElement checks array element types without converting them.
// An explicit width of unknown value still requires a sized counterpart.
func (t Type) MatchesElement(other Type) bool {
	sized := t.Width != Unsized || t.DynamicWidth
	otherSized := other.Width != Unsized || other.DynamicWidth
	if t.Kind != other.Kind || sized != otherSized {
		return false
	}

	return t.DynamicWidth || other.DynamicWidth || t.Width == other.Width
}

func (t Type) CanBeInteger() bool {
	return t.Kind == "int" || t.Kind == "uint"
}

func (t Type) UnsizedInteger() bool {
	return t.CanBeInteger() && t.Width == Unsized && !t.DynamicWidth
}

// IntegerWidth returns the storage width used for casts and promotion.
// An omitted width still denotes a machine integer, unlike a runtime width.
func (t Type) IntegerWidth() int {
	if !t.CanBeInteger() || t.DynamicWidth || t.MayFloat {
		return Unsized
	}

	if t.Width == Unsized {
		return defaultIntegerWidth
	}

	return t.Width
}

func (t Type) ScalarBit() bool {
	return t.Kind == "bit" && t.Width == Unsized && !t.DynamicWidth
}

func (t Type) BitVector() bool {
	return t.Kind == "bit" && !t.ScalarBit()
}

// IsBitArray reports whether reading an array yields a bit vector.
// An explicitly sized bit element is itself a register, even at width one.
func IsBitArray(rank int, elementKind string, sized bool) bool {
	return rank == 1 && elementKind == "bit" && !sized
}

// CheckArrayCast allows a final axis of scalar bits to be represented
// by a bit register. The resolved lengths are checked when copying cells.
func CheckArrayCast(src Type, from int, dst Type, to int) error {
	if from == to {
		if err := CheckAngleCast(src, dst); err != nil {
			return err
		}

		if src.BitVector() && dst.UnsizedInteger() {
			return fmt.Errorf("bit register cast requires an explicit %s width", dst.Kind)
		}

		if src.UnsizedInteger() && dst.BitVector() {
			return fmt.Errorf("bit register cast requires an explicit %s width", src.Kind)
		}

		return nil
	}

	if src.ScalarBit() && dst.BitVector() && from == to+1 {
		return nil
	}

	if src.BitVector() && dst.ScalarBit() && from+1 == to {
		return nil
	}

	return fmt.Errorf("array rank mismatch: got=%d, want=%d", from, to)
}

// infer evaluates each possible operand type separately. Float arithmetic
// can add a floating result or fail, but cannot change the other branch.
func (t Type) infer(apply func(Type) (Type, error)) (Type, error) {
	if !t.MayFloat {
		return apply(t)
	}

	t.MayFloat = false
	primary, err := apply(t)
	floating, floatErr := apply(Type{
		Kind:  "float",
		Width: Unsized,
	})
	if err != nil {
		if floatErr != nil {
			return Type{}, err
		}

		return floating, nil
	}

	if floatErr == nil && floating.Kind == "float" && primary.Kind != "float" {
		primary.MayFloat = true
	}

	return primary, nil
}

func UnaryType(op string, src Type) (Type, error) {
	return src.infer(func(t Type) (Type, error) {
		return unaryType(op, t)
	})
}

func unaryType(op string, src Type) (Type, error) {
	if src.Kind == "array" {
		return Type{}, fmt.Errorf("unexpected array operand for %s", op)
	}

	switch op {
	case "+", "-":
		if src.Kind != "bool" && src.Kind != "bit" {
			return src, nil
		}
	case "~":
		if src.CanBeInteger() || src.Kind == "angle" || src.Kind == "bool" || src.Kind == "bit" {
			return src, nil
		}
	case "!":
		return Type{
			Kind:  "bool",
			Width: Unsized,
		}, nil
	}

	return Type{}, fmt.Errorf("unexpected operand %s for %s", src.Kind, op)
}

// Infer only properties that do not depend on the unknown operand values.
func BinaryType(op string, lhs, rhs Operand) (Type, error) {
	return lhs.Type.infer(func(a Type) (Type, error) {
		return rhs.Type.infer(func(b Type) (Type, error) {
			return binaryType(op, a, b, lhs.Constant, rhs.Constant)
		})
	})
}

func (t Type) acceptsScalarBit() bool {
	return t.BitVector() && (t.Width == 1 || t.DynamicWidth)
}

func (t Type) promoteBit(other Type) Type {
	if t.ScalarBit() && other.acceptsScalarBit() {
		return Type{
			Kind:  "bit",
			Width: 1,
		}
	}

	return t
}

func binaryType(op string, a, b Type, left, right any) (Type, error) {
	if a.Kind == "array" || b.Kind == "array" {
		return Type{}, fmt.Errorf("unexpected array operand for %s", op)
	}

	if (op == "/" || op == "%" || op == "mod") && right != nil {
		if n, err := Number(right); err == nil && n == 0 {
			return Type{}, fmt.Errorf("division by zero")
		}
	}

	boolean := Type{
		Kind:  "bool",
		Width: Unsized,
	}

	floating := Type{
		Kind:  "float",
		Width: Unsized,
	}

	switch op {
	case "==", "!=":
		if a.BitVector() && right != nil {
			if n, err := Integer(right); err == nil && n < 0 {
				return Type{}, fmt.Errorf("unexpected uint and int64")
			}
		}

		if b.BitVector() && left != nil {
			if n, err := Integer(left); err == nil && n < 0 {
				return Type{}, fmt.Errorf("unexpected int64 and uint")
			}
		}

		return boolean, nil
	case "&&", "||":
		return boolean, nil
	case "<<", ">>":
		if !b.CanBeInteger() {
			return Type{}, fmt.Errorf("unexpected shift count type: %s", b.Kind)
		}

		if right != nil {
			if _, err := ShiftCount(right); err != nil {
				return Type{}, err
			}
		}

		if a.Kind == "float" {
			return Type{}, fmt.Errorf("unexpected shift operand: %s", a.Kind)
		}

		if a.CanBeInteger() && !a.DynamicWidth && a.Width == Unsized && (b.DynamicWidth || b.Width > 0) {
			a.Width = defaultIntegerWidth
		}

		return a, nil
	}

	switch op {
	case "&", "|", "^", "<", "<=", ">", ">=":
		a, b = a.promoteBit(b), b.promoteBit(a)
	}

	switch op {
	case "&", "|", "^":
		if a.Kind == "angle" && b.Kind == "angle" {
			if a.DynamicWidth {
				return b, nil
			}

			if !b.DynamicWidth && a.Width != b.Width {
				return Type{}, fmt.Errorf("angle width mismatch: %d and %d", a.Width, b.Width)
			}

			return a, nil
		}

		if a.BitVector() != b.BitVector() {
			return Type{}, fmt.Errorf("cannot mix bit vector and scalar operands for %s", op)
		}

		if a.BitVector() {
			if !a.DynamicWidth && !b.DynamicWidth && a.Width != b.Width {
				return Type{}, fmt.Errorf("bitwise operands have different sizes: %d and %d", a.Width, b.Width)
			}

			if a.DynamicWidth {
				return b, nil
			}

			return a, nil
		}

		if a.ScalarBit() && (b.ScalarBit() || b.Kind == "bool") || b.ScalarBit() && a.Kind == "bool" {
			return Type{
				Kind:  "bit",
				Width: Unsized,
			}, nil
		}

		if a.Kind == "bool" && b.Kind == "bool" {
			return boolean, nil
		}
	case "<", "<=", ">", ">=":
		if a.ScalarBit() && b.ScalarBit() {
			return boolean, nil
		}

		if a.BitVector() && b.BitVector() {
			if !a.DynamicWidth && !b.DynamicWidth && a.Width != b.Width {
				return Type{}, fmt.Errorf("bit comparison requires equal widths")
			}

			return boolean, nil
		}

		if a.Kind != "bit" && b.Kind != "bit" && a.Kind != "bool" && b.Kind != "bool" {
			return boolean, nil
		}
	case "**":
		if a.Kind == "angle" || b.Kind == "angle" || a.Kind == "bool" || b.Kind == "bool" || a.Kind == "bit" || b.Kind == "bit" {
			return Type{}, fmt.Errorf("invalid exponentiation operands %s and %s", a.Kind, b.Kind)
		}

		if a.Kind == "float" || b.Kind == "float" {
			return floating, nil
		}

		if right == nil && b.Kind != "uint" {
			unknown := integerResult(a, b)
			unknown.MayFloat = true
			return unknown, nil
		}

		if n, err := Integer(right); err == nil && n < 0 {
			return floating, nil
		}
	case "mod":
		if a.Kind == "float" || b.Kind == "float" || a.Kind == "angle" || b.Kind == "angle" {
			return floating, nil
		}
	case "+", "-", "*", "/":
		if a.Kind == "bool" || b.Kind == "bool" || a.Kind == "bit" || b.Kind == "bit" {
			break
		}

		if op == "/" && a.CanBeInteger() && b.Kind == "angle" {
			return Type{}, fmt.Errorf("cannot divide an integer by an angle")
		}

		if op == "/" && a.Kind == "angle" && b.CanBeInteger() {
			if n, err := Integer(right); err == nil && n < 0 {
				return Type{}, fmt.Errorf("negative angle divisor")
			}

			return a, nil
		}

		if (op == "+" || op == "-" || op == "/") && a.Kind == "angle" && b.Kind == "angle" {
			if op == "/" {
				a.Kind = "uint"
			}

			if a.DynamicWidth || b.DynamicWidth {
				return Type{
					Kind:         a.Kind,
					Width:        Unsized,
					DynamicWidth: true,
				}, nil
			}

			a.Width = max(a.Width, b.Width)
			return a, nil
		}

		if op == "*" && a.Kind == "angle" && b.CanBeInteger() {
			return a, nil
		}

		if op == "*" && b.Kind == "angle" && a.CanBeInteger() {
			return b, nil
		}

		if !a.CanBeInteger() || !b.CanBeInteger() {
			return floating, nil
		}
	case "%":
		// Remainder is defined only for integers.
	default:
		return Type{}, fmt.Errorf("unsupported binary operator %q", op)
	}

	if !a.CanBeInteger() || !b.CanBeInteger() {
		return Type{}, fmt.Errorf("unexpected %s %s %s", a.Kind, op, b.Kind)
	}

	return integerResult(a, b), nil
}

// Integer arithmetic uses the wider operand. An unsized integer
// participates as 64 bits, but two unsized operands stay unsized.
func integerResult(a, b Type) Type {
	if a.DynamicWidth || b.DynamicWidth {
		return Type{
			Kind:         "int",
			Width:        Unsized,
			DynamicWidth: true,
		}
	}

	if a.Width != b.Width {
		a.Width = a.IntegerWidth()
		b.Width = b.IntegerWidth()
	}

	if b.Width > a.Width || b.Width == a.Width && b.Kind == "uint" {
		return b
	}

	return a
}

// BitWidths returns the input and output widths of a valid cast that
// resizes a binary encoding. Scalar bit destinations use truth conversion.
// Bit vectors are unsigned, even when converted to a signed integer.
func (t Type) BitWidths(dst Type) (int, int) {
	from, to := t.IntegerWidth(), dst.IntegerWidth()
	if to > 0 && t.Kind == "bit" && !t.DynamicWidth {
		if t.ScalarBit() {
			return 1, to
		}

		from = t.Width
	}

	if from > 0 && dst.BitVector() && !dst.DynamicWidth && dst.Width <= defaultIntegerWidth {
		to = dst.Width
	}

	if from <= 0 || to <= 0 {
		return Unsized, Unsized
	}

	return from, to
}

// ConversionKind describes how a valid cast transports known bits and write masks.
type ConversionKind uint8

const (
	ConversionUnknown ConversionKind = iota
	ConversionPreserve
	ConversionTruth
	ConversionResize
)

type BitConversion struct {
	Kind     ConversionKind
	From, To int
	Signed   bool
}

func (t Type) BitConversion(dst Type) BitConversion {
	if dst.Kind == "bool" || dst.ScalarBit() {
		return BitConversion{Kind: ConversionTruth}
	}

	if t.preservesBits(dst) {
		return BitConversion{Kind: ConversionPreserve}
	}

	from, to := t.BitWidths(dst)
	if from == Unsized {
		return BitConversion{}
	}

	return BitConversion{
		Kind:   ConversionResize,
		From:   from,
		To:     to,
		Signed: t.Kind == "int",
	}
}

func (t Type) preservesBits(dst Type) bool {
	if t.Width != dst.Width || t.DynamicWidth || dst.DynamicWidth || t.MayFloat {
		return false
	}

	if t.Kind == dst.Kind || t.CanBeInteger() && dst.CanBeInteger() {
		return true
	}

	return t.BitVector() && (dst.CanBeInteger() || dst.Kind == "angle") ||
		dst.BitVector() && (t.CanBeInteger() || t.Kind == "angle")
}

// CheckAngleCast distinguishes explicit angle casts from numeric gate arguments.
func CheckAngleCast(src, dst Type) error {
	if dst.Kind == "angle" && !src.MayFloat && (src.CanBeInteger() || src.Kind == "bool") {
		return fmt.Errorf("cannot cast %s to angle", src.Kind)
	}

	return nil
}

// CheckCast checks the shape of a conversion before runtime values are known.
func CheckCast(src, dst Type) error {
	_, err := src.infer(func(t Type) (Type, error) {
		return dst, checkCast(t, dst)
	})
	return err
}

func checkCast(src, dst Type) error {
	if src.Kind == "angle" && (dst.Kind == "int" || dst.Kind == "uint") {
		return fmt.Errorf("cannot convert angle to %s", dst.Kind)
	}

	if dst.ScalarBit() && src.Kind == "float" {
		return fmt.Errorf("cannot convert float to bit")
	}

	if dst.Kind == "bit" && src.Kind == "float" {
		return fmt.Errorf("expected an integer, got float64")
	}

	if dst.Kind == "float" && src.Kind == "bit" {
		return fmt.Errorf("cannot convert bit to float")
	}

	if dst.DynamicWidth {
		return nil
	}

	width := dst.Width
	if dst.Kind == "angle" && width == Unsized {
		width = DefaultAngleWidth
	}

	if src.ScalarBit() {
		if dst.BitVector() && width != 1 {
			return fmt.Errorf("scalar bit to register requires width 1")
		}

		src.Width = 1
	}

	if dst.Kind == "bit" && src.CanBeInteger() && src.Width != Unsized && width != Unsized && src.Width != width {
		return fmt.Errorf("integer to bit width mismatch: got=%d, want=%d", src.Width, width)
	}

	if dst.ScalarBit() && src.CanBeInteger() && src.Width > 1 {
		return fmt.Errorf("integer to bit width mismatch: got=%d, want=1", src.Width)
	}

	switch {
	case dst.Kind == "bit" && width == Unsized && src.Kind == "angle":
		return fmt.Errorf("angle to bit requires an explicit width")
	case dst.Kind == "bit" && width == Unsized && src.BitVector():
		if !src.DynamicWidth && src.Width != 1 {
			return fmt.Errorf("expected scalar bit")
		}
	case dst.BitVector() && src.Kind == "bool" && width != 1:
		return fmt.Errorf("bool to bit requires width 1")
	case src.Width != Unsized && width != Unsized && src.Width != width:
		if dst.Kind == "bit" && src.Kind == "bit" {
			return fmt.Errorf("bit array size mismatch: got=%d, want=%d", src.Width, width)
		}

		if src.Kind == "bit" && dst.CanBeInteger() {
			return fmt.Errorf("bit to integer width mismatch: got=%d, want=%d", src.Width, width)
		}

		if dst.Kind == "bit" || src.Kind == "bit" && dst.Kind != "float" {
			return fmt.Errorf("%s to %s width mismatch: got=%d, want=%d", src.Kind, dst.Kind, src.Width, width)
		}
	}

	return nil
}
