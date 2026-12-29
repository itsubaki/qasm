package svg

import (
	"fmt"

	"github.com/itsubaki/qasm/ir"
)

func (r *resolver) measurement(qubits []ir.Qubit, clbits []ir.Clbit) error {
	if err := uniqueQubits(qubits); err != nil {
		return err
	}

	if len(clbits) > 0 && len(qubits) != len(clbits) {
		return fmt.Errorf("measurement size mismatch: qubits=%d, bits=%d", len(qubits), len(clbits))
	}

	for i, qubit := range qubits {
		m := &ir.Measurement{
			Qubits: []ir.Qubit{
				qubit,
			},
		}

		if len(clbits) > 0 {
			m.Clbits = []ir.Clbit{
				clbits[i],
			}
		}

		r.ops = append(r.ops, m)
	}

	return nil
}

func (r *resolver) measure(expr *ir.MeasureExpr, target ir.Expr) error {
	reg, err := r.quantum(expr.Operand)
	if err != nil {
		return err
	}

	if target == nil {
		return r.measurement(reg.qubits, nil)
	}

	bits, err := r.measureTarget(target)
	if err != nil {
		return err
	}

	return r.measureInto(reg, bits)
}

func (r *resolver) measureInto(reg, bits register) error {
	if len(bits.clbits) == 0 {
		return fmt.Errorf("measurement target must be a bit register")
	}

	if reg.array != bits.array {
		return fmt.Errorf("measurement size mismatch: scalar and register")
	}

	seen := make(map[ir.Clbit]bool)
	for _, id := range bits.clbits {
		if seen[id] {
			return fmt.Errorf("duplicate measurement target %d", id)
		}

		seen[id] = true
	}

	return r.measurement(reg.qubits, bits.clbits)
}
