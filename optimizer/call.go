package optimizer

import (
	"math"
	"reflect"

	"github.com/itsubaki/qasm/ir"
)

// callSymbol deliberately uses one namespace: classical and quantum bindings
// can shadow names used by a gate definition's expressions.
type callSymbol struct {
	literal *ir.Literal
	gate    *ir.GateDefinition
	size    int64
	scalar  bool
}

type callPrimitive struct {
	name   string
	params []float64
}

// cancelStaticCalls is an initial symbolic pass for adjacent, unmodified,
// parameterless single-qubit calls in the circuit's outermost scope. It leaves
// allocation and declarations intact. Dynamic operands, aliases, broadcasting,
// nested scopes, and definitions it cannot prove self-inverse are preserved.
func cancelStaticCalls(circuit *ir.Circuit) (bool, error) {
	return rewriteStaticCalls(circuit, func(left, right *ir.GateCall, symbols map[string]callSymbol) (*ir.GateCall, bool) {
		if staticCallPair(left, right, symbols) {
			return nil, true
		}

		return nil, false
	})
}

func rewriteStaticCalls(circuit *ir.Circuit, pair func(*ir.GateCall, *ir.GateCall, map[string]callSymbol) (*ir.GateCall, bool)) (bool, error) {
	symbols := map[string]callSymbol{
		"pi":  {literal: scalarLiteral(math.Pi)},
		"π":   {literal: scalarLiteral(math.Pi)},
		"tau": {literal: scalarLiteral(2 * math.Pi)},
		"τ":   {literal: scalarLiteral(2 * math.Pi)},
	}
	// Functions are hoisted by the executor, unlike gate definitions.
	for _, op := range circuit.Ops {
		if def, ok := op.(*ir.FunctionDefinition); ok {
			symbols[def.Name] = callSymbol{}
		}
	}

	var changed bool
	out := make([]ir.Op, 0, len(circuit.Ops))
	for _, op := range circuit.Ops {
		switch op := op.(type) {
		case *ir.Declaration:
			symbols[op.Name] = callDeclaration(op, symbols)
		case *ir.GateDefinition:
			symbols[op.Name] = callSymbol{
				gate: op,
			}
		case *ir.Alias:
			symbols[op.Name] = callSymbol{}
		}

		if right, ok := op.(*ir.GateCall); ok && len(out) > 0 {
			if left, ok := out[len(out)-1].(*ir.GateCall); ok {
				if replacement, updated := pair(left, right, symbols); updated {
					out = out[:len(out)-1]
					if replacement != nil {
						out = append(out, replacement)
					}
					changed = true
					continue
				}
			}
		}

		out = append(out, op)
	}

	if changed {
		circuit.Ops = out
	}

	return changed, nil
}

func callDeclaration(op *ir.Declaration, symbols map[string]callSymbol) callSymbol {
	if op.Type.Kind == "qubit" {
		if op.Type.Size == nil {
			return callSymbol{
				size:   1,
				scalar: true,
			}
		}

		if size := callLiteral(op.Type.Size, symbols); size != nil {
			if n, ok := size.Value.(int64); ok && n > 0 {
				return callSymbol{
					size: n,
				}
			}
		}

		return callSymbol{}
	}

	literal := callLiteral(op.Value, symbols)
	if literal == nil {
		return callSymbol{}
	}

	out := *op
	out.Value = literal
	if op.Type.Size != nil {
		size := callLiteral(op.Type.Size, symbols)
		if size == nil {
			return callSymbol{}
		}

		out.Type.Size = size
	}

	return callSymbol{
		literal: constantValue(&out, false),
	}
}

