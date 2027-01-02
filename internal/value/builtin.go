package value

import (
	"fmt"
	"math"

	"github.com/itsubaki/qasm/angle"
)

var functions = map[string]func(float64) float64{
	"sin":     math.Sin,
	"cos":     math.Cos,
	"tan":     math.Tan,
	"arcsin":  math.Asin,
	"arccos":  math.Acos,
	"arctan":  math.Atan,
	"ceiling": math.Ceil,
	"floor":   math.Floor,
	"sqrt":    math.Sqrt,
	"exp":     math.Exp,
	"log":     math.Log,
}

func IsNumericBuiltin(name string) bool {
	_, ok := functions[name]
	return ok || name == "mod"
}

// Builtins enumerates mathematical functions and their arities.
func Builtins(yield func(string, int) bool) {
	for name := range functions {
		if !yield(name, 1) {
			return
		}
	}

	for name, arity := range bitFunctions {
		if !yield(name, arity) {
			return
		}
	}

	yield("mod", 2)
}

// Builtin evaluates a built-in mathematical function on evaluated arguments.
func Builtin(name string, args ...any) (any, error) {
	if IsBitBuiltin(name) {
		return bitBuiltin(name, args)
	}

	if name == "mod" {
		if len(args) != 2 {
			return nil, fmt.Errorf("mod expects two arguments")
		}

		isFloat := func(v any) bool {
			switch v.(type) {
			case float64, *angle.Angle:
				return true
			}

			return false
		}

		if isFloat(args[0]) || isFloat(args[1]) {
			left, err := Number(args[0])
			if err != nil {
				return nil, err
			}

			right, err := Number(args[1])
			if err != nil {
				return nil, err
			}

			result := math.Mod(left, right)
			if math.IsNaN(result) {
				return nil, fmt.Errorf("mod produced a non-finite result")
			}

			return result, nil
		}

		return Binary("%", args[0], args[1])
	}

	function, ok := functions[name]
	if !ok || len(args) != 1 {
		return nil, fmt.Errorf("unknown function or invalid arity: %q", name)
	}

	n, err := Number(args[0])
	if err != nil {
		return nil, err
	}

	result := function(n)
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return nil, fmt.Errorf("%s produced a non-finite result", name)
	}

	return result, nil
}

var bitFunctions = map[string]int{
	"popcount": 1,
	"rotl":     2,
	"rotr":     2,
}

func IsBitBuiltin(name string) bool {
	_, ok := bitFunctions[name]
	return ok
}

// BitBuiltinType checks both known operands and runtime operands in diagrams.
func BitBuiltinType(name string, args []Type) (Type, error) {
	if arity, ok := bitFunctions[name]; !ok || len(args) != arity {
		return Type{}, fmt.Errorf("invalid bit function or argument count: %s", name)
	}

	t := args[0]
	switch t.Kind {
	case "bit", "":
	case "angle", "uint":
		if t.UnsizedInteger() {
			return Type{}, fmt.Errorf("%s requires an explicit uint width", name)
		}
	default:
		return Type{}, fmt.Errorf("%s requires bit, uint or angle", name)
	}

	if name == "popcount" {
		return Type{
			Kind:  "uint",
			Width: Unsized,
		}, nil
	}

	if args[1].Kind != "" && !args[1].CanBeInteger() {
		return Type{}, fmt.Errorf("%s requires an integer distance", name)
	}

	return t, nil
}

func bitBuiltin(name string, args []any) (any, error) {
	types := make([]Type, len(args))
	for i, arg := range args {
		types[i] = OperandOf(arg)
	}

	if _, err := BitBuiltinType(name, types); err != nil {
		return nil, err
	}

	t := types[0]
	width := t.Width
	if t.ScalarBit() {
		width = 1
	}

	if t.Kind == "" {
		return nil, fmt.Errorf("%s requires bit, uint or angle", name)
	}

	v, err := Cast(args[0], "bit", width)
	if err != nil {
		return nil, err
	}

	bits, ok := v.([]bool)
	if !ok {
		return nil, fmt.Errorf("%s requires bit, uint or angle", name)
	}

	if name == "popcount" {
		var count uint
		for _, bit := range bits {
			if bit {
				count++
			}
		}

		return count, nil
	}

	distance, err := Integer(args[1])
	if err != nil {
		return nil, err
	}

	if width == 0 || t.ScalarBit() {
		return args[0], nil
	}

	n := int(distance % int64(width))
	if name == "rotr" {
		n = -n
	}

	if n < 0 {
		n += width
	}

	rotated := append(bits[n:], bits[:n]...)
	if t.BitVector() {
		return rotated, nil
	}

	return CastOperand(rotated, t.Kind, width)
}
