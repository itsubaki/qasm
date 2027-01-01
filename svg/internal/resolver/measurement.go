package resolver

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (r *resolver) measurement(qubits []ir.Qubit, clbits []ir.Clbit) error {
	if err := semantic.UniqueQubits(qubits); err != nil {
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

		r.out.Ops = append(r.out.Ops, m)
	}

	return nil
}

func (r *resolver) measure(expr *ir.MeasureExpr, target ir.Expr, operator string) error {
	if target == nil {
		reg, err := r.quantum(expr.Operand)
		if err != nil {
			return err
		}

		return r.measurement(reg.qubits, nil)
	}

	resolve := func(expr ir.Expr) (measurementTarget, error) {
		dst, err := r.measureTarget(expr)
		if err != nil {
			return measurementTarget{}, err
		}

		// Capture the left operand before source indices can change it.
		if operator == "&=" || operator == "|=" {
			dst.capture(operator[:1])
		}

		return dst, nil
	}

	return eval.Assign(target, expr.Operand, resolve, func(source ir.Expr, _ measurementTarget) (register, error) {
		return r.quantum(source)
	}, r.writeMeasurement)
}

type measurementTarget struct {
	wires        register
	ref          arrayRef
	result       bits
	preserveOnes bool
	nonzero      nonzeroSet
}

// A zero survives AND and a one survives OR for either measurement outcome.
func (dst *measurementTarget) capture(op string) {
	ref := dst.ref
	if ref.base == nil {
		return
	}

	src, _ := ref.base.value.(runtimeValue)
	dst.result = make(bits, len(dst.wires.clbits))
	if src.array != nil && src.typ.ScalarBit() {
		for i := range dst.result {
			path := ref.path(i)
			cell := src.cell(path)
			dst.result[i] = knownBits(cell).at(0).binary(op, unknownBit)

			if op == "|" && !dst.preserveOnes {
				_, set := rowCells(fixedCell(src.array.items, cellAxes(path[:len(path)-1])))
				dst.preserveOnes = set != nil || src.array.nonzeroRow != nil
			}
		}

		return
	}

	left := ref.base.load()
	if src.array != nil {
		left = src.cell(ref.path(0))
	}

	known := knowledge(left)
	if op == "|" {
		dst.nonzero = known.nonzero
		dst.preserveOnes = dst.nonzero != nil
	}

	for i := range dst.result {
		pos := i
		if ref.bits != nil {
			pos = int(ref.bits[i])
		}

		dst.result[i] = known.bits.at(pos).binary(op, unknownBit)
	}
}

// The destination is a single cell or a row with one varying axis.
func (ref arrayRef) path(i int) []int {
	if len(ref.axes) == 0 {
		return nil
	}

	path := make([]int, len(ref.axes))
	for j, axis := range ref.axes {
		path[j] = int(axis.Start)
		if axis.Step != 0 {
			path[j] = int(axis.At(i))
		}
	}

	return path
}

