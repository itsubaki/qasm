package optimizer

import (
	"math"
	"reflect"

	"github.com/itsubaki/qasm/ir"
)

// affine represents coefficient*angle + offset. Proving the definition for all
// angles avoids guessing a gate's semantics from its name or sampled matrices.
type affine struct {
	coefficient float64
	offset      float64
}

type rotationPrimitive struct {
	name   string
	params []affine
}

// Like cancelStaticCalls, this pass operates on the outermost scope, retaining
// symbolic operands and quantum allocation. Only unmodified scalar calls with
// static arguments and proven Rx/Ry/Rz/phase definitions are combined.
func mergeStaticRotations(circuit *ir.Circuit) (bool, error) {
	return rewriteStaticCalls(circuit, func(left, right *ir.GateCall, symbols map[string]callSymbol) (*ir.GateCall, bool) {
		if left.Name != right.Name || len(left.Params) != 1 || len(right.Params) != 1 ||
			len(left.Modifiers) != 0 || len(right.Modifiers) != 0 || left.Duration != nil || right.Duration != nil {
			return nil, false
		}

		if len(left.Operands) != 1 || !reflect.DeepEqual(left.Operands, right.Operands) || !staticCallOperand(left.Operands[0], symbols) {
			return nil, false
		}

		if !rotationDefinition(left.Name, symbols) {
			return nil, false
		}

		a := callLiteral(left.Params[0], symbols)
		b := callLiteral(right.Params[0], symbols)
		if a == nil || b == nil {
			return nil, false
		}

		x, xOK := numeric(a.Value)
		y, yOK := numeric(b.Value)
		if !xOK || !yOK {
			return nil, false
		}

		angle, ok := sumAngles(x, y)
		if !ok {
			return nil, false
		}

		out := *left
		out.Params = []ir.Expr{scalarLiteral(angle)}
		return &out, true
	})
}

// sumAngles uses FastTwoSum to check that the sum is exact. Even a small
// relative rounding error can change a rotation by several radians.
func sumAngles(a, b float64) (float64, bool) {
	if math.Abs(a) < math.Abs(b) {
		a, b = b, a
	}

	sum := a + b
	return sum, !math.IsInf(sum, 0) && sum-a == b
}

func rotationDefinition(name string, symbols map[string]callSymbol) bool {
	body, ok := rotationBody(name, []affine{
		{
			coefficient: 1,
		},
	}, symbols, make(map[*ir.GateDefinition]bool))
	if !ok || len(body) == 0 || body[0].name != "U" {
		return false
	}

	u := body[0].params
	if len(body) == 1 {
		return u[0] == (affine{}) && u[1] == (affine{}) && u[2] == (affine{coefficient: 1})
	}

	if len(body) != 2 || body[1].name != "gphase" || body[1].params[0] != (affine{coefficient: -0.5}) {
		return false
	}

	return u[0] == (affine{coefficient: 1}) &&
		(u[1] == (affine{offset: -math.Pi / 2}) && u[2] == (affine{offset: math.Pi / 2}) || u[1] == (affine{}) && u[2] == (affine{})) ||
		u[0] == (affine{}) && u[1] == (affine{}) && u[2] == (affine{coefficient: 1})
}

