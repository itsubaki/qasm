package lowering

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/ir"
)

func (l *lowerer) size(expr ir.Expr) (int, error) {
	v, err := l.expr(expr)
	if err != nil {
		return 0, err
	}

	n, err := eval.Integer(v)
	if err != nil {
		return 0, err
	}

	if n < 0 || n > math.MaxInt {
		return 0, fmt.Errorf("invalid size %d", n)
	}

	return int(n), nil
}

func (l *lowerer) declaration(op *ir.Declaration) error {
	if _, ok := l.env.symbols[op.Name]; ok {
		return fmt.Errorf("%q redeclared", op.Name)
	}

	typ := op.Type
	if l.inGate && (typ.Kind == "qubit" || typ.Kind == "bit") {
		return fmt.Errorf("register allocation in a gate: %w", ErrNotStatic)
	}

	if typ.Kind == "array" || typ.Kind == "complex" || typ.Kind == "duration" || typ.Kind == "stretch" {
		return fmt.Errorf("type %q: %w", typ.Kind, ErrNotStatic)
	}

	if op.Output && typ.Kind != "bit" {
		return fmt.Errorf("classical output %q: %w", op.Name, ErrNotStatic)
	}

	if typ.Size != nil {
		n, err := l.size(typ.Size)
		if err != nil {
			return err
		}

		typ.Size = &ir.Literal{Value: int64(n)}
	}

	if typ.Kind == "qubit" || typ.Kind == "bit" {
		if op.Input || op.Constant {
			return fmt.Errorf("register input or constant %q: %w", op.Name, ErrNotStatic)
		}

		n := 1
		if typ.Size != nil {
			n = int(typ.Size.(*ir.Literal).Value.(int64))
		}

		if err := l.budget.use(uint64(n)); err != nil {
			return err
		}

		// Evaluate the initializer before publishing the new binding, so it can
		// still refer to an outer symbol with the same name.
		var measured *register
		if op.Value != nil {
			if typ.Kind == "qubit" {
				return fmt.Errorf("qubit initializer: %w", ErrNotStatic)
			}

			if measure, ok := op.Value.(*ir.MeasureExpr); ok {
				source, err := l.quantum(measure.Operand)
				if err != nil {
					return err
				}

				measured = &source
			} else {
				v, err := l.expr(op.Value)
				if err != nil {
					return err
				}

				converted, err := l.cast(v, typ)
				if err != nil {
					return err
				}

				if bits, ok := converted.([]bool); ok {
					if slices.Contains(bits, true) {
						return fmt.Errorf("nonzero bit initializer: %w", ErrNotStatic)
					}
				} else if converted != false {
					return fmt.Errorf("nonzero bit initializer: %w", ErrNotStatic)
				}
			}
		}

		reg := register{array: typ.Size != nil, owner: l.out}
		for i := range n {
			wire := ir.Wire{Name: op.Name}
			if reg.array {
				index := i
				wire.Index = &index
			}

			if typ.Kind == "qubit" {
				reg.qubits = append(reg.qubits, ir.Qubit(len(l.out.Qubits)))
				l.out.Qubits = append(l.out.Qubits, wire)
			} else {
				reg.clbits = append(reg.clbits, ir.Clbit(len(l.out.Clbits)))
				l.out.Clbits = append(l.out.Clbits, wire)
			}
		}

		// Non-nil slices distinguish empty quantum and classical registers.
		if typ.Kind == "qubit" && reg.qubits == nil {
			reg.qubits = []ir.Qubit{}
		}

		if typ.Kind == "bit" && reg.clbits == nil {
			reg.clbits = []ir.Clbit{}
		}

		if measured != nil {
			if err := l.emitMeasurement(*measured, &reg); err != nil {
				return err
			}
		}

		return l.env.declare(op.Name, &binding{value: reg, typ: typ, constant: typ.Kind == "qubit"})
	}

	var v any
	if op.Input {
		var ok bool
		v, ok = l.inputs[op.Name]
		if !ok {
			return fmt.Errorf("missing input %q: %w", op.Name, ErrNotStatic)
		}
	} else if op.Value != nil {
		value, err := l.expr(op.Value)
		if err != nil {
			return err
		}

		v = value
	}

	v, err := l.cast(v, typ)
	if err != nil {
		return err
	}

	return l.env.declare(op.Name, &binding{value: v, typ: typ, constant: op.Constant || op.Input})
}

