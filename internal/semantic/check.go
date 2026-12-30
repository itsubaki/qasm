// Package semantic checks static constraints on symbolic circuits.
package semantic

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/internal/gatecheck"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

type Symbol struct {
	Type     ir.Type
	Constant bool
	Gate     *ir.GateDefinition
	Function *ir.FunctionDefinition
}

// Scope supplies lexical bindings and evaluation of constant expressions.
// Child must isolate new bindings from the caller.
type Scope interface {
	Child() Scope
	Lookup(string) (Symbol, bool)
	Bind(string, Symbol)
	Declare(*ir.Declaration) error
	Eval(ir.Expr) (any, error)
}

type checker struct {
	Scope
	returnsValue bool
}

func (e checker) enclosed() checker {
	e.Scope = e.Child()
	return e
}

func (e checker) lookupConstant(name string) (bool, bool) {
	s, ok := e.Lookup(name)
	return s.Constant, ok
}

func (e checker) constantExpr(expr ir.Expr) bool {
	return constant.Lookup(e.lookupConstant).Expr(expr)
}

func Check(scope Scope, ops []ir.Op) error {
	return checker{Scope: scope.Child()}.checkBlock(ops)
}

func (e checker) size(x ir.Expr) (int, error) {
	v, err := e.Eval(x)
	if err != nil {
		return 0, err
	}

	n, err := value.Integer(v)
	if err != nil {
		return 0, err
	}

	return eval.Size(n)
}

func (e checker) checkWidth(typ ir.Type) error {
	if err := e.checkTypeCalls(typ); err != nil {
		return err
	}

	return constant.Lookup(e.lookupConstant).CheckWidth(typ, e.size)
}

func (e checker) checkExpressions(exprs ...ir.Expr) error {
	if err := e.checkReferences(exprs...); err != nil {
		return err
	}

	return constant.Lookup(e.lookupConstant).CheckCasts(e.size, exprs...)
}

func (e checker) checkTypeCalls(typ ir.Type) error {
	if err := e.checkReferences(typ.Size, typ.Rank); err != nil {
		return err
	}

	if err := e.checkReferences(typ.Dimensions...); err != nil {
		return err
	}

	if typ.Element != nil {
		return e.checkTypeCalls(*typ.Element)
	}

	return nil
}

// Check subscripts independently of write access, including those nested
// inside casts and function arguments in skipped expressions.
func (e checker) checkReferences(exprs ...ir.Expr) error {
	var err error
	eval.Walk(func(expr ir.Expr) bool {
		if err != nil {
			return false
		}

		switch x := expr.(type) {
		case *ir.CastExpr:
			err = e.checkTypeCalls(x.Type)
		case *ir.CallExpr:
			err = e.checkArrayArgs(x)
		case *ir.IndexExpr:
			_, err = e.indexedType(x)
		}

		return err == nil
	}, exprs...)

	return err
}

func (e checker) checkArrayArgs(call *ir.CallExpr) error {
	sym, ok := e.Lookup(call.Name)
	if !ok || sym.Function == nil {
		return nil
	}

	for i, param := range sym.Function.Params {
		if i >= len(call.Args) || param.Type.Kind != "array" {
			continue
		}

		arg := call.Args[i]
		base, err := ArrayBase(arg, param.Type.ReadOnly)
		if err != nil {
			return fmt.Errorf("array parameter %q %w", param.Name, err)
		}

		// Readonly parameters can borrow a cast temporary without a base.
		if !param.Type.ReadOnly {
			symbol, ok := e.Lookup(base.Name)
			if !ok {
				continue
			}

			if symbol.Constant || symbol.Type.ReadOnly {
				return fmt.Errorf("cannot pass a readonly array to mutable parameter %q", param.Name)
			}
		}

		typ, err := e.declaredType(arg)
		if err != nil {
			return fmt.Errorf("array parameter %q: %w", param.Name, err)
		}

		if !arrayReference(typ) {
			return fmt.Errorf("array parameter %q requires an array reference", param.Name)
		}
	}

	return nil
}

// A bit register shares its cells with an array view. Indexing a numeric
// word instead produces a temporary copy, even when the result is a slice.
func arrayReference(typ ir.Type) bool {
	return typ.Kind == "" || typ.Kind == "array" || typ.Kind == "bit" && typ.Size != nil
}