func rotationBody(name string, args []affine, symbols map[string]callSymbol, visiting map[*ir.GateDefinition]bool) ([]rotationPrimitive, bool) {
	def := symbols[name].gate
	if def == nil || len(def.Params) != len(args) || len(def.Qubits) != 1 || visiting[def] || len(visiting) >= 32 {
		return nil, false
	}

	visiting[def] = true
	defer delete(visiting, def)

	// A definition reads its enclosing bindings, not its caller's parameters.
	values := make(map[string]affine)
	for name, symbol := range symbols {
		if symbol.literal != nil {
			if number, ok := numeric(symbol.literal.Value); ok {
				values[name] = affine{
					offset: number,
				}
			}
		}
	}

	for i, name := range def.Params {
		values[name] = args[i]
	}
	delete(values, def.Qubits[0])

	var out []rotationPrimitive
	for _, op := range def.Body {
		call, ok := op.(*ir.GateCall)
		if !ok || len(call.Modifiers) != 0 || call.Duration != nil {
			return nil, false
		}

		_, shadowed := symbols[call.Name]
		for _, name := range def.Params {
			shadowed = shadowed || name == call.Name
		}

		shadowed = shadowed || def.Qubits[0] == call.Name
		if !shadowed && call.Name == "gphase" {
			if len(call.Operands) != 0 || len(call.Params) != 1 {
				return nil, false
			}
		} else {
			if len(call.Operands) != 1 {
				return nil, false
			}

			operand, ok := call.Operands[0].(*ir.Identifier)
			if !ok || operand.Name != def.Qubits[0] {
				return nil, false
			}
		}

		params := make([]affine, len(call.Params))
		for i, expr := range call.Params {
			param, ok := affineExpression(expr, values)
			if !ok {
				return nil, false
			}

			params[i] = param
		}

		if !shadowed && (call.Name == "U" || call.Name == "gphase") {
			if call.Name == "U" && len(params) != 3 {
				return nil, false
			}

			out = append(out, rotationPrimitive{
				name:   call.Name,
				params: params,
			})
		} else {
			// A local parameter can shadow a gate name; do not resolve through it.
			if _, local := values[call.Name]; local || call.Name == def.Qubits[0] {
				return nil, false
			}

			body, ok := rotationBody(call.Name, params, symbols, visiting)
			if !ok {
				return nil, false
			}

			out = append(out, body...)
		}

		if len(out) > 2 {
			return nil, false
		}
	}

	return out, true
}

func affineExpression(expr ir.Expr, values map[string]affine) (affine, bool) {
	switch expr := expr.(type) {
	case *ir.Literal:
		if expr.Kind == "" {
			if number, ok := numeric(expr.Value); ok {
				return affine{offset: number}, true
			}
		}
	case *ir.Identifier:
		value, ok := values[expr.Name]
		return value, ok
	case *ir.UnaryExpr:
		if expr.Operator == "+" {
			return affineExpression(expr.Value, values)
		}

		if value, ok := affineExpression(expr.Value, values); ok && expr.Operator == "-" {
			return affine{coefficient: -value.coefficient, offset: -value.offset}, true
		}
	case *ir.BinaryExpr:
		left, leftOK := affineExpression(expr.Left, values)
		right, rightOK := affineExpression(expr.Right, values)
		if !leftOK || !rightOK {
			return affine{}, false
		}

		// Algebraic cancellation can hide rounding in intermediate values.
		// Only allow sign changes and halving of a parameter.
		var out affine
		switch expr.Operator {
		case "+", "-":
			if left.coefficient != 0 || right.coefficient != 0 {
				return affine{}, false
			}

			out.offset = left.offset + right.offset
			if expr.Operator == "-" {
				out.offset = left.offset - right.offset
			}
		case "*":
			if right.coefficient != 0 {
				left, right = right, left
			}

			if right.coefficient != 0 || left.coefficient != 0 && math.Abs(right.offset) != 1 && math.Abs(right.offset) != 0.5 {
				return affine{}, false
			}

			out = affine{coefficient: left.coefficient * right.offset, offset: left.offset * right.offset}
		case "/":
			if right.coefficient != 0 || right.offset == 0 {
				return affine{}, false
			}

			if left.coefficient != 0 && math.Abs(right.offset) != 1 && math.Abs(right.offset) != 2 {
				return affine{}, false
			}

			out = affine{coefficient: left.coefficient / right.offset, offset: left.offset / right.offset}
		default:
			return affine{}, false
		}

		return out, !math.IsNaN(out.coefficient) && !math.IsInf(out.coefficient, 0) && !math.IsNaN(out.offset) && !math.IsInf(out.offset, 0)
	}

	return affine{}, false
}