func (l *lowerer) quantum(expr ir.Expr) (register, error) {
	reg, err := l.register(expr)
	if err != nil {
		return register{}, err
	}
	if reg.qubits == nil {
		return register{}, fmt.Errorf("expected quantum operand")
	}
	if reg.owner != l.out {
		return register{}, fmt.Errorf("gate references a nonlocal qubit: %w", ErrNotStatic)
	}
	return reg, nil
}

// register resolves operands without reading classical register contents.
func (l *lowerer) register(expr ir.Expr) (register, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		b, ok := l.env.get(expr.Name)
		if !ok {
			return register{}, fmt.Errorf("undefined register %q", expr.Name)
		}
		reg, ok := b.value.(register)
		if !ok {
			return register{}, fmt.Errorf("%q is not a register", expr.Name)
		}
		return reg, nil
	case *ir.HardwareQubit:
		if l.inGate {
			return register{}, fmt.Errorf("hardware qubit in a gate: %w", ErrNotStatic)
		}
		id, ok := l.hardware[expr.Index]
		if !ok {
			if err := l.budget.use(1); err != nil {
				return register{}, err
			}
			id = ir.Qubit(len(l.out.Qubits))
			l.out.Qubits = append(l.out.Qubits, ir.Wire{Name: fmt.Sprintf("$%d", expr.Index)})
			l.hardware[expr.Index] = id
		}
		return register{qubits: []ir.Qubit{id}, owner: l.out}, nil
	case *ir.IndexExpr:
		reg, err := l.register(expr.Value)
		if err != nil {
			return register{}, err
		}

		return l.indexRegister(reg, expr.Indices)
	case *ir.ConcatExpr:
		out := register{qubits: []ir.Qubit{}, array: true, owner: l.out}
		for _, expr := range expr.Values {
			reg, err := l.quantum(expr)
			if err != nil {
				return register{}, err
			}

			if err := l.budget.use(uint64(len(reg.qubits))); err != nil {
				return register{}, err
			}

			out.qubits = append(out.qubits, reg.qubits...)
		}
		return out, nil
	default:
		return register{}, fmt.Errorf("register operand %T: %w", expr, ErrNotStatic)
	}
}

// indexRegister selects from an already evaluated register, so nested indices
// cannot evaluate the base expression's side effects a second time.
func (l *lowerer) indexRegister(reg register, exprs []ir.Expr) (register, error) {
	if len(exprs) != 1 || !reg.array {
		return register{}, fmt.Errorf("invalid register index")
	}

	n := len(reg.qubits) + len(reg.clbits)
	indices, multiple, err := l.indices(exprs[0], n)
	if err != nil {
		return register{}, err
	}

	out := register{array: multiple, owner: reg.owner}
	if reg.qubits != nil {
		out.qubits = make([]ir.Qubit, len(indices))
		for i, index := range indices {
			out.qubits[i] = reg.qubits[index]
		}
	} else {
		out.clbits = make([]ir.Clbit, len(indices))
		for i, index := range indices {
			out.clbits[i] = reg.clbits[index]
		}
	}

	return out, nil
}

func (l *lowerer) measure(expr *ir.MeasureExpr, target ir.Expr) error {
	if l.inGate {
		return fmt.Errorf("measurement in a gate: %w", ErrNotStatic)
	}

	// Assignments resolve the target before evaluating the measurement operand;
	// either index may call a function that changes a classical variable.
	var bits *register
	if target != nil {
		resolved, err := l.register(target)
		if err != nil {
			return err
		}

		bits = &resolved
	}
	reg, err := l.quantum(expr.Operand)
	if err != nil {
		return err
	}

	return l.emitMeasurement(reg, bits)
}