// Check static constraints even in skipped branches and uncalled functions.
// Only constants need values. Other names shadow outer constants without
// allocating registers, reading inputs or running user code.
func (e checker) checkBlock(ops []ir.Op) error {
	for i, op := range ops {
		if err := e.checkOp(op); err != nil {
			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func (e checker) checkOp(op ir.Op) error {
	switch op := op.(type) {
	case *ir.Declaration:
		if err := e.checkWidth(op.Type); err != nil {
			return err
		}

		if err := e.checkExpressions(op.Value); err != nil {
			return err
		}

		if op.Constant && !op.Input && op.Type.Kind != "qubit" {
			return e.Declare(op)
		}

		typ := op.Type
		typ.ReadOnly = typ.ReadOnly || op.Input
		e.Bind(op.Name, Symbol{Type: typ})
	case *ir.Alias:
		if err := e.checkExpressions(op.Value); err != nil {
			return err
		}

		e.Bind(op.Name, Symbol{Type: ir.Type{Kind: "qubit"}})
	case *ir.Assignment:
		if _, measuring := op.Value.(*ir.MeasureExpr); measuring {
			switch op.Operator {
			case "=", "&=", "|=", "^=":
			default:
				return fmt.Errorf("unsupported measurement assignment %s", op.Operator)
			}
		}

		return e.checkExpressions(op.Target, op.Value)
	case *ir.ExpressionStatement:
		return e.checkExpressions(op.Expression)
	case *ir.Return:
		// A return expression may terminate execution before producing a value.
		if !e.returnsValue && op.Value != nil {
			return fmt.Errorf("void function returned a value")
		}

		if e.returnsValue && op.Value == nil {
			return fmt.Errorf("missing return value")
		}

		return e.checkExpressions(op.Value)
	case *ir.Reset:
		return e.checkExpressions(op.Operand)
	case *ir.Barrier:
		return e.checkExpressions(op.Operands...)
	case *ir.Nop:
		return e.checkExpressions(op.Operands...)
	case *ir.GateCall:
		if err := e.checkExpressions(op.Params...); err != nil {
			return err
		}

		if err := e.checkExpressions(op.Operands...); err != nil {
			return err
		}

		remaining := len(op.Operands)
		for _, mod := range op.Modifiers {
			if err := e.checkExpressions(mod.Argument); err != nil {
				return err
			}

			if mod.Kind != ir.Ctrl && mod.Kind != ir.NegCtrl {
				continue
			}

			if !e.constantExpr(mod.Argument) {
				return fmt.Errorf("control count requires a constant expression")
			}

			v, err := e.Eval(mod.Argument)
			if err != nil {
				return err
			}

			n, err := value.Integer(v)
			if err != nil {
				return err
			}

			count, err := gatecheck.Control(n, remaining)
			if err != nil {
				return err
			}

			remaining -= count
		}

		if remaining != len(op.Operands) {
			arity := -1
			if sym, ok := e.Lookup(op.Name); ok && sym.Gate != nil {
				arity = len(sym.Gate.Qubits)
			} else {
				for name, sig := range ir.BuiltinGates {
					if name == op.Name {
						arity = sig.Targets
						break
					}
				}
			}

			if arity >= 0 {
				if err := gatecheck.Operands(op.Name, len(op.Operands), arity, len(op.Operands)-remaining); err != nil {
					return fmt.Errorf("invalid control count: %w", err)
				}
			}
		}

		return e.checkExpressions(op.Duration)
	case *ir.GateDefinition:
		e.Bind(op.Name, Symbol{Gate: op})
		child := e.enclosed()
		for _, name := range op.Params {
			child.Bind(name, Symbol{})
		}

		for _, name := range op.Qubits {
			child.Bind(name, Symbol{})
		}

		return child.checkBlock(op.Body)
	case *ir.FunctionDefinition:
		e.Bind(op.Name, Symbol{Function: op})
		child := e.enclosed()
		child.returnsValue = op.ReturnType != nil

		for _, param := range op.Params {
			if err := child.checkWidth(param.Type); err != nil {
				return err
			}

			// Resolve #dim before a local declaration can shadow its constants.
			typ := param.Type
			if typ.Rank != nil {
				rank, err := child.size(typ.Rank)
				if err != nil {
					return err
				}

				typ.Rank = &ir.Literal{Value: int64(rank)}
			}

			child.Bind(param.Name, Symbol{Type: typ})
		}

		if op.ReturnType != nil {
			if err := child.checkWidth(*op.ReturnType); err != nil {
				return err
			}
		}

		return child.checkBlock(op.Body)
	case *ir.Block:
		return e.enclosed().checkBlock(op.Body)
	case *ir.If:
		if err := e.checkExpressions(op.Condition); err != nil {
			return err
		}

		if err := e.enclosed().checkBlock(op.Then); err != nil {
			return err
		}

		return e.enclosed().checkBlock(op.Else)
	case *ir.While:
		if err := e.checkExpressions(op.Condition); err != nil {
			return err
		}

		return e.enclosed().checkBlock(op.Body)
	case *ir.For:
		if err := e.checkExpressions(op.Iterable); err != nil {
			return err
		}

		if err := e.checkWidth(op.Type); err != nil {
			return err
		}

		child := e.enclosed()
		child.Bind(op.Variable, Symbol{Type: op.Type})
		return child.checkBlock(op.Body)
	case *ir.Switch:
		if err := e.checkExpressions(op.Value); err != nil {
			return err
		}

		if _, err := SwitchCases(e.Scope, op); err != nil {
			return err
		}

		if err := e.checkSubject(op.Value); err != nil {
			return err
		}

		for _, item := range op.Cases {
			if err := e.enclosed().checkBlock(item.Body); err != nil {
				return err
			}
		}
	}

	return nil
}

func (e checker) checkSubject(expr ir.Expr) error {
	typ, err := e.expressionType(expr)
	if err != nil {
		return fmt.Errorf("switch requires an integer: %w", err)
	}

	if typ.Kind != "" && !typ.CanBeInteger() {
		return fmt.Errorf("switch requires an integer")
	}

	return nil
}

// Infer the result of an expression for both switch subjects and subscripts.
// Preserve a possible integer result when the exponent is unknown.
func (e checker) expressionType(expr ir.Expr) (value.Type, error) {
	switch x := expr.(type) {
	case *ir.Literal:
		if x.Kind == "bitstring" {
			bits, err := value.Literal(x.Kind, x.Value)
			if err != nil {
				return value.Type{}, err
			}

			kind, width := value.OperandType(bits)
			return value.Type{
				Kind:  kind,
				Width: width,
			}, nil
		}
	case *ir.CallExpr:
		if _, defined := e.Lookup(x.Name); !defined && x.Name == "mod" && len(x.Args) == 2 {
			return e.expressionType(&ir.BinaryExpr{
				Operator: "mod",
				Left:     x.Args[0],
				Right:    x.Args[1],
			})
		}
	case *ir.UnaryExpr:
		t, err := e.expressionType(x.Value)
		if err != nil || t.Kind == "" {
			return t, err
		}

		return value.UnaryType(x.Operator, t)
	case *ir.BinaryExpr:
		left, err := e.expressionType(x.Left)
		if err != nil {
			return value.Type{}, err
		}

		right, err := e.expressionType(x.Right)
		if err != nil {
			return value.Type{}, err
		}

		if left.Kind == "" || right.Kind == "" {
			return value.Type{}, nil
		}

		rhs := value.Operand{Type: right}
		if x.Operator == "**" && e.constantExpr(x.Right) {
			rhs.Constant, _ = e.Eval(x.Right)
		}

		return value.BinaryType(x.Operator, value.Operand{Type: left}, rhs)
	}

	t, err := e.declaredType(expr)
	if err != nil {
		return value.Type{}, err
	}

	// An omitted angle width still contributes its default precision
	// to an integer quotient.
	if t.Kind == "angle" && t.Size == nil {
		return value.Type{
			Kind:  "angle",
			Width: value.DefaultAngleWidth,
		}, nil
	}

	return value.Type{
		Kind:         t.Kind,
		Width:        value.Unsized,
		DynamicWidth: t.Size != nil,
	}, nil
}

func (e checker) declaredType(expr ir.Expr) (ir.Type, error) {
	switch x := expr.(type) {
	case *ir.Literal:
		if x.Kind != "" {
			return ir.Type{Kind: x.Kind}, nil
		}

		kind, _ := value.OperandType(x.Value)
		return ir.Type{Kind: kind}, nil
	case *ir.Identifier:
		if sym, ok := e.Lookup(x.Name); ok {
			return sym.Type, nil
		}
	case *ir.CastExpr:
		return x.Type, nil
	case *ir.IndexExpr:
		return e.indexedType(x)
	case *ir.CallExpr:
		if sym, ok := e.Lookup(x.Name); ok {
			if sym.Function != nil {
				if sym.Function.ReturnType == nil {
					return ir.Type{Kind: "void"}, nil
				}

				return *sym.Function.ReturnType, nil
			}
		} else {
			return ir.Type{Kind: "float"}, nil
		}
	case *ir.MeasureExpr:
		return ir.Type{Kind: "bit"}, nil
	case *ir.ArrayExpr, *ir.SetExpr:
		return ir.Type{Kind: "array"}, nil
	}

	return ir.Type{}, nil
}

// Apply each bracket to the view left by the preceding bracket. Ranges
// preserve axes, but each axis can be selected only once per bracket.
func (e checker) indexedType(expr *ir.IndexExpr) (ir.Type, error) {
	var chain []*ir.IndexExpr
	for {
		chain = append(chain, expr)
		parent, ok := expr.Value.(*ir.IndexExpr)
		if !ok {
			break
		}

		expr = parent
	}

	typ, err := e.declaredType(expr.Value)
	if err != nil {
		return ir.Type{}, err
	}

	// Operators and builtins can preserve the width of their operands.
	// An unknown width is enough to distinguish a register from a scalar.
	var sized bool
	switch expr.Value.(type) {
	case *ir.UnaryExpr, *ir.BinaryExpr, *ir.CallExpr:
		result, err := e.expressionType(expr.Value)
		if err != nil {
			return ir.Type{}, err
		}

		typ.Kind = result.Kind
		sized = result.DynamicWidth || result.Width != value.Unsized
	}

	rank := len(typ.Dimensions)
	if typ.Kind == "array" && typ.Rank != nil {
		if !e.constantExpr(typ.Rank) {
			return ir.Type{}, nil
		}

		n, err := e.size(typ.Rank)
		if err != nil {
			return ir.Type{}, nil
		}

		rank = n
	}

	var word bool
	for _, sub := range slices.Backward(chain) {
		if typ.Kind != "array" {
			if typ.Kind == "bit" && typ.Size == nil && !sized {
				return ir.Type{}, fmt.Errorf("cannot index scalar bit")
			}

			if len(sub.Indices) != 1 {
				return ir.Type{}, fmt.Errorf("expected one register index, got %d", len(sub.Indices))
			}

			switch typ.Kind {
			case "float", "bool", "complex", "duration", "stretch":
				return ir.Type{}, fmt.Errorf("cannot index %s", exprtext.Text(sub.Value))
			case "int", "uint", "angle":
				if typ.Size == nil && !sized && typ.Kind != "angle" {
					return ir.Type{}, fmt.Errorf("cannot index %s", exprtext.Text(sub.Value))
				}

				// The first selection on a word always creates a temporary
				// register, even for one bit. Later selections use bit rules.
				word = true
				sized = true
				typ = ir.Type{Kind: "bit"}
				continue
			}

			switch sub.Indices[0].(type) {
			case *ir.RangeExpr, *ir.SetExpr:
				continue
			default:
				sized = false
				typ = ir.Type{Kind: "bit"}
			}

			continue
		}

		if typ.Element == nil {
			return ir.Type{}, nil
		}

		if len(sub.Indices) > rank {
			return ir.Type{}, fmt.Errorf("too many array indices: got=%d, rank=%d", len(sub.Indices), rank)
		}

		for _, idx := range sub.Indices {
			switch idx.(type) {
			case *ir.SetExpr:
				return ir.Type{}, fmt.Errorf("arrays do not support set indexing")
			case *ir.RangeExpr:
				continue
			default:
				rank--
			}
		}

		if rank == 0 {
			typ = *typ.Element
		}
	}

	if word {
		return ir.Type{Kind: "bit"}, nil
	}

	return typ, nil
}

// The nil key denotes default. A matching case can itself have an empty body.
func SwitchCases(scope Scope, op *ir.Switch) (map[any][]ir.Op, error) {
	e := checker{Scope: scope}
	cases := make(map[any][]ir.Op)
	hasLabel := false
	for _, item := range op.Cases {
		if item.Default {
			cases[nil] = item.Body
			continue
		}

		for _, expr := range item.Values {
			if err := e.checkExpressions(expr); err != nil {
				return nil, err
			}

			if !e.constantExpr(expr) {
				return nil, fmt.Errorf("switch case requires a constant expression")
			}

			val, err := e.Eval(expr)
			if err != nil {
				return nil, err
			}

			label, err := SwitchKey(val)
			if err != nil {
				return nil, err
			}

			if _, ok := cases[label]; ok {
				return nil, fmt.Errorf("duplicate switch case %v", label)
			}

			cases[label] = item.Body
			hasLabel = true
		}
	}

	if !hasLabel {
		return nil, fmt.Errorf("switch requires at least one case")
	}

	return cases, nil
}

func SwitchKey(v any) (any, error) {
	switch n := value.Unwrap(v).(type) {
	case int:
		return SwitchKey(int64(n))
	case int64:
		if n < 0 {
			return n, nil
		}

		return uint(n), nil
	case uint:
		return n, nil
	}

	return nil, fmt.Errorf("switch requires an integer")
}

// SwitchBody validates the labels and selects the matching or default body.
func SwitchBody(scope Scope, op *ir.Switch, subject any) ([]ir.Op, error) {
	key, err := SwitchKey(subject)
	if err != nil {
		return nil, err
	}

	cases, err := SwitchCases(scope, op)
	if err != nil {
		return nil, err
	}

	body, matched := cases[key]
	if !matched {
		body = cases[nil]
	}

	return body, nil
}
