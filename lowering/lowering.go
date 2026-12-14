// Package lowering resolves statically determined circuit IR without running a
// quantum simulator. It allocates wires, expands broadcasting and control flow,
// and specializes gate definitions into resolved composite bodies.
package lowering

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/ir"
)

var (
	// ErrNotStatic identifies expressions or operations that cannot be represented
	// by a resolved circuit, including classical reads of measurement results.
	ErrNotStatic = errors.New("cannot lower statically")
	// ErrStepLimit bounds expansion, including loops, calls, wire allocation,
	// and operand copies.
	ErrStepLimit = errors.New("lowering step limit exceeded")
	errBreak     = errors.New("break")
	errContinue  = errors.New("continue")
	errEnd       = errors.New("end")
)

type binding struct {
	value    any
	typ      ir.Type
	constant bool
}

type scope struct {
	outer   *scope
	symbols map[string]*binding
}

func (s *scope) get(name string) (*binding, bool) {
	if b, ok := s.symbols[name]; ok {
		return b, true
	}

	if s.outer != nil {
		return s.outer.get(name)
	}

	return nil, false
}

func (s *scope) declare(name string, b *binding) error {
	if _, ok := s.symbols[name]; ok {
		return fmt.Errorf("%q redeclared", name)
	}

	s.symbols[name] = b
	return nil
}

type definition struct {
	gate     *ir.GateDefinition
	function *ir.FunctionDefinition
	env      *scope
}

type register struct {
	qubits []ir.Qubit
	clbits []ir.Clbit
	array  bool
	owner  *ir.Circuit
}

type budget struct{ steps, max uint64 }

func (b *budget) use(n uint64) error {
	if b.max > 0 && (b.steps > b.max || n > b.max-b.steps) {
		return ErrStepLimit
	}

	b.steps += n
	return nil
}

type lowerer struct {
	out      *ir.Circuit
	env      *scope
	budget   *budget
	inputs   map[string]any
	hardware map[int64]ir.Qubit
	depth    int
	inGate   bool
}

// Lower validates and copies circuit, returning only resolved gates,
// measurements, resets, barriers, and nops. The input is never modified. Scalar
// classical computation is evaluated and discarded; source bindings and
// variable snapshots are not preserved. Classical registers start at zero and
// can only be written by measurements; reading them is unsupported.
//
// Runtime feedback, classical arrays, nonzero bit initializers, classical
// output declarations, and timing operations return ErrNotStatic. Gate modifiers
// retain their order and global-phase semantics; no gate optimization or basis
// decomposition is performed. Expansion defaults to at most 100,000 steps.
// Resolved operations with explicit wire IDs cannot be moved into a specialized
// gate body and return ErrNotStatic; their IDs refer to the enclosing circuit.
// Repeated measurement or reset operands become ordered single-wire operations.
func Lower(circuit *ir.Circuit, options ...Option) (*ir.Circuit, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, fmt.Errorf("lowering input: %w", err)
	}

	out, err := ir.Clone(circuit)
	if err != nil {
		return nil, err
	}

	ops := out.Ops
	out.Ops = nil

	l := &lowerer{
		out:      out,
		env:      &scope{symbols: make(map[string]*binding)},
		budget:   &budget{max: 100_000},
		hardware: make(map[int64]ir.Qubit),
	}

	for _, option := range options {
		option(l)
	}

	for name, value := range map[string]float64{
		"pi":    math.Pi,
		"π":     math.Pi,
		"tau":   2 * math.Pi,
		"τ":     2 * math.Pi,
		"euler": math.E,
		"ℇ":     math.E,
	} {
		l.env.symbols[name] = &binding{value: value, constant: true}
	}

	if err := l.run(ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	if err := ir.Validate(out); err != nil {
		return nil, fmt.Errorf("lowering output: %w", err)
	}

	return out, nil
}

func (l *lowerer) enclosed() *lowerer {
	child := *l
	child.env = &scope{outer: l.env, symbols: make(map[string]*binding)}
	return &child
}

