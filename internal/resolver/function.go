package resolver

import (
	"errors"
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

			return runtimeScalar("float", value.Unsized), nil
		}

		return value.Builtin(expr.Name, args...)
	}

	if len(expr.Args) != len(function.Params) {
		return nil, fmt.Errorf("%s argument count mismatch", expr.Name)
	}

	// Evaluate all arguments in the caller before any signature expressions.
	args := make([]variable, len(expr.Args))
	var refs []arrayRef
	var updatedArray bool
	for i, arg := range expr.Args {
		var err error
		param := function.Params[i]
		switch param.Type.Kind {
		case "array":
			src, err := r.arrayArgument(arg, param.Type.ReadOnly)
			if err != nil {
				return nil, fmt.Errorf("array parameter %q: %w", param.Name, err)
			}

			if src.ref.base != nil && src.ref.base.substituted {
				updatedArray = true
			}

			if src.projected && src.ref.base != nil {
				args[i].projection = &src
			} else {
				args[i].value = src.load()
			}

			if !param.Type.ReadOnly {
				if src.ref.overlaps(refs) {
					return nil, fmt.Errorf("overlapping mutable array argument %q", param.Name)
				}

				refs = append(refs, src.ref)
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
			binding := &args[i]
			binding.readOnly = param.Type.ReadOnly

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

				binding.value, err = dst.convert(binding.value)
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

	if function.pure != nil {
		if err := r.limits.pureCall(); err != nil {
			return nil, err
		}

		v, err := r.readOperand(function.pure)
		if errors.Is(err, errUnknownCondition) {
			// Neither branch can change the circuit. Preserve the declared type
			// without guessing a measurement or evaluating the skipped operand.
			return result, nil
		}

		if err != nil {
			return nil, err
		}

		converted, err := result.convert(v)
		if err != nil {
			return nil, err
		}

		if updatedArray && isStatic(converted) {
			r.record(expr, converted)
		}

		return converted, nil
	}

	// Do not reuse values that an opaque function may
	// have changed through a mutable array or one of its slices.
	for _, ref := range refs {
		ref.invalidate()
	}

	if len(qubits) > 0 {
		r.out.Ops = append(r.out.Ops, &Subroutine{
			Name:   expr.Name,
			Params: params,
			Values: r.labels,
			Qubits: qubits,
		})
	}

	if function.flow&ends != 0 {
		if function.flow != ends {
			return nil, fmt.Errorf("end in %q is not statically known", expr.Name)
		}

		return nil, errEnd
	}

	if len(qubits) == 0 && !asValue {
		return nil, fmt.Errorf("subroutine %q has no quantum operands", expr.Name)
	}

	if !asValue {
		return nil, nil
	}

	return result, nil
}
