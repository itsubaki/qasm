package executor

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/matrix"
	"github.com/itsubaki/q/math/vector"
	"github.com/itsubaki/qasm/internal/gatecheck"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/ir"
)

func (e *executor) emit(plan *unitary) error {
	if e.collect != nil {
		*e.collect = append(*e.collect, plan)
		return nil
	}

	return plan.apply(e.state.result.Q, nil, e.tick)
}

func (e *executor) gateCall(op *ir.GateCall) error {
	if op.Duration != nil {
		return fmt.Errorf("gate durations are not supported by the state-vector executor")
	}

	params := make([]float64, len(op.Params))
	for i, expr := range op.Params {
		val, err := e.expr(expr)
		if err != nil {
			return err
		}

		n, err := number(val)
		if err != nil {
			return err
		}

		params[i] = n
	}

	mods := make([]ir.Modifier, len(op.Modifiers))
	var count int
	for i, mod := range op.Modifiers {
		mods[i].Kind = mod.Kind
		if mod.Kind == ir.Inv {
			continue
		}

		val, err := e.expr(mod.Argument)
		if err != nil {
			return err
		}

		if mod.Kind == ir.Pow {
			n, err := number(val)
			if err != nil {
				return err
			}

			mods[i].Power = n
			continue
		}

		n, err := integer(val)
		if err != nil {
			return err
		}

		mods[i].Count, err = gatecheck.Control(n, len(op.Operands)-count)
		if err != nil {
			return err
		}

		count += mods[i].Count
	}

	build, err := e.resolveGate(op.Name, params, len(op.Operands)-count)
	if err != nil {
		return err
	}

	registers := make([]register, len(op.Operands))
	var broadcast semantic.Broadcast
	for i, operand := range op.Operands {
		reg, err := e.quantum(operand)
		if err != nil {
			return err
		}

		registers[i] = reg
		if !reg.array {
			continue
		}

		if !broadcast.Add(len(reg.qubits)) {
			return fmt.Errorf("gate broadcast size mismatch")
		}
	}

	for i := range broadcast.Size() {
		qubits := make([]q.Qubit, len(registers))
		seen := make(map[q.Qubit]bool)
		for j, reg := range registers {
			index := 0
			if reg.array {
				index = i
			}

			qubits[j] = reg.qubits[index]
			if seen[qubits[j]] {
				return fmt.Errorf("duplicate gate operand %d", qubits[j])
			}

			seen[qubits[j]] = true
		}

		plan, err := build(qubits[count:])
		if err != nil {
			return err
		}

		decorated, err := e.decorate(plan, mods, qubits)
		if err != nil {
			return err
		}

		if err := e.emit(decorated); err != nil {
			return err
		}
	}

	return nil
}

type gateBuilder func([]q.Qubit) (*unitary, error)

// Resolve the signature once, even when broadcasting produces no operations.
func (e *executor) resolveGate(name string, params []float64, targets int) (gateBuilder, error) {
	sym, ok := e.env.get(name)
	if !ok {
		sig, err := primitiveSignature(name, params, targets)
		if err != nil {
			return nil, err
		}

		return func(ids []q.Qubit) (*unitary, error) {
			return buildPrimitive(sig, name, params, ids)
		}, nil
	}

	def, ok := sym.value.(*definition)
	if !ok || def.gate == nil {
		return nil, fmt.Errorf("%q is not a gate", name)
	}

	if err := gatecheck.Parameters(name, len(params), len(def.gate.Params)); err != nil {
		return nil, err
	}

	if err := gatecheck.Operands(name, targets, len(def.gate.Qubits), 0); err != nil {
		return nil, err
	}

	return func(ids []q.Qubit) (*unitary, error) {
		return e.expandGate(def, params, ids)
	}, nil
}

func (e *executor) expandGate(def *definition, params []float64, targets []q.Qubit) (*unitary, error) {
	if e.calls >= semantic.MaxCallDepth {
		return nil, fmt.Errorf("gate recursion limit exceeded")
	}

	var body []*unitary
	child := *e
	child.env = newScope(def.env)
	child.collect = &body
	child.gateTargets = targets
	child.calls++
	for i, name := range def.gate.Params {
		child.env.symbols[name] = &binding{
			value:    params[i],
			constant: true,
		}
	}

	for i, name := range def.gate.Qubits {
		child.env.symbols[name] = &binding{
			value: register{
				qubits: []q.Qubit{targets[i]},
			},
			constant: true,
		}
	}

	if err := child.run(def.gate.Body); err != nil {
		return nil, err
	}

	return &unitary{
		body:   body,
		repeat: 1,
	}, nil
}

