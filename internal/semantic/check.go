// Package semantic checks static constraints on symbolic circuits.
package semantic

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/eval"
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
	if err := e.checkTypeReferences(typ); err != nil {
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

func (e checker) checkTypeReferences(typ ir.Type) error {
	if err := e.checkReferences(typ.Size, typ.Rank); err != nil {
		return err
	}

	if err := e.checkReferences(typ.Dimensions...); err != nil {
		return err
	}

	if typ.Element != nil {
		return e.checkTypeReferences(*typ.Element)
	}

	return nil
}

// Check references and bit widths even in skipped expressions.
func (e checker) checkReferences(exprs ...ir.Expr) error {
	var err error
	eval.Walk(func(expr ir.Expr) bool {
		if err != nil {
			return false
		}

		switch x := expr.(type) {
		case *ir.CastExpr:
			if err = e.checkTypeReferences(x.Type); err == nil {
				err = e.checkBitCast(x)
			}
		case *ir.UnaryExpr:
			if x.Operator == "~" {
				err = e.checkBitOperand(x.Value)
			}
		case *ir.BinaryExpr:
			err = e.checkBitOperation(x.Operator, x.Left, x.Right)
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
		unresolved := false
		err := CheckArrayAccess(arg, param, func(name string) bool {
			symbol, ok := e.Lookup(name)
			unresolved = !ok
			return ok && (symbol.Constant || symbol.Type.ReadOnly)
		})
		if err != nil {
			return err
		}

		if unresolved {
			continue
		}

		typ, err := e.expressionType(arg)
		if err != nil {
			return fmt.Errorf("array parameter %q: %w", param.Name, err)
		}

		if !typ.arrayReference() {
			return fmt.Errorf("array parameter %q requires an array reference", param.Name)
		}
	}

	return nil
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

		if op.Type.Kind == "array" && !constant.Lookup(e.lookupConstant).Expr(op.Type.Dimensions...) {
			return fmt.Errorf("array size requires a constant expression")
		}

		if op.Constant && !op.Input && op.Type.Kind != "qubit" {
			if op.Type.Kind == "int" || op.Type.Kind == "uint" {
				src, err := e.expressionType(op.Value)
				if err != nil {
					return err
				}

				if src.Kind == "float" {
					return fmt.Errorf("const float requires an explicit cast to %s", op.Type.Kind)
				}
			}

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

		if err := e.checkBitOperation(op.Operator, op.Target, op.Value); err != nil {
			return err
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