func staticCallPair(left, right *ir.GateCall, symbols map[string]callSymbol) bool {
	if left.Name != right.Name || len(left.Params) != 0 || len(right.Params) != 0 ||
		len(left.Modifiers) != 0 || len(right.Modifiers) != 0 || left.Duration != nil || right.Duration != nil {
		return false
	}

	if len(left.Operands) != 1 || !reflect.DeepEqual(left.Operands, right.Operands) || !staticCallOperand(left.Operands[0], symbols) {
		return false
	}

	primitives, ok := callBody(left.Name, symbols, make(map[*ir.GateDefinition]bool))
	if !ok {
		return false
	}

	// These exact U/global-phase patterns are the conventional X, Y, H, and Z
	// operations. No gate name or approximate matrix equality is used as proof.
	if len(primitives) == 1 {
		return primitives[0].name == "U" && reflect.DeepEqual(primitives[0].params, []float64{0, 0, math.Pi})
	}

	if len(primitives) != 2 || primitives[0].name != "U" || primitives[1].name != "gphase" {
		return false
	}

	u, phase := primitives[0].params, primitives[1].params[0]
	return reflect.DeepEqual(u, []float64{math.Pi, 0, math.Pi}) && phase == -math.Pi/2 ||
		reflect.DeepEqual(u, []float64{math.Pi, math.Pi / 2, math.Pi / 2}) && phase == -math.Pi/2 ||
		reflect.DeepEqual(u, []float64{math.Pi / 2, 0, math.Pi}) && phase == -math.Pi/4
}

func staticCallOperand(expr ir.Expr, symbols map[string]callSymbol) bool {
	switch expr := expr.(type) {
	case *ir.Identifier:
		return symbols[expr.Name].scalar
	case *ir.IndexExpr:
		name, ok := expr.Value.(*ir.Identifier)
		if !ok || len(expr.Indices) != 1 {
			return false
		}

		index, ok := expr.Indices[0].(*ir.Literal)
		if !ok || index.Kind != "" {
			return false
		}

		n, ok := index.Value.(int64)
		binding := symbols[name.Name]
		return ok && !binding.scalar && n >= 0 && n < binding.size
	default:
		return false
	}
}

func callBody(name string, symbols map[string]callSymbol, visiting map[*ir.GateDefinition]bool) ([]callPrimitive, bool) {
	def := symbols[name].gate
	if def == nil || len(def.Params) != 0 || len(def.Qubits) != 1 || visiting[def] || len(visiting) >= 32 {
		return nil, false
	}

	visiting[def] = true
	defer delete(visiting, def)

	local := make(map[string]callSymbol, len(symbols)+1)
	for name, symbol := range symbols {
		local[name] = symbol
	}
	local[def.Qubits[0]] = callSymbol{}

	var out []callPrimitive
	for _, op := range def.Body {
		call, ok := op.(*ir.GateCall)
		if !ok || len(call.Modifiers) != 0 || call.Duration != nil {
			return nil, false
		}

		_, shadowed := local[call.Name]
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

		if !shadowed && (call.Name == "U" || call.Name == "gphase") {
			if call.Name == "U" && len(call.Params) != 3 {
				return nil, false
			}

			params := make([]float64, len(call.Params))
			for i, expr := range call.Params {
				literal := callLiteral(expr, local)
				if literal == nil {
					return nil, false
				}

				number, ok := numeric(literal.Value)
				if !ok {
					return nil, false
				}

				params[i] = number
			}

			out = append(out, callPrimitive{
				name:   call.Name,
				params: params,
			})
		} else {
			if len(call.Params) != 0 {
				return nil, false
			}

			body, ok := callBody(call.Name, local, visiting)
			if !ok {
				return nil, false
			}

			out = append(out, body...)
		}

		// Proofs above need at most two primitives; bound expansion of aliases.
		if len(out) > 2 {
			return nil, false
		}
	}

	return out, true
}

func callLiteral(expr ir.Expr, symbols map[string]callSymbol) *ir.Literal {
	switch expr := expr.(type) {
	case *ir.Literal:
		if expr.Kind == "" {
			return expr
		}
	case *ir.Identifier:
		return symbols[expr.Name].literal
	case *ir.UnaryExpr:
		if operand := callLiteral(expr.Value, symbols); operand != nil {
			return fold(&ir.UnaryExpr{
				Operator: expr.Operator,
				Value:    operand,
			})
		}
	case *ir.BinaryExpr:
		left := callLiteral(expr.Left, symbols)
		right := callLiteral(expr.Right, symbols)
		if left != nil && right != nil {
			return fold(&ir.BinaryExpr{
				Operator: expr.Operator,
				Left:     left,
				Right:    right,
			})
		}
	}

	return nil
}
