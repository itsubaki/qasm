package ir

import (
	"fmt"
	"math"
)

// Validate checks operand bounds, distinct operands, modifier fields, and local
// references in composite bodies. Primitive gate names, parameter signatures,
// and modifier execution semantics belong to the compiler or executor.
func Validate(circuit *Circuit) error {
	if circuit == nil {
		return fmt.Errorf("nil circuit")
	}

	numQubits := len(circuit.Qubits)
	numClbits := len(circuit.Clbits)
	visiting := make(map[*Gate]bool)

	for i, op := range circuit.Ops {
		if err := validate(op, numQubits, numClbits, visiting); err != nil {
			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func validate(op Op, numQubits, numClbits int, visiting map[*Gate]bool) error {
	qubits := func(ids []Qubit, size int) error {
		seen := make(map[Qubit]bool)
		for _, id := range ids {
			if id < 0 || int(id) >= size {
				return fmt.Errorf("qubit %d out of range for size %d", id, size)
			}

			if seen[id] {
				return fmt.Errorf("duplicate qubit %d", id)
			}

			seen[id] = true
		}

		return nil
	}

	switch op := op.(type) {
	case *Gate:
		targets, err := op.Targets()
		if err != nil {
			return err
		}

		if op.Name == "" {
			return fmt.Errorf("gate has no name")
		}

		if err := qubits(op.Qubits, numQubits); err != nil {
			return err
		}

		for _, param := range op.Params {
			if math.IsNaN(param) || math.IsInf(param, 0) {
				return fmt.Errorf("gate %q parameter must be finite", op.Name)
			}
		}

		if visiting[op] {
			return fmt.Errorf("recursive gate %q", op.Name)
		}

		visiting[op] = true
		defer delete(visiting, op)

		for i, child := range op.Body {
			switch child.(type) {
			case *Gate, *Barrier:
			default:
				return fmt.Errorf("gate %q body[%d]: non-unitary gate operation %T", op.Name, i, child)
			}

			if err := validate(child, len(targets), 0, visiting); err != nil {
				return fmt.Errorf("gate %q body[%d]: %w", op.Name, i, err)
			}
		}

		return nil
	case *Measurement:
		if op == nil {
			return fmt.Errorf("nil measurement")
		}

		if len(op.Qubits) == 0 {
			return fmt.Errorf("measurement has no qubits")
		}

		if err := qubits(op.Qubits, numQubits); err != nil {
			return err
		}

		if len(op.Clbits) != 0 && len(op.Clbits) != len(op.Qubits) {
			return fmt.Errorf("measurement size mismatch: qubits=%d, clbits=%d", len(op.Qubits), len(op.Clbits))
		}

		seen := make(map[Clbit]bool)
		for _, clbit := range op.Clbits {
			if clbit < 0 || int(clbit) >= numClbits {
				return fmt.Errorf("clbit %d out of range for size %d", clbit, numClbits)
			}

			if seen[clbit] {
				return fmt.Errorf("duplicate clbit %d", clbit)
			}

			seen[clbit] = true
		}

		return nil
	case *Reset:
		if op == nil {
			return fmt.Errorf("nil reset")
		}

		if len(op.Qubits) == 0 {
			return fmt.Errorf("reset has no qubits")
		}

		return qubits(op.Qubits, numQubits)
	case *Barrier:
		if op == nil {
			return fmt.Errorf("nil barrier")
		}

		return qubits(op.Qubits, numQubits)
	default:
		return fmt.Errorf("unsupported operation %T", op)
	}
}
