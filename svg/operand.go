package svg

import (
	"fmt"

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
			return runtimeValue{kind: "bit", width: value.Unsized}
		}
		kind, width := value.OperandType(v)
		return runtimeValue{kind: kind, width: width}
	}

	if src.isBitArray() {
		width := src.array.shape[0]
		return runtimeValue{kind: "bit", width: width, dynamicWidth: width == value.Unsized}
	}

	if src.kind == "angle" && src.array == nil && src.width == value.Unsized && !src.dynamicWidth {
		src.width = value.DefaultAngleWidth
	}

	return src
}

func runtimeUnary(op string, src runtimeValue) (runtimeValue, error) {
	if src.array != nil {
		return runtimeValue{}, fmt.Errorf("unexpected array operand for %s", op)
	}

	switch op {
	case "+", "-":
		if src.kind != "bool" && src.kind != "bit" {
			return src, nil
		}
	case "~":
		if src.canBeInteger() || src.kind == "angle" || src.kind == "bool" || src.kind == "bit" {
			return src, nil
		}
	case "!":
		return runtimeValue{kind: "bool", width: value.Unsized}, nil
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
	case "==", "!=":
		// Bit vectors compare as unsigned integers. A negative signed
		// operand cannot be promoted, regardless of the measured bits.
		if a.isBitVector() && isStatic(right) {
			if n, err := value.Integer(right); err == nil && n < 0 {
				return runtimeValue{}, fmt.Errorf("unexpected uint and int64")
			}
		}
		if b.isBitVector() && isStatic(left) {
			if n, err := value.Integer(left); err == nil && n < 0 {
				return runtimeValue{}, fmt.Errorf("unexpected int64 and uint")
			}
		}
		return boolean, nil
	case "&&", "||":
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
		// An integer power with an unknown exponent is still numeric.
		// Reject operands incompatible with both integer and float results.
		other := a
		if a.kind == "" {
			other = b
		}
		switch op {
		case "&", "|", "^", "%":
			if !other.canBeInteger() {
				return runtimeValue{}, fmt.Errorf("unexpected %s operand for %s", other.kind, op)
			}
		case "mod":
			if other.kind == "float" || other.kind == "angle" {
				return floating, nil
			}
		default:
			if other.kind == "bit" || other.kind == "bool" || op == "**" && other.kind == "angle" {
				return runtimeValue{}, fmt.Errorf("unexpected %s operand for %s", other.kind, op)
			}
			if op == "<" || op == "<=" || op == ">" || op == ">=" {
				return boolean, nil
			}
			if other.kind == "float" {
				return floating, nil
			}
		}
		return unknown, nil
	}

	switch op {
	case "&", "|", "^":
		if a.kind == "angle" && b.kind == "angle" {
			if a.dynamicWidth {
				return b, nil
			}
			if !b.dynamicWidth && a.width != b.width {
				return runtimeValue{}, fmt.Errorf("angle width mismatch: %d and %d", a.width, b.width)
			}
			return a, nil
		}

		if a.isBitVector() && (a.width == 1 || a.dynamicWidth) && isScalarBit(right) {
			b = runtimeValue{kind: "bit", width: 1}
		}
		if b.isBitVector() && (b.width == 1 || b.dynamicWidth) && isScalarBit(left) {
			a = runtimeValue{kind: "bit", width: 1}
		}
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

		if isScalarBit(left) && (isScalarBit(right) || b.kind == "bool") || isScalarBit(right) && a.kind == "bool" {
			return runtimeValue{kind: "bit", width: value.Unsized}, nil
		}
		if a.kind == "bool" && b.kind == "bool" {
			return boolean, nil
		}
	case "<", "<=", ">", ">=":
		if isScalarBit(left) && isScalarBit(right) {
			return boolean, nil
		}

		if a.isBitVector() && b.isBitVector() {
			if !a.dynamicWidth && !b.dynamicWidth && a.width != b.width {
				return runtimeValue{}, fmt.Errorf("bit comparison requires equal widths")
			}
			return boolean, nil
		}

		if a.kind != "bit" && b.kind != "bit" && a.kind != "bool" && b.kind != "bool" {
			return boolean, nil
		}
	case "**":
		if a.kind == "angle" || b.kind == "angle" || a.kind == "bool" || b.kind == "bool" || a.kind == "bit" || b.kind == "bit" {
			return runtimeValue{}, fmt.Errorf("invalid exponentiation operands %s and %s", a.kind, b.kind)
		}
		// A negative exponent can change an integer result to floating point.
		if a.kind == "float" || b.kind == "float" {
			return floating, nil
		}
		if !isStatic(right) && b.kind != "uint" {
			// Only the integer branch can be cast to bits. Preserve its
			// width even when the exponent sign is unknown.
			unknown.width = integerResult(a, b).width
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
		if a.kind == "bool" || b.kind == "bool" || a.kind == "bit" || b.kind == "bit" {
			break
		}

		if op == "/" && a.canBeInteger() && b.kind == "angle" {
			return runtimeValue{}, fmt.Errorf("cannot divide an integer by an angle")
		}
		if op == "/" && a.kind == "angle" && b.canBeInteger() {
			if n, err := value.Integer(right); err == nil && n < 0 {
				return runtimeValue{}, fmt.Errorf("negative angle divisor")
			}
			return a, nil
		}

		if (op == "+" || op == "-" || op == "/") && a.kind == "angle" && b.kind == "angle" {
			if op == "/" {
				a.kind = "uint"
			}

			if a.dynamicWidth || b.dynamicWidth {
				return runtimeValue{kind: a.kind, width: value.Unsized, dynamicWidth: true}, nil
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