func (r *resolver) writeMeasurement(dst measurementTarget, src register) error {
	if err := r.measureInto(src, dst.wires); err != nil {
		return err
	}

	if !dst.preserveOnes && !slices.ContainsFunc(dst.result, func(b bit) bool { return b != unknownBit }) {
		dst.ref.invalidate()
		return nil
	}

	ref := dst.ref
	typ, _ := ref.base.value.(runtimeValue)
	if typ.array != nil && typ.typ.ScalarBit() {
		for i, b := range dst.result {
			cell := destination{
				binding:      ref.base,
				preserveOnes: dst.preserveOnes,
				typ: runtimeValue{
					typ: typ.typ,
				},
				path: ref.path(i),
			}
			if err := r.store(cell, b.scalar()); err != nil {
				return err
			}
		}

		return nil
	}

	target := destination{
		binding:      ref.base,
		preserveOnes: dst.preserveOnes,
		typ:          runtimeScalar("bit", value.Unsized),
		positions:    ref.bits,
		path:         ref.path(0),
	}

	if dst.wires.array {
		target.typ = runtimeVector(len(dst.result))
		result := knownValue{bits: dst.result}
		if ref.bits == nil {
			result.nonzero = dst.nonzero
		}

		return r.store(target, result.pack())
	}

	return r.store(target, dst.result[0].scalar())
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
func (r *resolver) measureTarget(target ir.Expr) (measurementTarget, error) {
	base, chain := indexChain(target)
	id, ok := base.(*ir.Identifier)
	if !ok {
		dest, err := r.operand(target)
		return measurementTarget{wires: dest}, err
	}

	v, err := r.writable(id.Name)
	if err != nil {
		return measurementTarget{}, err
	}

	if reg, ok := r.registers[id.Name]; ok {
		return r.registerTarget(target, v, reg, len(chain) > 0)
	}

	src, ok := v.value.(runtimeValue)
	if !ok {
		src = runtimeOperand(v.value)
	}

	if src.typ.Kind == "angle" && src.typ.Width == value.Unsized && !src.typ.DynamicWidth {
		src.typ.Width = value.DefaultAngleWidth
	}

	ref := arrayRef{base: v}
	chain, row, err := r.measureAxes(&ref, src, chain)
	if err != nil {
		return measurementTarget{}, err
	}

	if !src.isWord() && src.typ.Kind != "bit" {
		return measurementTarget{}, fmt.Errorf("undefined register %q", id.Name)
	}

	offsets, multiple, err := r.bitOffsets(&ref, src, chain, row)
	if err != nil {
		return measurementTarget{}, err
	}

	if src.isBitArray() {
		if err := r.limits.cells(src.array.shape); err != nil {
			return measurementTarget{}, err
		}
	}

	return measurementTarget{
		wires: r.measureWires(v, id.Name, src, offsets, multiple),
		ref:   ref,
	}, nil
}

func (r *resolver) registerTarget(target ir.Expr, v *variable, reg register, indexed bool) (measurementTarget, error) {
	dest, err := r.operand(target)
	if err != nil {
		return measurementTarget{}, err
	}

	ref := arrayRef{base: v}
	if indexed && len(reg.clbits) > 0 {
		// Declared bit registers occupy consecutive classical wires.
		for _, bit := range dest.clbits {
			ref.bits = append(ref.bits, int64(bit-reg.clbits[0]))
		}
	}

	return measurementTarget{
		wires: dest,
		ref:   ref,
	}, nil
}

// Resolve array axes before interpreting any remaining indices as word slices.
func (r *resolver) measureAxes(ref *arrayRef, src runtimeValue, chain []*ir.IndexExpr) ([]*ir.IndexExpr, bool, error) {
	var shape []int
	if src.array != nil {
		shape = src.array.shape
	}

	for len(shape) > 0 && len(chain) > 0 {
		selections, remaining, err := r.arraySelections(shape, chain[0].Indices)
		if err != nil {
			return nil, false, err
		}

		for _, sel := range selections {
			if sel.Count < 1 {
				return nil, false, fmt.Errorf("measurement requires static nonempty indices")
			}
		}

		ref.selectAxes(shape, selections)
		shape = remaining
		chain = chain[1:]
	}

	if len(shape) > 0 && (len(shape) != 1 || src.typ.Kind != "bit" || src.typ.Width != value.Unsized) {
		return nil, false, fmt.Errorf("measurement requires a one-dimensional bit array")
	}

	return chain, len(shape) > 0, nil
}

func (r *resolver) bitOffsets(ref *arrayRef, src runtimeValue, chain []*ir.IndexExpr, row bool) ([]int, bool, error) {
	word := src.isWord()
	if src.typ.DynamicWidth || (word && len(chain) == 0) {
		return nil, false, fmt.Errorf("measurement target must be a bit register")
	}

	offsets, err := ref.wireOffsets(src)
	if err != nil {
		return nil, false, err
	}

	offset := offsets[0]
	multiple := row || src.typ.Width != value.Unsized || word
	for i, index := range chain {
		if !multiple || len(index.Indices) != 1 {
			return nil, false, fmt.Errorf("expected one register index")
		}

		indices, array, err := r.indices(index.Indices[0], len(offsets), word)
		if err != nil {
			return nil, false, err
		}

		offsets = selectIndices(offsets, indices)
		multiple = array || (word && i == 0 && len(chain) > 1)
	}

	if src.array == nil || len(chain) > 0 {
		for _, index := range offsets {
			ref.bits = append(ref.bits, int64(index-offset))
		}
	}

	return offsets, multiple, nil
}

func (r *resolver) measureWires(v *variable, name string, src runtimeValue, offsets []int, multiple bool) register {
	if v.wires == nil {
		v.wires = make(map[int]ir.Clbit)
		v.label = r.wireName(name)

		if src.isBitArray() {
			for i := range src.array.shape[0] {
				r.measureWire(v, v.label, i)
			}
		}
	}

	out := register{array: multiple}
	for _, index := range offsets {
		out.clbits = append(out.clbits, r.measureWire(v, v.label, index))
	}

	return out
}

// Flatten the composed selection only after the destination is known
// to be one cell or a single row of scalar bits.
func (ref *arrayRef) wireOffsets(src runtimeValue) ([]int, error) {
	width := max(1, src.typ.Width)
	start, step, count := 0, 1, width
	if src.array != nil {
		shape := src.array.shape
		stride := width
		if ref.axes == nil {
			ref.selectAxes(shape, nil)
		}

		for i := len(shape) - 1; i >= 0; i-- {
			if shape[i] <= 0 || stride > math.MaxInt/shape[i] {
				return nil, fmt.Errorf("invalid register size %d", shape[i])
			}

			axis := ref.axes[i]
			start += int(axis.Start) * stride
			if axis.Step != 0 {
				step, count = int(axis.Step)*stride, axis.Count
			}

			stride *= shape[i]
		}
	}

	offsets := make([]int, count)
	for i := range offsets {
		offsets[i] = start + i*step
	}

	return offsets, nil
}

func (r *resolver) measureWire(v *variable, name string, index int) ir.Clbit {
	if wire, ok := v.wires[index]; ok {
		return wire
	}

	wire := ir.Clbit(len(r.out.Clbits))
	v.wires[index] = wire
	r.out.Clbits = append(r.out.Clbits, ir.Wire{
		Name:  name,
		Index: &index,
	})

	return wire
}
