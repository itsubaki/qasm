package executor

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (e *executor) call(expr *ir.CallExpr, asValue bool) (any, error) {
	if sym, ok := e.env.get(expr.Name); ok {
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

		args := make([]any, len(expr.Args))
		for i, arg := range expr.Args {
			param := def.function.Params[i]
			if param.Type.Kind == "array" {
				base, err := semantic.ArrayBase(arg, param.Type.ReadOnly)
				if err != nil {
					return nil, fmt.Errorf("array parameter %q %w", param.Name, err)
				}

				if !param.Type.ReadOnly {
					sym, ok := e.env.get(base.Name)
					if ok && (sym.constant || sym.typ.ReadOnly) {
						return nil, fmt.Errorf("cannot pass a readonly array to mutable parameter %q", param.Name)
					}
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

		child := *e
		child.env = newScope(def.env)
		child.inGateFunction = e.collect != nil
		child.calls++
		seen := make(map[q.Qubit]bool)
		mutable := make(map[any]bool)
		for i, param := range def.function.Params {
			typ, err := child.resolveType(param.Type)
			if err != nil {
				return nil, err
			}

			var val any
			if typ.Kind == "array" {
				arr, ok := args[i].(*array)
				if !ok {
					return nil, fmt.Errorf("array parameter %q requires an array reference", param.Name)
				}

				if err := child.arrayArgument(arr, typ); err != nil {
					return nil, err
				}

				if !typ.ReadOnly && !arr.claim(mutable) {
					return nil, fmt.Errorf("overlapping mutable array argument %q", param.Name)
				}

				val = arr
			} else {
				converted, err := child.cast(args[i], typ)
				if err != nil {
					return nil, err
				}

				val = converted
				if typ.Kind == "qubit" {
					for _, id := range converted.(register).qubits {
						if seen[id] {
							return nil, fmt.Errorf("duplicate qubit %d in call to %q", id, expr.Name)
						}

						seen[id] = true
					}
				}

				if typ.Kind == "bit" {
					val = classical(converted, typ.Size != nil)
				}
			}

			child.env.symbols[param.Name] = &binding{
				value:    val,
				typ:      typ,
				constant: typ.ReadOnly || typ.Kind == "qubit",
			}
		}

		// Resolve the signature before local declarations can shadow its constants.
		child.returnType = ir.Type{}
		if def.function.ReturnType != nil {
			typ, err := child.resolveType(*def.function.ReturnType)
			if err != nil {
				return nil, err
			}

			child.returnType = typ
		}

		err := child.run(def.function.Body)
		if ret, ok := errors.AsType[*returned](err); ok {
			if def.function.ReturnType == nil {
				if ret.value != nil {
					return nil, fmt.Errorf("void function returned a value")
				}

				return nil, nil
			}

			if ret.value == nil {
				return nil, fmt.Errorf("missing return value")
			}

			return child.cast(ret.value, child.returnType)
		}

		if err != nil {
			return nil, err
		}

		if def.function.ReturnType != nil {
			return nil, fmt.Errorf("function %q did not return a value", expr.Name)
		}

		return nil, nil
	}

	args, err := e.values(expr.Args)
	if err != nil {
		return nil, err
	}

	for _, arg := range args {
		switch read(arg).(type) {
		case value.Bit, []bool:
			return nil, fmt.Errorf("bit register is not a numeric argument")
		}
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

func (e *executor) arrayArgument(arr *array, typ ir.Type) error {
	var dimensions []int
	for _, expr := range arr.typ.Dimensions {
		size, err := e.size(expr)
		if err != nil {
			return err
		}

		dimensions = append(dimensions, size)
	}

	if err := semantic.CheckShape(typ, dimensions, e.size); err != nil {
		return err
	}

	if !reflect.DeepEqual(arr.typ.Element, typ.Element) {
		return fmt.Errorf("array element type mismatch")
	}

	return nil
}
