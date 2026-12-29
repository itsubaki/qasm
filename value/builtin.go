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

// Builtins enumerates mathematical functions and their arities.
func Builtins(yield func(string, int) bool) {
	for name := range functions {
		if !yield(name, 1) {
			return
		}
	}

	yield("mod", 2)
}

// Builtin evaluates a built-in mathematical function on evaluated arguments.
func Builtin(name string, args ...any) (any, error) {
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