func (l *lowerer) run(ops []ir.Op) error {
	for _, op := range ops {
		if def, ok := op.(*ir.FunctionDefinition); ok {
			if err := l.env.declare(def.Name, &binding{
				value: &definition{
					function: def,
					env:      l.env,
				},
				constant: true,
			}); err != nil {
				return err
			}
		}
	}

	for i, op := range ops {
		if err := l.budget.use(1); err != nil {
			return err
		}

		if err := l.operation(op); err != nil {
			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func (l *lowerer) operation(op ir.Op) error {
	// Input validation checks gate-body syntax. Functions called from gate
	// expressions may perform classical computation, while quantum effects must
	// remain unitary throughout the call chain.
	if l.inGate {
		switch op.(type) {
		case *ir.Measurement, *ir.Reset:
			return fmt.Errorf("gate operation %T: %w", op, ErrNotStatic)
		}
	}
	switch op := op.(type) {
	case *ir.Declaration:
		return l.declaration(op)
	case *ir.GateDefinition:
		return l.env.declare(op.Name, &binding{
			value: &definition{
				gate: op,
				env:  l.env,
			},
			constant: true,
		})
	case *ir.FunctionDefinition:
		return nil
	case *ir.GateCall:
		return l.gateCall(op)
	case *ir.Gate:
		// Incoming resolved IDs are circuit-wide, including in functions called
		// from a gate expression. Only bodies already inside ir.Gate use local IDs.
		if l.inGate && len(op.Qubits) > 0 {
			return fmt.Errorf("resolved gate references nonlocal wires: %w", ErrNotStatic)
		}

		l.out.Ops = append(l.out.Ops, op)
		return nil
	case *ir.Measurement:
		l.out.Ops = append(l.out.Ops, op)
		return nil
	case *ir.Reset:
		if op.Operand != nil {
			reg, err := l.quantum(op.Operand)
			if err != nil {
				return err
			}

			if len(reg.qubits) == 0 {
				return nil
			}

			op = &ir.Reset{Qubits: reg.qubits}
		}

		if hasDuplicates(op.Qubits) {
			if err := l.budget.use(uint64(len(op.Qubits))); err != nil {
				return err
			}

			// Reset is elementwise; retaining repetitions also preserves the
			// simulator's measurement order and random-number consumption.
			for _, id := range op.Qubits {
				l.out.Ops = append(l.out.Ops, &ir.Reset{Qubits: []ir.Qubit{id}})
			}

			return nil
		}

		l.out.Ops = append(l.out.Ops, op)
		return nil
	case *ir.Nop:
		if l.inGate && len(op.Qubits) > 0 {
			return fmt.Errorf("resolved nop references nonlocal wires: %w", ErrNotStatic)
		}

		if err := l.budget.use(uint64(len(op.Qubits))); err != nil {
			return err
		}

		qubits := append([]ir.Qubit(nil), op.Qubits...)
		for _, operand := range op.Operands {
			reg, err := l.quantum(operand)
			if err != nil {
				return err
			}

			if err := l.budget.use(uint64(len(reg.qubits))); err != nil {
				return err
			}

			qubits = append(qubits, reg.qubits...)
		}

		if len(qubits) > 0 {
			l.out.Ops = append(l.out.Ops, &ir.Nop{Qubits: qubits})
		}

		return nil
	case *ir.Barrier:
		if l.inGate && len(op.Qubits) > 0 {
			return fmt.Errorf("resolved barrier references nonlocal wires: %w", ErrNotStatic)
		}

		if err := l.budget.use(uint64(len(op.Qubits))); err != nil {
			return err
		}

		qubits := append([]ir.Qubit(nil), op.Qubits...)
		for _, expr := range op.Operands {
			reg, err := l.quantum(expr)
			if err != nil {
				return err
			}

			if err := l.budget.use(uint64(len(reg.qubits))); err != nil {
				return err
			}

			qubits = append(qubits, reg.qubits...)
		}

		// Resolve an all-wire barrier now: later declarations must not extend it.
		if len(op.Operands) == 0 && len(op.Qubits) == 0 {
			if err := l.budget.use(uint64(len(l.out.Qubits))); err != nil {
				return err
			}

			for i := range l.out.Qubits {
				qubits = append(qubits, ir.Qubit(i))
			}
		}

		// A barrier constrains a set of wires. Keep their first-occurrence order
		// after evaluating every operand, including operands with side effects.
		unique := qubits[:0]
		seen := make(map[ir.Qubit]bool)
		for _, id := range qubits {
			if seen[id] {
				continue
			}

			seen[id] = true
			unique = append(unique, id)
		}

		if len(unique) > 0 {
			l.out.Ops = append(l.out.Ops, &ir.Barrier{Qubits: unique})
		}

		return nil
	case *ir.Alias:
		reg, err := l.quantum(op.Value)
		if err != nil {
			return err
		}

		return l.env.declare(op.Name, &binding{value: reg, constant: true})
	case *ir.Assignment:
		if measure, ok := op.Value.(*ir.MeasureExpr); ok {
			if op.Operator != "=" {
				return fmt.Errorf("compound measurement assignment: %w", ErrNotStatic)
			}

			return l.measure(measure, op.Target)
		}

		name, ok := op.Target.(*ir.Identifier)
		if !ok {
			return fmt.Errorf("indexed classical assignment: %w", ErrNotStatic)
		}

		b, ok := l.env.get(name.Name)
		if !ok || b.constant {
			return fmt.Errorf("invalid assignment target %q", name.Name)
		}

		if _, ok := b.value.(register); ok {
			return fmt.Errorf("classical register assignment: %w", ErrNotStatic)
		}

		left := b.value
		v, err := l.expr(op.Value)
		if err != nil {
			return err
		}

		if op.Operator != "=" {
			updated, err := binary(left, v, strings.TrimSuffix(op.Operator, "="))
			if err != nil {
				return err
			}

			v = updated
		}

		val, err := l.cast(v, b.typ)
		if err != nil {
			return err
		}

		b.value = val
		return nil
	case *ir.ExpressionStatement:
		if measure, ok := op.Expression.(*ir.MeasureExpr); ok {
			return l.measure(measure, nil)
		}

		_, err := l.expr(op.Expression)
		return err
	case *ir.Block:
		return l.enclosed().run(op.Body)
	case *ir.If:
		condition, err := l.condition(op.Condition)
		if err != nil {
			return err
		}

		if condition {
			return l.enclosed().run(op.Then)
		}

		return l.enclosed().run(op.Else)
	case *ir.For:
		return l.forLoop(op)
	case *ir.While:
		for {
			if err := l.budget.use(1); err != nil {
				return err
			}

			condition, err := l.condition(op.Condition)
			if err != nil || !condition {
				return err
			}

			if err := l.enclosed().run(op.Body); err != nil {
				if errors.Is(err, errBreak) {
					return nil
				}

				if !errors.Is(err, errContinue) {
					return err
				}
			}
		}
	case *ir.Switch:
		v, err := l.expr(op.Value)
		if err != nil {
			return err
		}

		var fallback []ir.Op
		for _, item := range op.Cases {
			if item.Default {
				fallback = item.Body
				continue
			}

			for _, candidate := range item.Values {
				other, err := l.expr(candidate)
				if err != nil {
					return err
				}

				equal, err := binary(v, other, "==")
				if err != nil {
					return err
				}

				if equal == true {
					return l.enclosed().run(item.Body)
				}
			}
		}
		return l.enclosed().run(fallback)
	case *ir.Return:
		var v any
		if op.Value != nil {
			val, err := l.expr(op.Value)
			if err != nil {
				return err
			}

			v = val
		}

		return &returned{value: v}
	case *ir.Break:
		return errBreak
	case *ir.Continue:
		return errContinue
	case *ir.End:
		return errEnd
	default:
		return fmt.Errorf("operation %T: %w", op, ErrNotStatic)
	}
}

func (l *lowerer) forLoop(op *ir.For) error {
	run := func(v any) error {
		if err := l.budget.use(1); err != nil {
			return err
		}

		child := l.enclosed()
		v, err := child.cast(v, op.Type)
		if err != nil {
			return err
		}

		child.env.symbols[op.Variable] = &binding{
			value:    v,
			typ:      op.Type,
			constant: true,
		}

		return child.run(op.Body)
	}

	if bounds, ok := op.Iterable.(*ir.RangeExpr); ok {
		start, step, stop, err := l.rangeBounds(bounds, 0, false)
		if err != nil {
			return err
		}

		for i := start; step > 0 && i <= stop || step < 0 && i >= stop; i += step {
			err := run(i)
			if errors.Is(err, errBreak) {
				return nil
			}

			if err != nil && !errors.Is(err, errContinue) {
				return err
			}

			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}
		}

		return nil
	}

	values, err := l.expr(op.Iterable)
	if err != nil {
		return err
	}

	items, ok := values.([]any)
	if !ok {
		return fmt.Errorf("loop iterable %T: %w", values, ErrNotStatic)
	}

	for _, v := range items {
		err := run(v)
		if errors.Is(err, errBreak) {
			return nil
		}

		if err != nil && !errors.Is(err, errContinue) {
			return err
		}
	}

	return nil
}

func (l *lowerer) cast(val any, typ ir.Type) (any, error) {
	switch typ.Kind {
	case "array", "complex", "duration", "stretch":
		return nil, fmt.Errorf("type %q: %w", typ.Kind, ErrNotStatic)
	}

	if typ.Kind == "bit" {
		if phase, ok := val.(*angle.Angle); ok {
			if typ.Size == nil {
				return nil, fmt.Errorf("angle to bit requires an explicit width")
			}

			size, err := l.size(typ.Size)
			if err != nil {
				return nil, err
			}

			if size != int(phase.Bits) {
				return nil, fmt.Errorf("angle to bit width mismatch: got=%d, want=%d", phase.Bits, size)
			}

			bits := make([]bool, size)
			for i := range size {
				bits[size-1-i] = phase.K>>i&1 != 0
			}

			return bits, nil
		}

		if typ.Size == nil {
			if val == nil {
				return false, nil
			}

			if bits, ok := val.([]bool); ok {
				if len(bits) != 1 {
					return nil, fmt.Errorf("expected scalar bit")
				}

				return bits[0], nil
			}

			return boolean(val)
		}

		size, err := l.size(typ.Size)
		if err != nil {
			return nil, err
		}

		if err := l.budget.use(uint64(size)); err != nil {
			return nil, err
		}

		bits := make([]bool, size)
		if val == nil {
			return bits, nil
		}

		if src, ok := val.([]bool); ok {
			if len(src) != size {
				return nil, fmt.Errorf("bit array size mismatch: got=%d, want=%d", len(src), size)
			}

			copy(bits, src)
			return bits, nil
		}

		var n uint64
		if unsigned, ok := val.(uint); ok {
			n = uint64(unsigned)
		} else {
			signed, err := integer(val)
			if err != nil {
				return nil, err
			}
			n = uint64(signed)
		}

		for i := range size {
			bits[size-1-i] = i < 64 && (n>>i)&1 != 0
		}

		return bits, nil
	}

	if typ.Kind == "bool" {
		if val == nil {
			return false, nil
		}

		return boolean(val)
	}

	if val == nil {
		val = int64(0)
	}

	if typ.Kind == "complex" || typ.Kind == "duration" || typ.Kind == "stretch" {
		return nil, fmt.Errorf("unsupported runtime type %q", typ.Kind)
	}

	n, err := number(val)
	if err != nil {
		return nil, err
	}

	switch typ.Kind {
	case "float", "angle":
		if typ.Size != nil {
			size, err := l.size(typ.Size)
			if err != nil {
				return nil, err
			}

			if typ.Kind == "float" && size != 32 && size != 64 || typ.Kind == "angle" && (size < 1 || size > 64) {
				return nil, fmt.Errorf("unsupported %s width %d", typ.Kind, size)
			}

			if typ.Kind == "float" && size == 32 {
				return float64(float32(n)), nil
			}

			if typ.Kind == "angle" {
				if bits, ok := val.([]bool); ok {
					if len(bits) != size {
						return nil, fmt.Errorf("bit to angle width mismatch: got=%d, want=%d", len(bits), size)
					}

					encoded, err := bitInteger(bits)
					if err != nil {
						return nil, err
					}

					// Preserve all encoded bits, including those beyond float64's
					// precision, through assignments and subroutine arguments.
					return &angle.Angle{
						Bits:      uint(size),
						K:         encoded,
						BitString: fmt.Sprintf("%0*b", size, encoded),
					}, nil
				}

				if phase, ok := val.(*angle.Angle); ok && phase.Bits == uint(size) {
					return phase, nil
				}

				return angle.New(uint(size), n), nil
			}
		}

		return n, nil
	case "int", "uint":
		width := 64
		if typ.Size != nil {
			size, err := l.size(typ.Size)
			if err != nil {
				return nil, err
			}

			width = size
		}

		if width < 1 || width > 64 {
			return nil, fmt.Errorf("unsupported integer width %d", width)
		}

		var bits uint64
		switch val := val.(type) {
		case int64:
			bits = uint64(val)
		case uint:
			bits = uint64(val)
		case []bool:
			for _, bit := range val {
				bits <<= 1
				if bit {
					bits++
				}
			}
		default:
			if n < math.MinInt64 || n >= math.Exp2(64) {
				return nil, fmt.Errorf("integer out of range")
			}

			if n < 0 {
				bits = uint64(int64(n))
			} else {
				bits = uint64(n)
			}
		}

		bits &= math.MaxUint64 >> (64 - width)
		if typ.Kind == "uint" {
			return uint(bits), nil
		}

		if width < 64 && bits&(1<<(width-1)) != 0 {
			bits |= math.MaxUint64 << width
		}

		return int64(bits), nil
	default:
		return nil, fmt.Errorf("unsupported runtime type %q", typ.Kind)
	}
}
