package lowering

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/ir"
)

func (l *lowerer) gateCall(op *ir.GateCall) error {
	if op.Duration != nil {
		return fmt.Errorf("gate duration: %w", ErrNotStatic)
	}

	params := make([]float64, len(op.Params))
	for i, expr := range op.Params {
		v, err := l.expr(expr)
		if err != nil {
			return err
		}

		param, err := eval.Number(v)
		if err != nil {
			return err
		}

		params[i] = param
	}

	mods := make([]ir.Modifier, len(op.Modifiers))
	var controls int

	for i, mod := range op.Modifiers {
		mods[i].Kind = mod.Kind
		if mod.Kind == ir.Inv {
			continue
		}

		v, err := l.expr(mod.Argument)
		if err != nil {
			return err
		}

		if mod.Kind == ir.Pow {
			power, err := eval.Number(v)
			if err != nil {
				return err
			}

			mods[i].Power = power
			continue
		}

		n, err := eval.Integer(v)
		if err != nil {
			return err
		}

		if n < 1 || n > int64(len(op.Operands)-controls) {
			return fmt.Errorf("invalid control count %d", n)
		}

		mods[i].Count = int(n)
		controls += int(n)
	}

	registers := make([]register, len(op.Operands))
	broadcast := -1
	for i, expr := range op.Operands {
		reg, err := l.quantum(expr)
		if err != nil {
			return err
		}

		registers[i] = reg
		if !reg.array {
			continue
		}

		if broadcast >= 0 && broadcast != len(reg.qubits) {
			return fmt.Errorf("gate broadcast size mismatch")
		}

		broadcast = len(reg.qubits)
	}

	if broadcast < 0 {
		broadcast = 1
	}

	for i := range broadcast {
		if err := l.budget.use(1); err != nil {
			return err
		}

		qubits := make([]ir.Qubit, len(registers))
		for j, reg := range registers {
			index := 0
			if reg.array {
				index = i
			}

			qubits[j] = reg.qubits[index]
		}

		body, err := l.gateBody(op.Name, params, len(qubits)-controls)
		if err != nil {
			return err
		}

		l.out.Ops = append(l.out.Ops, &ir.Gate{Name: op.Name, Params: params, Qubits: qubits, Modifiers: mods, Body: body})
	}

	return nil
}

func (l *lowerer) gateBody(name string, params []float64, targets int) ([]ir.Op, error) {
	b, ok := l.env.get(name)
	if !ok {
		if err := primitiveSignature(name, len(params), targets); err != nil {
			return nil, err
		}
		return nil, nil
	}

	def, ok := b.value.(*definition)
	if !ok || def.gate == nil {
		return nil, fmt.Errorf("%q is not a gate", name)
	}

	if len(params) != len(def.gate.Params) || targets != len(def.gate.Qubits) {
		return nil, fmt.Errorf("%s: gate parameter or qubit count mismatch", name)
	}

	if l.depth >= 256 {
		return nil, fmt.Errorf("gate recursion limit exceeded: %w", ErrNotStatic)
	}

	child := l.enclosed()
	child.env.outer = def.env
	child.depth++
	child.inGate = true
	child.out = &ir.Circuit{
		Qubits: make([]ir.Wire, targets),
		Ops:    make([]ir.Op, 0),
	}

	for i, name := range def.gate.Params {
		child.env.symbols[name] = &binding{value: params[i], constant: true}
	}

	for i, name := range def.gate.Qubits {
		child.env.symbols[name] = &binding{value: register{qubits: []ir.Qubit{ir.Qubit(i)}, owner: child.out}, constant: true}
	}

	if err := child.run(def.gate.Body); err != nil {
		return nil, err
	}

	// Validate locally, before these indices become part of an enclosing circuit.
	if err := ir.Validate(child.out); err != nil {
		return nil, fmt.Errorf("gate %q: %w", name, err)
	}

	return child.out.Ops, nil
}

func primitiveSignature(name string, params, targets int) error {
	var np, nq int
	switch name {
	case "gphase":
		np = 1
	case "U", "u3":
		np, nq = 3, 1
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "id", "i":
		nq = 1
	case "p", "phase", "rx", "ry", "rz", "u1":
		np, nq = 1, 1
	case "u2":
		np, nq = 2, 1
	case "cx", "CX", "cy", "cz", "ch", "swap":
		nq = 2
	case "cp", "cphase", "crx", "cry", "crz":
		np, nq = 1, 2
	case "cu":
		np, nq = 4, 2
	case "ccx", "cswap":
		nq = 3
	default:
		return fmt.Errorf("unknown primitive gate %q", name)
	}

	if params != np || targets != nq {
		return fmt.Errorf("%s: got %d parameters and %d qubits, want %d and %d", name, params, targets, np, nq)
	}

	return nil
}
