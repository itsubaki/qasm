package optimizer

import "github.com/itsubaki/qasm/ir"

type scope struct {
	outer  *scope
	values map[string]*ir.Declaration
}

func newScope(outer *scope) *scope {
	return &scope{
		outer:  outer,
		values: make(map[string]*ir.Declaration),
	}
}

func (s *scope) get(name string) *ir.Declaration {
	if value, ok := s.values[name]; ok {
		return value
	}

	if s.outer != nil {
		return s.outer.get(name)
	}

	return nil
}

type rewriter struct {
	expression func(ir.Expr, *scope, bool) (ir.Expr, bool)
	operation  func(ir.Op) (ir.Op, bool)
	sequence   func([]ir.Op) ([]ir.Op, bool)
	changed    bool
}

func (r *rewriter) circuit(circuit *ir.Circuit) (bool, error) {
	circuit.Ops = r.ops(circuit.Ops, newScope(nil))
	return r.changed, nil
}

// Copy nodes per occurrence: a shared node may appear in different lexical
// scopes. Rewriting one occurrence must not affect another's interpretation.
func (r *rewriter) ops(ops []ir.Op, env *scope) []ir.Op {
	if ops == nil {
		return nil
	}

	// Definitions capture a live lexical scope. A later local declaration can
	// shadow an outer constant before a function or gate is called. Reserve
	// every local name so definition bodies never capture that outer value.
	for _, op := range ops {
		switch op := op.(type) {
		case *ir.Declaration:
			env.values[op.Name] = nil
		case *ir.Alias:
			env.values[op.Name] = nil
		case *ir.GateDefinition:
			env.values[op.Name] = nil
		case *ir.FunctionDefinition:
			env.values[op.Name] = nil
		}
	}

	out := make([]ir.Op, len(ops))

	// Functions can be called before any declaration in this scope runs.
	// Rewrite them while local names still mask outer constants, then
	// process the other operations in execution order.
	for i, op := range ops {
		if _, ok := op.(*ir.FunctionDefinition); ok {
			out[i] = r.op(op, env)
		}
	}

	for i, op := range ops {
		if _, ok := op.(*ir.FunctionDefinition); !ok {
			out[i] = r.op(op, env)
		}
	}

	if r.sequence != nil {
		updated, changed := r.sequence(out)
		r.changed = r.changed || changed
		return updated
	}

	return out
}

func (r *rewriter) op(op ir.Op, env *scope) ir.Op {
	out := r.children(op, env)
	if r.operation != nil {
		updated, changed := r.operation(out)
		r.changed = r.changed || changed
		return updated
	}

	return out
}

func (r *rewriter) children(op ir.Op, env *scope) ir.Op {
	switch op := op.(type) {
	case *ir.Gate:
		out := *op
		out.Body = r.ops(op.Body, newScope(env))
		return &out
	case *ir.Reset:
		out := *op
		out.Operand = r.expr(op.Operand, env)
		return &out
	case *ir.Nop:
		out := *op
		out.Operands = r.exprs(op.Operands, env)
		return &out
	case *ir.Barrier:
		out := *op
		out.Operands = r.exprs(op.Operands, env)
		return &out
	case *ir.Declaration:
		out := *op
		out.Type = r.typ(op.Type, env)
		out.Value = r.rewriteExpr(op.Value, env, true)
		env.values[out.Name] = &out
		return &out
	case *ir.Alias:
		out := *op
		out.Value = r.expr(op.Value, env)
		env.values[op.Name] = nil
		return &out
	case *ir.GateCall:
		out := *op
		out.Params = r.exprs(op.Params, env)
		out.Operands = r.exprs(op.Operands, env)
		out.Duration = r.expr(op.Duration, env)

		if op.Modifiers != nil {
			out.Modifiers = make([]ir.GateModifier, len(op.Modifiers))
			for i, mod := range op.Modifiers {
				out.Modifiers[i] = mod
				out.Modifiers[i].Argument = r.expr(mod.Argument, env)
			}
		}

		return &out
	case *ir.GateDefinition:
		out := *op
		env.values[op.Name] = nil
		child := newScope(env)

		for _, name := range op.Params {
			child.values[name] = nil
		}

		for _, name := range op.Qubits {
			child.values[name] = nil
		}

		out.Body = r.ops(op.Body, child)
		return &out
	case *ir.FunctionDefinition:
		out := *op
		child := newScope(env)
		if op.Params != nil {
			out.Params = make([]ir.Parameter, len(op.Params))
			for i, param := range op.Params {
				out.Params[i] = param
				out.Params[i].Type = r.typ(param.Type, child)
				child.values[param.Name] = nil
			}
		}

		if op.ReturnType != nil {
			// Return types are evaluated after the body, which can introduce
			// bindings that shadow names from the definition's outer scope.
			typ := r.typ(*op.ReturnType, newScope(nil))
			out.ReturnType = &typ
		}

		out.Body = r.ops(op.Body, child)
		return &out
	case *ir.Assignment:
		out := *op
		out.Target = r.target(op.Target, env)
		out.Value = r.expr(op.Value, env)
		return &out
	case *ir.ExpressionStatement:
		out := *op
		out.Expression = r.expr(op.Expression, env)
		return &out
	case *ir.Block:
		out := *op
		out.Body = r.ops(op.Body, newScope(env))
		return &out
	case *ir.If:
		out := *op
		out.Condition = r.expr(op.Condition, env)
		out.Then = r.ops(op.Then, newScope(env))
		out.Else = r.ops(op.Else, newScope(env))
		return &out
	case *ir.While:
		out := *op
		out.Condition = r.expr(op.Condition, env)
		out.Body = r.ops(op.Body, newScope(env))
		return &out
	case *ir.For:
		out := *op
		out.Type = r.typ(op.Type, env)
		out.Iterable = r.expr(op.Iterable, env)
		child := newScope(env)
		child.values[op.Variable] = nil
		out.Body = r.ops(op.Body, child)
		return &out
	case *ir.Switch:
		out := *op
		out.Value = r.expr(op.Value, env)

		if op.Cases != nil {
			out.Cases = make([]ir.SwitchCase, len(op.Cases))
			for i, item := range op.Cases {
				out.Cases[i] = item
				out.Cases[i].Values = r.exprs(item.Values, env)
				out.Cases[i].Body = r.ops(item.Body, newScope(env))
			}
		}

		return &out
	case *ir.Return:
		out := *op
		out.Value = r.expr(op.Value, env)
		return &out
	default:
		return op
	}
}

