package svg

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/ir"
)

func (r *resolver) operand(expr ir.Expr) (register, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		if reg, ok := r.registers[expr.Name]; ok {
			return reg, nil
		}

		return register{}, fmt.Errorf("undefined register %q", expr.Name)
	case *ir.HardwareQubit:
		id, ok := r.hardware[expr.Index]
		if !ok {
			id = ir.Qubit(len(r.qubits))
			r.hardware[expr.Index] = id
			r.qubits = append(r.qubits, ir.Wire{
				Name: fmt.Sprintf("$%d", expr.Index),
			})
		}

		return register{
			qubits: []ir.Qubit{id},
		}, nil
	case *ir.IndexExpr:
		reg, err := r.operand(expr.Value)
		if err != nil {
			return register{}, err
		}

		if !reg.array || len(expr.Indices) != 1 {
			return register{}, fmt.Errorf("expected one register index")
		}

		indices, array, err := r.indices(expr.Indices[0], reg.size(), false)
		if err != nil {
			return register{}, err
		}

		var qubits []ir.Qubit
		var clbits []ir.Clbit
		for _, i := range indices {
			if reg.qubits != nil {
				qubits = append(qubits, reg.qubits[i])
				continue
			}

			clbits = append(clbits, reg.clbits[i])
		}

		return register{
			qubits: qubits,
			clbits: clbits,
			array:  array,
		}, nil
	case *ir.ConcatExpr:
		var qubits []ir.Qubit
		seen := make(map[ir.Qubit]bool)
		for _, expr := range expr.Values {
			part, err := r.quantum(expr)
			if err != nil {
				return register{}, err
			}

			for _, id := range part.qubits {
				if seen[id] {
					return register{}, fmt.Errorf("duplicate qubit %d in register concatenation", id)
				}

				seen[id] = true
				qubits = append(qubits, id)
			}
		}

		return register{
			qubits: qubits,
			array:  true,
		}, nil
	default:
		return register{}, fmt.Errorf("unsupported SVG operand %T", expr)
	}
}

func (r *resolver) quantum(expr ir.Expr) (register, error) {
	reg, err := r.operand(expr)
	if err != nil {
		return register{}, err
	}

	if len(reg.qubits) == 0 {
		return register{}, fmt.Errorf("expected a nonempty quantum operand")
	}

	return reg, nil
}

func (r *resolver) indices(expr ir.Expr, size int, unsigned bool) ([]int64, bool, error) {
	indices, multiple, err := r.indexSet(expr, size)
	if err != nil {
		return nil, false, err
	}

	if len(indices) == 0 {
		return nil, false, fmt.Errorf("empty index set")
	}

	_, isRange := expr.(*ir.RangeExpr)
	for j, i := range indices {
		if unsigned && !isRange && i < 0 {
			i = index.Normalize(i, size)
			indices[j] = i
		}

		if i < 0 || i >= int64(size) {
			return nil, false, fmt.Errorf("register index %d out of range for size %d", i, size)
		}
	}

	return indices, multiple, nil
}

func (r *resolver) indexSet(expr ir.Expr, size int) ([]int64, bool, error) {
	switch expr := expr.(type) {
	case *ir.SetExpr:
		var indices []int64
		for _, expr := range expr.Values {
			index, err := r.integer(expr)
			if err != nil {
				return nil, false, err
			}

			indices = append(indices, index)
		}

		return indices, true, nil
	case *ir.RangeExpr:
		span, err := index.Range(expr, size, r.indexInteger)
		if err != nil {
			return nil, false, fmt.Errorf("invalid register range: %w", err)
		}

		if span.Count < 0 {
			return nil, false, fmt.Errorf("register range bounds must be static numbers")
		}

		indices := make([]int64, span.Count)
		for i := range indices {
			indices[i] = span.At(i)
		}

		return indices, true, nil
	default:
		index, err := r.integer(expr)
		return []int64{index}, false, err
	}
}
