package svg

import (
	"fmt"

	"github.com/itsubaki/qasm/value"
)

// Normalize the types that the executor reads from classical registers.
// An unsized angle is a floating-point value, and a scalar bit reads as bool.
func runtimeOperand(v any) runtimeValue {
	src, ok := v.(runtimeValue)
	if !ok {
		kind, width := value.OperandType(v)
		return runtimeValue{kind: kind, width: width}
	}

	if src.array == nil && src.width == value.Unsized && !src.dynamicWidth {
		switch src.kind {
		case "bit":
			src.kind = "bool"
		case "angle":
			src.kind = "float"
		}
	}

	return src
}

func runtimeUnary(op string, src runtimeValue) (runtimeValue, error) {
	if src.array != nil {
		return runtimeValue{}, fmt.Errorf("unexpected array operand for %s", op)
	}

	switch op {
	case "+":
		if src.kind != "bool" && !src.isBitVector() {
			return src, nil
		}
	case "-":
		if src.kind != "bool" && src.kind != "uint" && !src.isBitVector() {
			return src, nil
		}
	case "~":
		if src.canBeInteger() || src.kind == "bool" || src.isBitVector() {
			return src, nil
		}
	case "!":
		if src.kind == "bool" || src.kind == "" {
			return runtimeValue{kind: "bool", width: value.Unsized}, nil
		}
	}

	return runtimeValue{}, fmt.Errorf("unexpected operand %s for %s", src.kind, op)
}

// Infer only properties that do not depend on the unknown operand values.
func runtimeBinary(op string, left, right any) (runtimeValue, error) {
	a, b := runtimeOperand(left), runtimeOperand(right)
	if a.array != nil || b.array != nil {
		return runtimeValue{}, fmt.Errorf("unexpected array operand for %s", op)
	}

	if (op == "/" || op == "%" || op == "mod") && isStatic(right) {
		if n, err := value.Number(right); err == nil && n == 0 {
			return runtimeValue{}, fmt.Errorf("division by zero")
		}
	}

	boolean := runtimeValue{kind: "bool", width: value.Unsized}
	floating := runtimeValue{kind: "float", width: value.Unsized}
	unknown := runtimeValue{width: value.Unsized}
	switch op {
	case "==", "!=", "&&", "||":
		return boolean, nil
	case "<<", ">>":
		if !b.canBeInteger() {
			return runtimeValue{}, fmt.Errorf("unexpected shift count type: %s", b.kind)
		}

		if isStatic(right) {
			if _, err := value.ShiftCount(right); err != nil {
				return runtimeValue{}, err
			}
		}

		if a.kind == "float" {
			return runtimeValue{}, fmt.Errorf("unexpected shift operand: %s", a.kind)
		}

		// A sized count makes an otherwise unsized integer result explicit.
		if a.canBeInteger() && a.kind != "" && !a.dynamicWidth && a.width == value.Unsized && b.width > 0 {
			a.width = 64
		}

		return a, nil
	}

	if a.kind == "" || b.kind == "" {
		return unknown, nil
	}

	switch op {
	case "&", "|", "^":
		if a.isBitVector() != b.isBitVector() {
			return runtimeValue{}, fmt.Errorf("cannot mix bit vector and scalar operands for %s", op)
		}

		if a.isBitVector() {
			if !a.dynamicWidth && !b.dynamicWidth && a.width != b.width {
				return runtimeValue{}, fmt.Errorf("bitwise operands have different sizes: %d and %d", a.width, b.width)
			}

			if a.dynamicWidth {
				return b, nil
			}

			return a, nil
		}

		if a.kind == "bool" && b.kind == "bool" {
			return boolean, nil
		}
	case "<", "<=", ">", ">=":
		if a.isBitVector() && b.isBitVector() {
			if !a.dynamicWidth && !b.dynamicWidth && a.width != b.width {
				return runtimeValue{}, fmt.Errorf("bit comparison requires equal widths")
			}
			return boolean, nil
		}

		if !a.isBitVector() && !b.isBitVector() && a.kind != "bool" && b.kind != "bool" {
			return boolean, nil
		}
	case "**":
		// A negative exponent can change an integer result to floating point.
		if !isStatic(right) || !a.canBeInteger() || !b.canBeInteger() {
			return unknown, nil
		}

		if n, err := value.Integer(right); err == nil && n < 0 {
			return floating, nil
		}
	case "mod":
		if a.kind == "float" || b.kind == "float" || a.kind == "angle" || b.kind == "angle" {
			return floating, nil
		}
	case "+", "-", "*", "/":
		if a.kind == "bool" || b.kind == "bool" || a.isBitVector() || b.isBitVector() {
			break
		}

		if (op == "+" || op == "-") && a.kind == "angle" && b.kind == "angle" {
			if a.dynamicWidth || b.dynamicWidth {
				return runtimeValue{kind: "angle", width: value.Unsized, dynamicWidth: true}, nil
			}

			a.width = max(a.width, b.width)
			return a, nil
		}

		if op == "*" && a.kind == "angle" && b.canBeInteger() {
			return a, nil
		}

		if op == "*" && b.kind == "angle" && a.canBeInteger() {
			return b, nil
		}

		if !a.canBeInteger() || !b.canBeInteger() {
			return floating, nil
		}
	}

	if !a.canBeInteger() || !b.canBeInteger() {
		return runtimeValue{}, fmt.Errorf("unexpected %s %s %s", a.kind, op, b.kind)
	}

	return integerResult(a, b), nil
}

// Integer arithmetic uses the wider operand. An unsized integer
// participates as 64 bits, but two unsized operands stay unsized.
func integerResult(a, b runtimeValue) runtimeValue {
	if a.dynamicWidth || b.dynamicWidth {
		return runtimeValue{width: value.Unsized}
	}

	if a.width != b.width {
		if a.width == value.Unsized {
			a.width = 64
		}

		if b.width == value.Unsized {
			b.width = 64
		}
	}

	if b.width > a.width || b.width == a.width && b.kind == "uint" {
		return b
	}

	return a
}
