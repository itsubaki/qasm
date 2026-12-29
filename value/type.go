package value

import "fmt"

// Type describes a scalar or bit vector without requiring its value.
// DynamicWidth distinguishes an unresolved explicit size from an omitted size.
type Type struct {
	Kind         string
	Width        int
	DynamicWidth bool
}

// Numeric denotes an integer or a float. Width describes its integer branch.
const Numeric = "number"

// Operand optionally supplies a known constant for value-dependent rules.
type Operand struct {
	Type     Type
	Constant any
}

func (t Type) CanBeInteger() bool {
	return t.Kind == "int" || t.Kind == "uint" || t.Kind == Numeric
}

func (t Type) ScalarBit() bool {
	return t.Kind == "bit" && t.Width == Unsized && !t.DynamicWidth
}

func (t Type) BitVector() bool {
	return t.Kind == "bit" && !t.ScalarBit()
}

func numericBranches(infer func(Type) (Type, error), n Type) (Type, error) {
	n.Kind = "int"
	integer, ierr := infer(n)
	floating, ferr := infer(Type{
		Kind:  "float",
		Width: Unsized,
	})
	if ierr != nil {
		if ferr != nil {
			return Type{}, ierr
		}

		return floating, nil
	}

	if ferr != nil || integer == floating {
		return integer, nil
	}

	return Type{
		Kind:         Numeric,
		Width:        integer.Width,
		DynamicWidth: integer.DynamicWidth,
	}, nil
}

func UnaryType(op string, src Type) (Type, error) {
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
	a, b := lhs.Type, rhs.Type
	left, right := lhs.Constant, rhs.Constant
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

	unknown := Type{
		Kind:  Numeric,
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

		if a.CanBeInteger() && a.Kind != Numeric && !a.DynamicWidth && a.Width == Unsized && b.Width > 0 {
			a.Width = 64
		}

		return a, nil
	}

	// Preserve the integer branch through subsequent operations. A negative
	// exponent may instead yield a float. Only viable branches participate.
	if a.Kind == Numeric || b.Kind == Numeric {
		if b.Kind == Numeric && a.Kind != Numeric {
			return numericBranches(func(t Type) (Type, error) { return BinaryType(op, lhs, Operand{Type: t}) }, b)
		}

		return numericBranches(func(t Type) (Type, error) { return BinaryType(op, Operand{Type: t}, rhs) }, a)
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

		if a.BitVector() && (a.Width == 1 || a.DynamicWidth) && b.ScalarBit() {
			b = Type{
				Kind:  "bit",
				Width: 1,
			}
		}

		if b.BitVector() && (b.Width == 1 || b.DynamicWidth) && a.ScalarBit() {
			a = Type{
				Kind:  "bit",
				Width: 1,
			}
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
			unknown.Width = integerResult(a, b).Width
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
		if a.Width == Unsized {
			a.Width = 64
		}

		if b.Width == Unsized {
			b.Width = 64
		}
	}

	if b.Width > a.Width || b.Width == a.Width && b.Kind == "uint" {
		return b
	}

	return a
}

// CheckCast checks the shape of a conversion before runtime values are known.
func CheckCast(src, dst Type) error {
	if src.Kind == "angle" && (dst.Kind == "int" || dst.Kind == "uint") {
		return fmt.Errorf("cannot convert angle to %s", dst.Kind)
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
		if dst.Kind == "bit" || src.Kind == "bit" && dst.Kind != "float" {
			return fmt.Errorf("%s to %s width mismatch: got=%d, want=%d", src.Kind, dst.Kind, src.Width, width)
		}
	}

	return nil
}