func (e *executor) resolvedGate(op *ir.Gate, mapping []q.Qubit) (*unitary, error) {
	qubits := make([]q.Qubit, len(op.Qubits))
	for i, id := range op.Qubits {
		qubits[i] = q.Qubit(id)
		if mapping != nil {
			qubits[i] = mapping[id]
		}
	}

	controls, err := op.Controls()
	if err != nil {
		return nil, err
	}

	targets := qubits[len(controls):]
	var plan *unitary
	if op.Body == nil {
		base, err := primitive(op.Name, op.Params, targets)
		if err != nil {
			return nil, err
		}

		plan = base
	} else {
		plan = &unitary{
			repeat: 1,
		}

		for _, operation := range op.Body {
			switch operation.(type) {
			case *ir.Barrier, *ir.Nop:
				continue
			}

			gate, ok := operation.(*ir.Gate)
			if !ok {
				return nil, fmt.Errorf("non-unitary operation in resolved gate")
			}

			child, err := e.resolvedGate(gate, targets)
			if err != nil {
				return nil, err
			}

			plan.body = append(plan.body, child)
		}
	}

	return e.decorate(plan, op.Modifiers, qubits)
}

func (e *executor) decorate(plan *unitary, mods []ir.Modifier, qubits []q.Qubit) (*unitary, error) {
	ids := make([]ir.Qubit, len(qubits))
	for i, id := range qubits {
		ids[i] = ir.Qubit(id)
	}

	gate := &ir.Gate{
		Qubits:    ids,
		Modifiers: mods,
	}

	controls, err := gate.Controls()
	if err != nil {
		return nil, err
	}

	// Control commutes with inverse and spectral powers. Keeping controls on
	// the outside also preserves the controlled global phase of a composite.
	for _, mod := range slices.Backward(mods) {
		switch mod.Kind {
		case ir.Inv:
			plan = plan.inverse()
		case ir.Pow:
			powered, err := e.power(plan, mod.Power)
			if err != nil {
				return nil, err
			}

			plan = powered
		}
	}

	return &unitary{
		body:     []*unitary{plan},
		controls: controls,
		repeat:   1,
	}, nil
}

func (e *executor) power(plan *unitary, exponent float64) (*unitary, error) {
	if math.IsNaN(exponent) || math.IsInf(exponent, 0) {
		return nil, fmt.Errorf("non-finite gate power")
	}

	if math.Trunc(exponent) == exponent {
		if exponent < 0 {
			plan = plan.inverse()
			exponent = -exponent
		}

		if exponent >= math.Exp2(64) {
			return nil, fmt.Errorf("gate repetition count out of range")
		}

		return &unitary{
			body:   []*unitary{plan},
			repeat: uint64(exponent),
		}, nil
	}

	qubits := plan.qubits()
	// Fractional composite powers require a dense local matrix, unlike
	// ordinary execution, which applies each instruction to the state vector.
	if limit := e.state.maxFractionalPowerQubits; limit > 0 && len(qubits) > limit {
		return nil, fmt.Errorf("fractional power supports at most %d local qubits", limit)
	}

	indices := make(map[q.Qubit]q.Qubit)
	for i, id := range qubits {
		indices[id] = q.Qubit(i)
	}

	local := plan.remap(indices)
	dim := 1 << len(qubits)
	m := matrix.Zero(dim, dim)
	qsim := q.New()

	for col := range dim {
		amplitude := make([]complex128, dim)
		amplitude[col] = 1
		qsim.Qubit().Set(vector.New(amplitude...))
		if err := local.apply(qsim, nil, e.tick); err != nil {
			return nil, err
		}

		for row, value := range qsim.Amplitude() {
			m.Set(row, col, value)
		}
	}

	powered, err := Pow(m, exponent)
	if err != nil {
		return nil, err
	}

	return &unitary{
		matrix:  powered,
		targets: qubits,
		repeat:  1,
	}, nil
}
