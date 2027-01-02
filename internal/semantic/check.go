// Package semantic checks static constraints on symbolic circuits.
package semantic

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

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
	Child(Sizes) Scope
	Lookup(string) (Symbol, bool)
	Bind(string, Symbol)
	Declare(*ir.Declaration) error
	Eval(ir.Expr) (any, error)
}

// Sizes holds sizeof results for one lexical scope during static validation.
// Evaluators use these values without allocating the underlying arrays.
type Sizes map[*ir.CallExpr]uint

type checker struct {
	Scope
	sizes          Sizes
	returnType     *ir.Type
	shapeConstants map[string]bool
}

func (e checker) enclosed() checker {
	e.sizes = make(Sizes)
	e.Scope = e.Child(e.sizes)
	e.shapeConstants = maps.Clone(e.shapeConstants)
	return e
}

func (e checker) lookupConstant(name string) (bool, bool) {
	if e.shapeConstants[name] {
		return true, true
	}

	s, ok := e.Lookup(name)
	return s.Constant, ok
}

func (e checker) constantExpr(expr ir.Expr) bool {
	return constant.Lookup(e.lookupConstant).Expr(expr)
}

func Check(scope Scope, ops []ir.Op) error {
	sizes := make(Sizes)
	return checker{
		Scope:          scope.Child(sizes),
		sizes:          sizes,
		shapeConstants: make(map[string]bool),
	}.checkBlock(ops)
}

// The static pass has types but no array storage. Defer shape-dependent
// constants to execution, where each call has its own argument dimensions.
func (e checker) needsShape(expr ir.Expr) bool {
	if e.shapeConstants == nil {
		return false
	}

	var found bool
	eval.Walk(func(v ir.Expr) bool {
		switch x := v.(type) {
		case *ir.CallExpr:
			if x.Name == "sizeof" {
				_, known := e.sizes[x]
				found = found || !known
				return false
			}
		case *ir.Identifier:
			found = found || e.shapeConstants[x.Name]
		case *ir.CastExpr:
			found = found || e.needsShape(x.Type.Size)
		}

		return !found
	}, expr)

	return found
}

func (e checker) Bind(name string, sym Symbol) {
	delete(e.shapeConstants, name)
	e.Scope.Bind(name, sym)
}

// Capture widths in the declaring scope before nested names can shadow them.
func (e checker) capture(t ir.Type) ir.Type {
	freeze := func(x ir.Expr) ir.Expr {
		if x == nil {
			return nil
		}

		// Widths have already been validated. Keep unresolved extents
		// anonymous so they cannot bind to a shadowing declaration.
		n, err := e.size(x)
		if err != nil {
			return x
		}

		return &ir.Literal{Value: int64(n)}
	}

	t.Size = freeze(t.Size)
	t.Dimensions = slices.Clone(t.Dimensions)
	for i, dim := range t.Dimensions {
		t.Dimensions[i] = freeze(dim)
	}

	if t.Element != nil {
		element := e.capture(*t.Element)
		t.Element = &element
	}

	return t
}

