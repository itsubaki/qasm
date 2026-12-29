package svg

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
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

// Resolve a measurement destination as a view of the original storage.
// The flattened offset gives the same wire to overlapping array slices.
func (r *resolver) measureTarget(target ir.Expr) (register, error) {
	base := target
	var chain []*ir.IndexExpr
	for {
		index, ok := base.(*ir.IndexExpr)
		if !ok {
			break
		}

		chain = append(chain, index)
		base = index.Value
	}

	id, ok := base.(*ir.Identifier)
	if !ok {
		return r.operand(target)
	}

	if reg, ok := r.registers[id.Name]; ok {
		dest, err := r.operand(target)
		if v, ok := r.values[id.Name].(*variable); err == nil && ok {
			if len(chain) == 0 {
				v.invalidate(nil, nil)
				return dest, nil
			}

			selected := make(map[ir.Clbit]bool, len(dest.clbits))
			for _, bit := range dest.clbits {
				selected[bit] = true
			}

			var indices []int64
			for i, bit := range reg.clbits {
				if selected[bit] {
					indices = append(indices, int64(i))
				}
			}

			v.invalidate(nil, indices)
		}

		return dest, err
	}

	v, ok := r.values[id.Name].(*variable)
	if !ok {
		return register{}, fmt.Errorf("undefined register %q", id.Name)
	}

	slices.Reverse(chain)
	src, ok := v.value.(runtimeValue)
	if !ok {
		src = runtimeOperand(v.value)
	}

	if src.kind == "angle" && src.width == value.Unsized && !src.dynamicWidth {
		src.width = value.DefaultAngleWidth
	}

	var shape, strides []int
	width := max(1, src.width)
	if src.array != nil {
		shape = slices.Clone(src.array.shape)
		strides = make([]int, len(shape))
		stride := width
		for i := len(shape) - 1; i >= 0; i-- {
			if shape[i] <= 0 || stride > math.MaxInt/shape[i] {
				return register{}, fmt.Errorf("invalid register size %d", shape[i])
			}

			strides[i] = stride
			stride *= shape[i]
		}
	}

	var offset int
	var ref arrayRef
	for len(shape) > 0 && len(chain) > 0 {
		indices := chain[0].Indices
		chain = chain[1:]
		if len(indices) > len(shape) {
			return register{}, fmt.Errorf("too many array indices")
		}

		if ref.axes == nil {
			ref.selectAxes(shape, nil)
		}

		var selections []index.Selection
		var axis int
		for _, subscript := range indices {
			sel, err := index.Select(subscript, shape[axis], r.indexInteger)
			if err != nil {
				return register{}, err
			}

			if sel.Count < 1 {
				return register{}, fmt.Errorf("measurement requires static nonempty indices")
			}

			selections = append(selections, sel)
			offset += int(sel.Start) * strides[axis]
			if sel.Step == 0 {
				shape = slices.Delete(shape, axis, axis+1)
				strides = slices.Delete(strides, axis, axis+1)
				continue
			}

			shape[axis] = sel.Count
			strides[axis] *= int(sel.Step)
			axis++
		}

		ref.selectAxes(nil, selections)
	}

	word := src.isWord()
	if !word && src.kind != "bit" {
		return register{}, fmt.Errorf("undefined register %q", id.Name)
	}

	if src.dynamicWidth || (word && len(chain) == 0) {
		return register{}, fmt.Errorf("measurement target must be a bit register")
	}

	multiple := src.width != value.Unsized || word
	var offsets []int
	if len(shape) > 0 {
		if len(shape) != 1 || src.kind != "bit" || src.width != value.Unsized {
			return register{}, fmt.Errorf("measurement requires a one-dimensional bit array")
		}

		multiple = true
		for i := range shape[0] {
			offsets = append(offsets, offset+i*strides[0])
		}
	} else {
		for i := range width {
			offsets = append(offsets, offset+i)
		}
	}

	for i, index := range chain {
		if !multiple || len(index.Indices) != 1 {
			return register{}, fmt.Errorf("expected one register index")
		}

		indices, array, err := r.indices(index.Indices[0], len(offsets), word)
		if err != nil {
			return register{}, err
		}

		next := make([]int, len(indices))
		for i, n := range indices {
			next[i] = offsets[n]
		}

		offsets, multiple = next, array || (word && i == 0 && len(chain) > 1)
	}

	if src.array != nil {
		if len(chain) > 0 {
			for _, index := range offsets {
				ref.bits = append(ref.bits, int64(index-offset))
			}
		}

		v.invalidate(ref.axes, ref.bits)
	} else {
		indices := make([]int64, len(offsets))
		for i, offset := range offsets {
			indices[i] = int64(offset)
		}

		v.invalidate(nil, indices)
	}

	if v.wires == nil {
		v.wires = make(map[int]ir.Clbit)
		if src.isBitArray() {
			for i := range src.array.shape[0] {
				r.measureWire(v, id.Name, i)
			}
		}
	}

	out := register{array: multiple}
	for _, index := range offsets {
		out.clbits = append(out.clbits, r.measureWire(v, id.Name, index))
	}

	return out, nil
}

func (r *resolver) measureWire(v *variable, name string, index int) ir.Clbit {
	if wire, ok := v.wires[index]; ok {
		return wire
	}

	wire := ir.Clbit(len(r.clbits))
	v.wires[index] = wire
	r.clbits = append(r.clbits, ir.Wire{
		Name:  name,
		Index: &index,
	})

	return wire
}
