package resolver

import (
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/ir"
)

func (b bindings) capture(dst bindings, expr ir.Expr) bindings {
	eval.Walk(func(x ir.Expr) bool {
		if cast, ok := x.(*ir.CastExpr); ok {
			for typ := &cast.Type; typ != nil; typ = typ.Element {
				dst = b.capture(dst, typ.Size)
				for _, dim := range typ.Dimensions {
					dst = b.capture(dst, dim)
				}
			}
		}

		id, ok := x.(*ir.Identifier)
		if !ok {
			return true
		}

		v, ok := b[id.Name].(*variable)
		if !ok || !v.substituted {
			return true
		}

		n := v.load()
		if !isStatic(n) {
			return true
		}

		if dst == nil {
			dst = make(bindings)
		}

		dst[id.Name] = n
		return true
	}, expr)

	return dst
}

func (r *resolver) pureReturn(fn *ir.FunctionDefinition) ir.Expr {
	if len(fn.Body) != 1 {
		return nil
	}

	ret, ok := fn.Body[0].(*ir.Return)
	if !ok {
		return nil
	}

	for _, p := range fn.Params {
		if p.Type.Kind == "qubit" || p.Type.Kind == "array" && !p.Type.ReadOnly {
			return nil
		}
	}

	result := ret.Value
	eval.Walk(func(x ir.Expr) bool {
		switch x := x.(type) {
		case *ir.MeasureExpr:
			result = nil
		case *ir.CallExpr:
			if f, ok := r.functions[x.Name]; x.Name == fn.Name || ok && f.pure == nil {
				result = nil
			}
		}
		return result != nil
	}, ret.Value)

	return result
}

// Possible exits from an opaque body. Only fallthrough paths reach
// the next statement. A return resumes the caller, end stops it.
type flow uint8

const (
	next flow = 1 << iota
	returns
	ends
	loopExit
)

func (f flow) then(g flow) flow {
	if f&next == 0 {
		return f
	}

	return f&^next | g
}

func (r *resolver) exprFlow(exprs ...ir.Expr) flow {
	f := next
	eval.Walk(func(x ir.Expr) bool {
		switch x := x.(type) {
		case *ir.CallExpr:
			g := r.functions[x.Name].flow
			if g == ends {
				f = ends
			} else {
				f |= g & ends
			}
		case *ir.BinaryExpr:
			if x.Operator != "&&" && x.Operator != "||" {
				return true
			}

			f = f.then(r.exprFlow(x.Left))
			right := r.exprFlow(x.Right)
			if lit, ok := x.Left.(*ir.Literal); ok {
				if yes, known, _ := knownBoolean(lit.Value); known {
					if yes == (x.Operator == "&&") {
						f = f.then(right)
					}

					return false
				}
			}

			f = f.then(next | right)
			return false
		}

		return f != ends
	}, exprs...)

	return f
}

func (r *resolver) bodyFlow(body []ir.Op) flow {
	f := next
	for _, op := range body {
		if f&next == 0 {
			break
		}

		f = f.then(r.opFlow(op))
	}

	return f
}

func (r *resolver) opFlow(op ir.Op) flow {
	switch op := op.(type) {
	case *ir.End:
		return ends
	case *ir.Return:
		return r.exprFlow(op.Value).then(returns)
	case *ir.Break, *ir.Continue:
		return loopExit
	case *ir.Block:
		return r.bodyFlow(op.Body)
	case *ir.If:
		if lit, ok := op.Condition.(*ir.Literal); ok {
			if yes, known, _ := knownBoolean(lit.Value); known {
				if yes {
					return r.bodyFlow(op.Then)
				}

				return r.bodyFlow(op.Else)
			}
		}

		return r.exprFlow(op.Condition).then(r.bodyFlow(op.Then) | r.bodyFlow(op.Else))
	case *ir.Switch:
		var choices flow
		var fallback bool
		for _, c := range op.Cases {
			fallback = fallback || c.Default
			choices |= r.bodyFlow(c.Body)
		}

		if !fallback {
			choices |= next
		}

		return r.exprFlow(op.Value).then(choices)
	case *ir.For:
		return r.exprFlow(op.Iterable).then(next | r.bodyFlow(op.Body)&^loopExit)
	case *ir.While:
		return r.exprFlow(op.Condition).then(next | r.bodyFlow(op.Body)&^loopExit)
	case *ir.ExpressionStatement:
		return r.exprFlow(op.Expression)
	case *ir.Declaration:
		return r.exprFlow(op.Value)
	case *ir.Alias:
		return r.exprFlow(op.Value)
	case *ir.Assignment:
		return r.exprFlow(op.Target, op.Value)
	case *ir.GateCall:
		f := r.exprFlow(op.Params...)
		for _, m := range op.Modifiers {
			f = f.then(r.exprFlow(m.Argument))
		}

		return f.then(r.exprFlow(op.Operands...))
	case *ir.Reset:
		return r.exprFlow(op.Operand)
	case *ir.Barrier:
		return r.exprFlow(op.Operands...)
	case *ir.Nop:
		return r.exprFlow(op.Operands...)
	}

	return next
}