func (e checker) size(x ir.Expr) (int, error) {
	if e.needsShape(x) {
		return value.Unsized, nil
	}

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

func (e checker) checkTypeReferences(typ ir.Type) error {
	if err := e.checkExpressions(typ.Size, typ.Rank); err != nil {
		return err
	}

	if err := e.checkExpressions(typ.Dimensions...); err != nil {
		return err
	}

	if typ.Element != nil {
		return e.checkTypeReferences(*typ.Element)
	}

	return nil
}

// Check references and bit widths even in skipped expressions.
func (e checker) checkExpressions(exprs ...ir.Expr) error {
	return eval.Postorder(e.checkExpression, exprs...)
}

func (e checker) checkExpression(expr ir.Expr) error {
	switch x := expr.(type) {
	case *ir.CastExpr:
		if err := e.checkWidth(x.Type); err != nil {
			return err
		}

		return e.checkCast(x)
	case *ir.UnaryExpr:
		if x.Operator == "~" {
			return e.checkBitOperand(x.Value)
		}
	case *ir.BinaryExpr:
		return e.checkBitOperation(x.Operator, x.Left, x.Right)
	case *ir.CallExpr:
		if x.Name == "sizeof" {
			return e.checkSizeof(x)
		}

		if value.IsBitBuiltin(x.Name) {
			_, err := e.expressionType(x)
			return err
		}

		return e.checkArguments(x)
	case *ir.IndexExpr:
		_, err := e.indexedType(x)
		return err
	}

	return nil
}

func (e checker) checkSizeof(call *ir.CallExpr) error {
	if len(call.Args) != 1 && len(call.Args) != 2 {
		return fmt.Errorf("sizeof expects one or two arguments")
	}

	t, err := e.expressionType(call.Args[0])
	if err != nil {
		return err
	}

	rank := t.rank
	if t.BitVector() || t.Kind == "qubit" && (t.Width != value.Unsized || t.DynamicWidth) {
		rank = 1
	} else if t.Kind != "array" && t.Kind != "" {
		return fmt.Errorf("sizeof requires an array")
	}

	var axis int64
	if len(call.Args) == 2 {
		x := call.Args[1]
		if !e.constantExpr(x) || e.needsShape(x) {
			return e.checkInteger(x, "sizeof dimension requires an integer")
		}

		v, err := e.Eval(x)
		if err != nil {
			return err
		}

		axis, err = value.Integer(v)
		if err != nil {
			return fmt.Errorf("sizeof dimension: %w", err)
		}
	}

	if axis < 0 || rank > 0 && axis >= int64(rank) {
		return fmt.Errorf("sizeof dimension %d out of range for rank %d", axis, rank)
	}

	if n := t.extent(int(axis)); n >= 0 && e.constantExpr(call) {
		e.sizes[call] = uint(n)
	}

	return nil
}

func (e checker) checkArguments(call *ir.CallExpr) error {
	sym, ok := e.Lookup(call.Name)
	if !ok || sym.Function == nil {
		return nil
	}

	for i, param := range sym.Function.Params {
		if i >= len(call.Args) {
			break
		}

		arg := call.Args[i]
		if param.Type.Kind != "array" {
			if err := e.checkConversion(e.declared(param.Type), arg); err != nil {
				return err
			}

			continue
		}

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

		if typ.Kind == "" || typ.rank == value.Unsized {
			continue
		}

		shape := typ.shape
		var element value.Type
		if typ.BitVector() {
			shape = []int{typ.Width}
			element = scalarBit()
		} else if typ.element != nil {
			element = e.elementType(*typ.element)
		}

		if err := CheckShape(param.Type, shape, e.capturedSize); err != nil {
			return fmt.Errorf("array parameter %q: %w", param.Name, err)
		}

		if param.Type.Element != nil && element.Kind != "" && !e.elementType(*param.Type.Element).MatchesElement(element) {
			return fmt.Errorf("array parameter %q: array element type mismatch", param.Name)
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

		if err := e.checkConversion(e.declared(op.Type), op.Value); err != nil {
			return err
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

			if e.needsShape(op.Value) || e.needsShape(op.Type.Size) {
				if !e.constantExpr(op.Value) {
					return fmt.Errorf("const %q requires a constant expression", op.Name)
				}

				e.Bind(op.Name, Symbol{Type: e.capture(op.Type), Constant: true})
				e.shapeConstants[op.Name] = true
				return nil
			}

			decl := *op
			decl.Type = e.capture(op.Type)
			delete(e.shapeConstants, op.Name)
			return e.Declare(&decl)
		}

		typ := op.Type
		typ.ReadOnly = typ.ReadOnly || op.Input
		e.Bind(op.Name, Symbol{Type: e.capture(typ)})
	case *ir.Alias:
		if err := e.checkExpressions(op.Value); err != nil {
			return err
		}

		src, err := e.expressionType(op.Value)
		if err != nil {
			return err
		}

		typ := ir.Type{Kind: "qubit"}
		if src.Width != value.Unsized || src.DynamicWidth {
			typ.Size = &ir.Literal{Value: int64(src.Width)}
		}

		e.Bind(op.Name, Symbol{Type: typ})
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

		if err := e.checkExpressions(op.Target, op.Value); err != nil {
			return err
		}

		if op.Operator == "=" {
			dst, err := e.expressionType(op.Target)
			if err != nil {
				return err
			}

			return e.checkConversion(dst, op.Value)
		}
	case *ir.ExpressionStatement:
		return e.checkExpressions(op.Expression)
	case *ir.Return:
		// A return expression may terminate execution before producing a value.
		if e.returnType == nil && op.Value != nil {
			return fmt.Errorf("void function returned a value")
		}

		if e.returnType != nil && op.Value == nil {
			return fmt.Errorf("missing return value")
		}

		if err := e.checkExpressions(op.Value); err != nil {
			return err
		}

		if e.returnType != nil {
			return e.checkConversion(e.declared(*e.returnType), op.Value)
		}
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
		var deferred bool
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

			if e.needsShape(mod.Argument) {
				if err := e.checkInteger(mod.Argument, "control count requires an integer"); err != nil {
					return err
				}

				// Every modifier consumes at least one control. The exact
				// arity is checked when all argument shapes are available.
				deferred = true
				remaining--
				if remaining < 0 {
					return fmt.Errorf("invalid control count")
				}

				continue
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

			if arity >= 0 && (!deferred || remaining < arity) {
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
			child.Bind(name, Symbol{Type: ir.Type{Kind: "qubit"}})
		}

		return child.checkBlock(op.Body)
	case *ir.FunctionDefinition:
		// Retain the signature's lexical widths for calls from inner scopes.
		fn := *op
		fn.Params = slices.Clone(op.Params)
		e.Bind(op.Name, Symbol{Function: &fn})
		child := e.enclosed()

		for i, param := range op.Params {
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

			fn.Params[i].Type = child.capture(typ)
			child.Bind(param.Name, Symbol{Type: fn.Params[i].Type})
		}

		if op.ReturnType != nil {
			if err := child.checkWidth(*op.ReturnType); err != nil {
				return err
			}

			result := child.capture(*op.ReturnType)
			fn.ReturnType = &result
			child.returnType = &result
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
		child.Bind(op.Variable, Symbol{Type: e.capture(op.Type)})
		return child.checkBlock(op.Body)
	case *ir.Switch:
		if err := e.checkExpressions(op.Value); err != nil {
			return err
		}

		if _, err := e.switchCases(op); err != nil {
			return err
		}

		if err := e.checkInteger(op.Value, "switch requires an integer"); err != nil {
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

func (e checker) checkInteger(expr ir.Expr, message string) error {
	typ, err := e.expressionType(expr)
	if err != nil {
		return fmt.Errorf("%s: %w", message, err)
	}

	if typ.Kind != "" && !typ.CanBeInteger() {
		return fmt.Errorf("%s, got %s", message, typ.Kind)
	}

	return nil
}

// The nil key denotes default. A matching case can itself have an empty body.
func (e checker) switchCases(op *ir.Switch) (map[any][]ir.Op, error) {
	cases := make(map[any][]ir.Op)
	var pending []ir.Expr
	for _, item := range op.Cases {
		if item.Default {
			cases[nil] = item.Body
			continue
		}

		for _, expr := range item.Values {
			// Runtime dispatch evaluates labels with the actual bindings.
			// Their types were checked in the lexical declaration scope.
			if e.sizes != nil {
				if err := e.checkExpressions(expr); err != nil {
					return nil, err
				}
			}

			if !e.constantExpr(expr) {
				return nil, fmt.Errorf("switch case requires a constant expression")
			}

			if e.needsShape(expr) {
				if err := e.checkInteger(expr, "switch requires an integer"); err != nil {
					return nil, err
				}

				// Identical constant expressions collide for every possible
				// shape. Compare other labels by value at dispatch.
				for _, prev := range pending {
					if reflect.DeepEqual(prev, expr) {
						return nil, fmt.Errorf("duplicate switch case")
					}
				}

				pending = append(pending, expr)
				continue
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
		}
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

	cases, err := (checker{Scope: scope}).switchCases(op)
	if err != nil {
		return nil, err
	}

	body, matched := cases[key]
	if !matched {
		body = cases[nil]
	}

	return body, nil
}