func (r *rewriter) target(expr ir.Expr, env *scope) ir.Expr {
	if index, ok := expr.(*ir.IndexExpr); ok {
		out := *index
		out.Value = r.target(index.Value, env)
		out.Indices = r.exprs(index.Indices, env)
		return &out
	}

	return expr
}

func (r *rewriter) typ(typ ir.Type, env *scope) ir.Type {
	typ.Size = r.expr(typ.Size, env)
	typ.Dimensions = r.exprs(typ.Dimensions, env)
	typ.Rank = r.expr(typ.Rank, env)

	if typ.Element != nil {
		element := r.typ(*typ.Element, env)
		typ.Element = &element
	}

	return typ
}

func (r *rewriter) exprs(exprs []ir.Expr, env *scope) []ir.Expr {
	if exprs == nil {
		return nil
	}

	out := make([]ir.Expr, len(exprs))
	for i, expr := range exprs {
		out[i] = r.expr(expr, env)
	}

	return out
}

func (r *rewriter) expr(expr ir.Expr, env *scope) ir.Expr {
	return r.rewriteExpr(expr, env, false)
}

func (r *rewriter) rewriteExpr(expr ir.Expr, env *scope, initializer bool) ir.Expr {
	if expr == nil {
		return nil
	}

	out := r.expressionChildren(expr, env)
	if r.expression != nil {
		updated, changed := r.expression(out, env, initializer)
		r.changed = r.changed || changed
		return updated
	}

	return out
}

func (r *rewriter) expressionChildren(expr ir.Expr, env *scope) ir.Expr {
	switch expr := expr.(type) {
	case *ir.UnaryExpr:
		out := *expr
		out.Value = r.expr(expr.Value, env)
		return &out
	case *ir.BinaryExpr:
		out := *expr
		out.Left = r.expr(expr.Left, env)
		out.Right = r.expr(expr.Right, env)
		return &out
	case *ir.IndexExpr:
		out := *expr
		out.Value = r.expr(expr.Value, env)
		out.Indices = r.exprs(expr.Indices, env)
		return &out
	case *ir.RangeExpr:
		out := *expr
		out.Start = r.expr(expr.Start, env)
		out.Step = r.expr(expr.Step, env)
		out.Stop = r.expr(expr.Stop, env)
		return &out
	case *ir.ArrayExpr:
		out := *expr
		out.Values = r.exprs(expr.Values, env)
		return &out
	case *ir.SetExpr:
		out := *expr
		out.Values = r.exprs(expr.Values, env)
		return &out
	case *ir.ConcatExpr:
		out := *expr
		out.Values = r.exprs(expr.Values, env)
		return &out
	case *ir.CallExpr:
		out := *expr
		out.Args = r.exprs(expr.Args, env)
		return &out
	case *ir.CastExpr:
		out := *expr
		out.Type = r.typ(expr.Type, env)
		out.Value = r.expr(expr.Value, env)
		return &out
	case *ir.MeasureExpr:
		out := *expr
		out.Operand = r.expr(expr.Operand, env)
		return &out
	default:
		return expr
	}
}