func (l *lowerer) emitMeasurement(reg register, bits *register) error {
	op := &ir.Measurement{Qubits: reg.qubits}
	if bits != nil {
		if bits.clbits == nil || len(bits.clbits) != len(reg.qubits) || bits.array && !reg.array {
			return fmt.Errorf("measurement target shape mismatch")
		}
		op.Clbits = bits.clbits
	}
	if len(reg.qubits) == 0 {
		return nil
	}

	if !hasDuplicates(op.Qubits) && !hasDuplicates(op.Clbits) {
		l.out.Ops = append(l.out.Ops, op)
		return nil
	}

	if err := l.budget.use(uint64(len(op.Qubits))); err != nil {
		return err
	}

	// Preserve every measurement and write in order. Repeated destinations are
	// overwritten by later results, while repeated sources are measured again.
	for i, id := range op.Qubits {
		measurement := &ir.Measurement{Qubits: []ir.Qubit{id}}
		if len(op.Clbits) > 0 {
			measurement.Clbits = []ir.Clbit{op.Clbits[i]}
		}

		l.out.Ops = append(l.out.Ops, measurement)
	}

	return nil
}

func hasDuplicates[T comparable](ids []T) bool {
	if len(ids) < 2 {
		return false
	}

	seen := make(map[T]bool)
	for _, id := range ids {
		if seen[id] {
			return true
		}

		seen[id] = true
	}

	return false
}

func (l *lowerer) rangeBounds(expr *ir.RangeExpr, length int, indexed bool) (int64, int64, int64, error) {
	start, step, stop := int64(0), int64(1), int64(length-1)
	if !indexed && (expr.Start == nil || expr.Stop == nil) {
		return 0, 0, 0, fmt.Errorf("loop range requires endpoints")
	}
	for i, item := range []ir.Expr{expr.Start, expr.Step, expr.Stop} {
		if item == nil {
			continue
		}
		v, err := l.expr(item)
		if err != nil {
			return 0, 0, 0, err
		}
		n, err := eval.Integer(v)
		if err != nil {
			return 0, 0, 0, err
		}
		*[]*int64{&start, &step, &stop}[i] = n
	}
	if step == 0 {
		return 0, 0, 0, fmt.Errorf("range step must not be zero")
	}
	if indexed && step < 0 {
		if expr.Start == nil {
			start = int64(length - 1)
		}
		if expr.Stop == nil {
			stop = 0
		}
	}
	return start, step, stop, nil
}

func (l *lowerer) indices(expr ir.Expr, length int) ([]int, bool, error) {
	var indices []int
	add := func(v any) error {
		n, err := eval.Integer(v)
		if err != nil {
			return err
		}
		if n < 0 || n >= int64(length) {
			return fmt.Errorf("index %d out of range [0:%d]", n, length)
		}
		if err := l.budget.use(1); err != nil {
			return err
		}
		indices = append(indices, int(n))
		return nil
	}
	switch expr := expr.(type) {
	case *ir.RangeExpr:
		start, step, stop, err := l.rangeBounds(expr, length, true)
		if err != nil {
			return nil, false, err
		}
		for i := start; step > 0 && i <= stop || step < 0 && i >= stop; i += step {
			if err := add(i); err != nil {
				return nil, false, err
			}
			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}
		}
		return indices, true, nil
	case *ir.SetExpr:
		for _, expr := range expr.Values {
			v, err := l.expr(expr)
			if err != nil {
				return nil, false, err
			}
			if err := add(v); err != nil {
				return nil, false, err
			}
		}
		return indices, true, nil
	default:
		v, err := l.expr(expr)
		if err != nil {
			return nil, false, err
		}
		if err := add(v); err != nil {
			return nil, false, err
		}
		return indices, false, nil
	}
}
