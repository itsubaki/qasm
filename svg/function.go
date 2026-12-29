package svg

import (
	"fmt"
	"maps"

	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (r *resolver) call(expr *ir.CallExpr, asValue bool) (any, error) {
	function, ok := r.functions[expr.Name]
	if !ok {
		args := make([]any, len(expr.Args))
		static := true
		for i, arg := range expr.Args {
			v, err := r.numericArgument(arg)
			if err != nil {
				return nil, err
			}

			args[i] = v
			static = static && isStatic(v)
		}

		if !static {
			if expr.Name == "mod" && len(args) == 2 {
				return runtimeBinary("mod", args[0], args[1])
			}

			return runtimeValue{
				kind:  "float",
				width: value.Unsized,
			}, nil
		}

		return value.Builtin(expr.Name, args...)
	}

	if len(expr.Args) != len(function.Params) {
		return nil, fmt.Errorf("%s argument count mismatch", expr.Name)
	}

	// Evaluate all arguments in the caller before any signature expressions.
	type argument struct {
		value any
		ref   *arrayRef
	}

	args := make([]argument, len(expr.Args))
	var refs []arrayRef
	for i, arg := range expr.Args {
		var err error
		param := function.Params[i]
		switch param.Type.Kind {
		case "array":
			var ref arrayRef
			args[i].value, ref, err = r.arrayArgument(arg, param.Type.ReadOnly)
			if err != nil {
				return nil, fmt.Errorf("array parameter %q: %w", param.Name, err)
			}

			// Native arrays already share their write history. Only bit rows
			// need a projection back to the register or cell they came from.
			if src, ok := args[i].value.(runtimeValue); (!ok || src.array == nil) && ref.base != nil {
				args[i].ref = &ref
			} else {
				args[i].value = arrayOperand(args[i].value)
			}

			if !param.Type.ReadOnly {
				if ref.overlaps(refs) {
					return nil, fmt.Errorf("overlapping mutable array argument %q", param.Name)
				}

				refs = append(refs, ref)
			}
		case "qubit":
			args[i].value, err = r.quantum(arg)
		default:
			args[i].value, err = r.eval(arg)
			args[i].value = readBits(args[i].value)
		}

		if err != nil {
			return nil, err
		}
	}

	if r.calls >= semantic.MaxCallDepth {
		return nil, fmt.Errorf("function recursion limit exceeded")
	}

	r.calls++

	values, registers := r.values, r.registers
	defer func() {
		r.calls--
		r.values, r.registers = values, registers
	}()
	r.values = maps.Clone(function.values)
	r.registers = maps.Clone(function.registers)

	var qubits []ir.Qubit
	var params []ir.Expr

	seen := make(map[ir.Qubit]bool)
	for i, param := range function.Params {
		if param.Type.Kind != "qubit" {
			v := args[i].value
			binding := &variable{
				value:      v,
				projection: args[i].ref,
				readOnly:   param.Type.ReadOnly,
			}

			if param.Type.Kind == "array" {
				src, ok := binding.load().(runtimeValue)
				if !ok || src.array == nil {
					return nil, fmt.Errorf("array parameter %q requires an array reference", param.Name)
				}

				if err := r.arrayParameter(param.Type, src); err != nil {
					return nil, fmt.Errorf("array parameter %q: %w", param.Name, err)
				}
			} else {
				dst, err := r.scalarType(param.Type)
				if err != nil {
					return nil, err
				}

				binding.value, err = dst.convert(v)
				if err != nil {
					return nil, err
				}
			}

			params = append(params, expr.Args[i])
			delete(r.registers, param.Name)
			r.values[param.Name] = binding
			continue
		}

		reg := args[i].value.(register)
		if param.Type.Size == nil {
			if reg.array {
				return nil, fmt.Errorf("expected scalar qubit for %q", param.Name)
			}
		} else {
			size, err := r.arraySize(param.Type.Size)
			if err != nil {
				return nil, err
			}

			if !reg.array || (size != value.Unsized && len(reg.qubits) != size) {
				return nil, fmt.Errorf("qubit array size mismatch for %q: expected qubit[%d]", param.Name, size)
			}
		}

		delete(r.values, param.Name)
		r.registers[param.Name] = reg
		for _, id := range reg.qubits {
			if seen[id] {
				return nil, fmt.Errorf("duplicate qubit %d in call to %q", id, expr.Name)
			}

			seen[id] = true
			qubits = append(qubits, id)
		}
	}

	var result runtimeValue
	if function.ReturnType != nil {
		typ, err := r.scalarType(*function.ReturnType)
		if err != nil {
			return nil, err
		}

		result = typ
	} else if asValue {
		return nil, fmt.Errorf("void function %q used as a value", expr.Name)
	}

	// The function body is not executed. Do not reuse values that it may
	// have changed through a mutable array or one of its slices.
	for _, ref := range refs {
		ref.base.invalidate(ref.axes, ref.bits)
	}

	if len(qubits) > 0 {
		label := expr.Name
		if len(params) > 0 {
			label += "(" + expressionList(params) + ")"
		}

		r.ops = append(r.ops, &subroutine{
			Name:   label,
			Qubits: qubits,
		})
	} else if !asValue {
		return nil, fmt.Errorf("SVG subroutine %q has no quantum operands", expr.Name)
	}

	if !asValue {
		return nil, nil
	}

	return result, nil
}
