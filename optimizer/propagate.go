package optimizer

import (
	"math"

	"github.com/itsubaki/qasm/ir"
)

func propagateConstants(circuit *ir.Circuit) (bool, error) {
	r := &rewriter{
		expression: func(expr ir.Expr, env *scope, initializer bool) (ir.Expr, bool) {
			identifier, ok := expr.(*ir.Identifier)
			if !ok {
				return expr, false
			}

			decl := env.get(identifier.Name)
			if decl == nil {
				return expr, false
			}

			if literal := constantValue(decl, initializer); literal != nil {
				return literal, true
			}

			return expr, false
		},
	}

	return r.circuit(circuit)
}

// Propagate only scalar constants whose declaration conversion is known. In
// particular, never substitute a pre-conversion value for a sized declaration.
func constantValue(op *ir.Declaration, initializer bool) *ir.Literal {
	literal, ok := op.Value.(*ir.Literal)
	if !op.Constant || op.Input || !ok || literal.Kind != "" {
		return nil
	}

	width := int64(64)
	if op.Type.Size != nil {
		size, ok := op.Type.Size.(*ir.Literal)
		if !ok || size.Kind != "" {
			return nil
		}

		bits, ok := size.Value.(int64)
		if !ok || bits < 1 || bits > 64 {
			return nil
		}

		width = bits
	}

	switch op.Type.Kind {
	case "int":
		// A bare literal loses its width in subsequent arithmetic. A direct
		// initializer immediately acquires the destination type.
		if width < 64 && !initializer {
			return nil
		}
		if number, ok := literal.Value.(int64); ok {
			shift := uint(64 - width)
			return scalarLiteral(number << shift >> shift)
		}
	case "float":
		if width != 32 && width != 64 {
			return nil
		}

		if number, ok := numeric(literal.Value); ok {
			if width == 32 {
				return scalarLiteral(float64(float32(number)))
			}

			return scalarLiteral(number)
		}
	case "bool":
		if op.Type.Size == nil {
			if number, ok := numeric(literal.Value); ok && !math.IsNaN(number) {
				return scalarLiteral(number != 0)
			}
		}
	}

	return nil
}
