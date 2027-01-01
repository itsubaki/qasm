package resolver

import (
	"errors"
	"fmt"
	"maps"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (r *resolver) call(expr *ir.CallExpr, asValue bool) (any, error) {
	function, ok := r.functions[expr.Name]
	if !ok {
		return r.callBuiltin(expr)
	}
	if len(expr.Args) != len(function.Params) {
		return nil, fmt.Errorf("%s argument count mismatch", expr.Name)
	}

	args, err := r.evaluateArguments(expr.Args, function.Params)
	if err != nil {
		return nil, err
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

	box, err := r.bindArguments(expr, function.Params, args.values)
	if err != nil {
		return nil, err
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
		return r.evaluatePure(expr, function.pure, result, args.updatedArray)
	}

	// Do not reuse values that an opaque function may
	// have changed through a mutable array or one of its slices.
	for _, ref := range args.mutable {
		ref.invalidate()
	}

	if len(box.Qubits) > 0 {
		r.out.Ops = append(r.out.Ops, box)
	}

	if function.flow&ends != 0 {
		if function.flow != ends {
			return nil, fmt.Errorf("end in %q is not statically known", expr.Name)
		}

		return nil, errEnd
	}

	if len(box.Qubits) == 0 && !asValue {
		return nil, fmt.Errorf("subroutine %q has no quantum operands", expr.Name)
	}

	if !asValue {
		return nil, nil
	}

	return result, nil
}

func (r *resolver) callBuiltin(expr *ir.CallExpr) (any, error) {
	if expr.Name == "sizeof" {
		if n, ok := r.sizes[expr]; ok {
			return n, nil
		}

		return eval.Sizeof(expr.Args, r.shape, r.readOperand)
	}

	read := r.numericArgument
	if value.IsBitBuiltin(expr.Name) {
		read = r.readOperand
	}

	args := make([]any, len(expr.Args))
	static := true
	for i, arg := range expr.Args {
		v, err := read(arg)
		if err != nil {
			return nil, err
		}

		args[i] = v
		static = static && isStatic(v)
	}

	if !static {
		if value.IsBitBuiltin(expr.Name) {
			types := make([]value.Type, len(args))
			for i, arg := range args {
				types[i] = runtimeOperand(arg).scalar()
			}

			t, err := value.BitBuiltinType(expr.Name, types)
			return runtimeValue{typ: t}, err
		}

		if expr.Name == "mod" && len(args) == 2 {
			return runtimeBinary("mod", args[0], args[1])
		}

		return runtimeScalar("float", value.Unsized), nil
	}

	return value.Builtin(expr.Name, args...)
}

func (r *resolver) shape(expr ir.Expr) ([]int, error) {
	if id, _ := semantic.ArrayBase(expr, false); id != nil && r.registers[id.Name].qubits != nil {
		reg, err := r.operand(expr)
		if err != nil {
			return nil, err
		}

		if !reg.array {
			return nil, fmt.Errorf("sizeof requires an array")
		}

		return []int{reg.size()}, nil
	}

	v, err := r.eval(expr)
	if err != nil {
		return nil, err
	}

	if src, ok := v.(runtimeValue); ok && src.array != nil {
		return src.array.shape, nil
	}

	if t := runtimeOperand(v).typ; t.BitVector() {
		return []int{t.Width}, nil
	}

	return nil, fmt.Errorf("sizeof requires an array")
}

type callArguments struct {
	values       []variable
	mutable      []arrayRef
	updatedArray bool
}

// Evaluate all arguments in the caller before any signature expressions.
func (r *resolver) evaluateArguments(expressions []ir.Expr, params []ir.Parameter) (callArguments, error) {
	args := callArguments{
		values: make([]variable, len(expressions)),
	}

	for i, arg := range expressions {
		var err error
		param := params[i]
		switch param.Type.Kind {
		case "array":
			src, err := r.arrayArgument(arg, param)
			if err != nil {
				return callArguments{}, err
			}

			if src.ref.base != nil && src.ref.base.substituted {
				args.updatedArray = true
			}

			if src.projected && src.ref.base != nil {
				args.values[i].projection = &src
			} else {
				args.values[i].value = src.load()
			}

			if !param.Type.ReadOnly {
				if src.ref.overlaps(args.mutable) {
					return callArguments{}, fmt.Errorf("overlapping mutable array argument %q", param.Name)
				}

				args.mutable = append(args.mutable, src.ref)
			}
		case "qubit":
			args.values[i].value, err = r.quantum(arg)
		default:
			args.values[i].value, err = r.eval(arg)
			args.values[i].value = readBits(args.values[i].value)
		}

		if err != nil {
			return callArguments{}, err
		}
	}

	return args, nil
}

func (r *resolver) bindArguments(expr *ir.CallExpr, params []ir.Parameter, args []variable) (*Subroutine, error) {
	box := &Subroutine{
		Name:   expr.Name,
		Values: r.labels,
	}

	seen := make(semantic.QubitSet[ir.Qubit])
	for i, param := range params {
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

			box.Params = append(box.Params, expr.Args[i])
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
		if id, ok := seen.Add(reg.qubits); !ok {
			return nil, fmt.Errorf("duplicate qubit %d in call to %q", id, expr.Name)
		}

		box.Qubits = append(box.Qubits, reg.qubits...)
	}

	return box, nil
}

func (r *resolver) evaluatePure(expr *ir.CallExpr, body ir.Expr, result runtimeValue, updatedArray bool) (any, error) {
	if err := r.limits.pureCall(); err != nil {
		return nil, err
	}

	v, err := r.readOperand(body)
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
