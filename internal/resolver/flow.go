package resolver

import (
	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/ir"
)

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

// Analyze a signature separately: a direct call evaluates it before
// entering the body, while an opaque caller must account for both.
type effects struct {
	exit   flow
	impure bool
}

func (e effects) then(other effects) effects {
	return effects{
		exit:   e.exit.then(other.exit),
		impure: e.impure || other.impure,
	}
}

func (r *resolver) typeEffects(t *ir.Type) effects {
	e := effects{exit: next}
	for ; t != nil; t = t.Element {
		e = e.then(r.expressionEffects(t.Size, t.Rank))
		e = e.then(r.expressionEffects(t.Dimensions...))
	}

	return e
}

func (r *resolver) functionInfo(fn *ir.FunctionDefinition) functionInfo {
	signature := effects{exit: next}
	for _, p := range fn.Params {
		if p.Type.Kind == "qubit" || p.Type.Kind == "array" && !p.Type.ReadOnly {
			signature.impure = true
		}

		signature = signature.then(r.typeEffects(&p.Type))
	}

	signature = signature.then(r.typeEffects(fn.ReturnType))
	info := functionInfo{
		FunctionDefinition: fn,
		values:             r.values,
		registers:          r.registers,
		flow:               r.bodyFlow(fn.Body),
	}
	info.callFlow = signature.exit.then(info.flow)

	if !signature.impure && len(fn.Body) == 1 {
		if ret, ok := fn.Body[0].(*ir.Return); ok && !r.expressionEffects(ret.Value).impure {
			info.pure = ret.Value
		}
	}

	return info
}

// Only evaluate closed expressions. Caller bindings can be shadowed inside
// the opaque body and must never determine which branch it takes.
func (r *resolver) closed(exprs ...ir.Expr) bool {
	return constant.Lookup(func(name string) (bool, bool) {
		_, defined := r.functions[name]
		return false, defined
	}).Expr(exprs...)
}

func (r *resolver) truth(expr ir.Expr) (bool, bool) {
	if !r.closed(expr) {
		return false, false
	}

	v, err := r.readOperand(expr)
	if err != nil {
		return false, false
	}

	yes, known, err := knownBoolean(v)
	return yes, known && err == nil
}

func (r *resolver) expressionEffects(exprs ...ir.Expr) effects {
	e := effects{exit: next}
	eval.Walk(func(x ir.Expr) bool {
		switch x := x.(type) {
		case *ir.MeasureExpr:
			e.impure = true
		case *ir.CastExpr:
			e = e.then(r.typeEffects(&x.Type))
		case *ir.CallExpr:
			if fn, ok := r.functions[x.Name]; ok {
				e.impure = e.impure || fn.pure == nil
				if fn.callFlow == ends {
					e.exit = ends
				} else {
					e.exit |= fn.callFlow & ends
				}
			}
		case *ir.BinaryExpr:
			if x.Operator != "&&" && x.Operator != "||" {
				return true
			}

			e = e.then(r.expressionEffects(x.Left))
			yes, known := r.truth(x.Left)
			if known && yes != (x.Operator == "&&") {
				return false
			}

			right := r.expressionEffects(x.Right)
			if !known {
				right.exit |= next
			}

			e = e.then(right)
			return false
		}

		return true
	}, exprs...)

	return e
}

func (r *resolver) exprFlow(exprs ...ir.Expr) flow {
	return r.expressionEffects(exprs...).exit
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
		if yes, known := r.truth(op.Condition); known {
			if yes {
				return r.bodyFlow(op.Then)
			}

			return r.bodyFlow(op.Else)
		}

		return r.exprFlow(op.Condition).then(r.bodyFlow(op.Then) | r.bodyFlow(op.Else))
	case *ir.Switch:
		closed := r.closed(op.Value)
		for _, c := range op.Cases {
			closed = closed && r.closed(c.Values...)
		}

		if closed {
			if v, err := r.readOperand(op.Value); err == nil {
				if body, err := semantic.SwitchBody(staticScope{resolver: r}, op, v); err == nil {
					return r.bodyFlow(body)
				}
			}
		}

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
		prefix := r.typeEffects(&op.Type).exit.then(r.exprFlow(op.Iterable))
		body := r.bodyFlow(op.Body)
		if body&loopExit != 0 {
			body = body&^loopExit | next
		}

		switch x := op.Iterable.(type) {
		case *ir.RangeExpr:
			if r.closed(x) {
				if indices, err := eval.Range(x, r.number); err == nil {
					for range indices {
						return prefix.then(body)
					}

					return prefix
				}
			}
		case *ir.SetExpr:
			if len(x.Values) > 0 {
				return prefix.then(body)
			}
		}

		return prefix.then(next | body)
	case *ir.While:
		if yes, known := r.truth(op.Condition); known && !yes {
			return next
		}

		return r.exprFlow(op.Condition).then(next | r.bodyFlow(op.Body)&^loopExit)
	case *ir.ExpressionStatement:
		return r.exprFlow(op.Expression)
	case *ir.Declaration:
		return r.typeEffects(&op.Type).exit.then(r.exprFlow(op.Value))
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
