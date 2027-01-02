package executor

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (e *executor) call(expr *ir.CallExpr, asValue bool) (any, error) {
	sym, ok := e.env.get(expr.Name)
	if !ok {
		return e.callBuiltin(expr)
	}
	def, ok := sym.value.(*definition)
	if !ok || def.function == nil {
		return nil, fmt.Errorf("%q is not a function", expr.Name)
	}

	if asValue && def.function.ReturnType == nil {
		return nil, fmt.Errorf("void function %q used as a value", expr.Name)
	}

	if e.calls >= semantic.MaxCallDepth {
		return nil, fmt.Errorf("function recursion limit exceeded")
	}

	if len(expr.Args) != len(def.function.Params) {
		return nil, fmt.Errorf("%q argument count mismatch", expr.Name)
	}

	args, err := e.evaluateArguments(expr.Args, def.function.Params)
	if err != nil {
		return nil, err
	}

	child := *e
	child.env = newScope(def.env)
	child.inGateFunction = e.collect != nil
	child.calls++

	if err := child.bindArguments(def.function, args); err != nil {
		return nil, err
	}

	return child.runFunction(def.function)
}

func (e *executor) evaluateArguments(expressions []ir.Expr, params []ir.Parameter) ([]any, error) {
	args := make([]any, len(expressions))
	for i, arg := range expressions {
		param := params[i]
		if param.Type.Kind == "array" {
			err := semantic.CheckArrayAccess(arg, param, func(name string) bool {
				sym, ok := e.env.get(name)
				return ok && (sym.constant || sym.typ.ReadOnly)
			})
			if err != nil {
				return nil, err
			}
		}

		val, err := e.expr(arg)
		if err != nil {
			return nil, err
		}

		// Classical register parameters are passed by value; arrays and
		// quantum registers retain their references.
		if param.Type.Kind == "array" {
			if reg, ok := val.(register); ok && reg.qubits == nil && reg.array {
				val = reg.bitArray()
			}

			args[i] = val
		} else {
			args[i] = read(val)
		}
	}

	return args, nil
}

func (e *executor) bindArguments(fn *ir.FunctionDefinition, args []any) error {
	seen := make(semantic.QubitSet[q.Qubit])
	mutable := make(map[any]bool)
	for i, param := range fn.Params {
		typ, err := e.resolveType(param.Type)
		if err != nil {
			return err
		}

		var val any
		if typ.Kind == "array" {
			arr, ok := args[i].(*array)
			if !ok {
				return fmt.Errorf("array parameter %q requires an array reference", param.Name)
			}

			if err := e.arrayArgument(arr, typ); err != nil {
				return err
			}

			if !typ.ReadOnly && !arr.claim(mutable) {
				return fmt.Errorf("overlapping mutable array argument %q", param.Name)
			}

			val = arr
		} else {
			converted, err := e.cast(args[i], typ)
			if err != nil {
				return err
			}

			val = converted
			if typ.Kind == "qubit" {
				if id, ok := seen.Add(converted.(register).qubits); !ok {
					return fmt.Errorf("duplicate qubit %d in call to %q", id, fn.Name)
				}
			}

			if typ.Kind == "bit" {
				val = classical(converted, typ.Size != nil)
			}
		}

		e.env.symbols[param.Name] = &binding{
			value:    val,
			typ:      typ,
			constant: typ.ReadOnly || typ.Kind == "qubit",
		}
	}

	// Resolve the signature before local declarations can shadow its constants.
	e.returnType = ir.Type{}
	if fn.ReturnType != nil {
		typ, err := e.resolveType(*fn.ReturnType)
		if err != nil {
			return err
		}

		e.returnType = typ
	}

	return nil
}

func (e *executor) runFunction(fn *ir.FunctionDefinition) (any, error) {
	err := e.run(fn.Body)
	if ret, ok := errors.AsType[*returned](err); ok {
		if fn.ReturnType == nil {
			if ret.value != nil {
				return nil, fmt.Errorf("void function returned a value")
			}

			return nil, nil
		}

		if ret.value == nil {
			return nil, fmt.Errorf("missing return value")
		}

		return e.cast(ret.value, e.returnType)
	}

	if err != nil {
		return nil, err
	}

	if fn.ReturnType != nil {
		return nil, fmt.Errorf("function %q did not return a value", fn.Name)
	}

	return nil, nil
}

func (e *executor) callBuiltin(expr *ir.CallExpr) (any, error) {
	if expr.Name == "sizeof" {
		if n, ok := e.sizes[expr]; ok {
			return n, nil
		}

		return eval.Sizeof(expr.Args, e.shape, e.operand)
	}

	// Builtins consume values. Read each argument before evaluating the next
	// so a later mutation cannot change an earlier bit row.
	args := make([]any, len(expr.Args))
	for i, x := range expr.Args {
		arg, err := e.operand(x)
		if err != nil {
			return nil, err
		}

		switch arg.(type) {
		case value.Bit, []bool:
			if !value.IsBitBuiltin(expr.Name) {
				return nil, fmt.Errorf("bit register is not a numeric argument")
			}
		}

		args[i] = arg
	}

	return value.Builtin(expr.Name, args...)
}

// Array views share leaf bindings. Register views wrap the same bits
// in new bindings, so compare their underlying cells instead.
func (a *array) claim(seen map[any]bool) bool {
	for _, item := range a.items {
		switch v := item.value.(type) {
		case *array:
			if !v.claim(seen) {
				return false
			}
		case register:
			for _, bit := range v.clbits {
				if seen[bit] {
					return false
				}

				seen[bit] = true
			}
		default:
			if seen[item] {
				return false
			}

			seen[item] = true
		}
	}

	return true
}

func (e *executor) shape(expr ir.Expr) ([]int, error) {
	v, err := e.expr(expr)
	if err != nil {
		return nil, err
	}

	switch a := v.(type) {
	case *array:
		return e.dimensions(a)
	case register:
		if a.array {
			return []int{len(a.qubits) + len(a.clbits)}, nil
		}
	case []bool:
		return []int{len(a)}, nil
	}

	return nil, fmt.Errorf("sizeof requires an array")
}

func (e *executor) dimensions(arr *array) ([]int, error) {
	var dimensions []int
	for _, expr := range arr.typ.Dimensions {
		size, err := e.size(expr)
		if err != nil {
			return nil, err
		}

		dimensions = append(dimensions, size)
	}

	return dimensions, nil
}

func (e *executor) arrayArgument(arr *array, typ ir.Type) error {
	dimensions, err := e.dimensions(arr)
	if err != nil {
		return err
	}

	if err := semantic.CheckShape(typ, dimensions, e.size); err != nil {
		return err
	}

	if !reflect.DeepEqual(arr.typ.Element, typ.Element) {
		return fmt.Errorf("array element type mismatch")
	}

	return nil
}
