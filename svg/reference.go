package svg

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Track the original cells of a mutable argument while evaluating its
// indices once. A nil axis or bit selection denotes the entire variable.
type arrayRef struct {
	base    *variable
	axes    []index.Selection
	bits    []int64
	unknown bool // A runtime slice can change any bit within the original view.
}

// Keep the evaluated operand with its storage until cast dimensions or
// parameter sizes have run. A projected array remains an array regardless
// of the destination element type.
type arraySource struct {
	value     any
	ref       arrayRef
	projected bool
}

func (r *resolver) arrayCastSource(expr ir.Expr) (arraySource, error) {
	var ref arrayRef
	v, word, err := r.evalReference(expr, &ref)
	if err != nil {
		return arraySource{}, err
	}

	// A word slice is already a copy when the index expression finishes.
	if word {
		return arraySource{value: v}, nil
	}

	return ref.source(v), nil
}

func (ref arrayRef) source(v any) arraySource {
	src, ok := v.(runtimeValue)
	if ok && src.isBitArray() && ref.base != nil && ref.base.projection != nil {
		return ref.forward()
	}

	return arraySource{
		value: v,
		ref:   ref,
	}
}

func (s arraySource) load() any {
	v := s.ref.read(s.value)
	if s.projected {
		return arrayOperand(v)
	}

	return v
}

// A bit row passed as array[bit, n] is a view. Later parameter sizes can
// call functions that mutate the same storage through another parameter.
func (v *variable) load() any {
	if v.projection != nil {
		return v.projection.load()
	}

	if src, ok := v.value.(runtimeValue); ok && src.isBitVector() && src.bits != nil {
		return src.bits.pack()
	}

	return v.value
}

func (ref arrayRef) invalidate() {
	v := ref.base
	if v == nil {
		return
	}

	if src, ok := v.value.(runtimeValue); ok && src.array != nil {
		src.array.invalidate(ref.axes, ref.bits)
		return
	}

	src := runtimeOperand(v.value)
	if ref.bits != nil && !src.scalar().ScalarBit() {
		src.bits = knownBits(v.value)
	}

	v.value = src.withoutBits(ref.bits)
}

// A forwarded bit row still points to its original register or array cell.
// Compose slices once at argument evaluation, keeping reads and writes on
// the same storage even across several nested calls.
func (ref arrayRef) forward() arraySource {
	root := *ref.base.projection
	if len(ref.axes) == 0 {
		return root
	}

	axis := ref.axes[0]
	root.value = runtimeVector(axis.Count)

	if axis.Count == index.Unknown {
		root.ref.unknown = true
		return root
	}

	selected := make([]int64, axis.Count)
	for i := range selected {
		selected[i] = axis.At(i)
	}

	root.ref.selectBits(selected)
	return root
}

// Compose register selections without evaluating any subscript twice.
func (ref *arrayRef) selectBits(indices []int64) {
	if ref.bits == nil {
		ref.bits = indices
		return
	}

	ref.bits = selectIndices(ref.bits, indices)
}

func selectIndices[S ~[]E, E any](src S, indices []int64) S {
	out := make(S, len(indices))
	for i, n := range indices {
		out[i] = src[n]
	}

	return out
}

// Recheck a register after later arguments or cast dimensions have run.
// Reuse the original indices so their expressions are evaluated just once.
func (ref arrayRef) read(v any) any {
	if ref.unknown || ref.base == nil {
		return v
	}

	if src, ok := v.(runtimeValue); ok && src.array != nil {
		return v
	}

	reg := runtimeOperand(v)
	if !reg.isBitVector() && !reg.isWord() {
		return v
	}

	// Revisit the cell, not the previously evaluated slice. Word slices
	// are snapshots once the complete index expression has been read.
	v = ref.base.value
	if src, ok := v.(runtimeValue); ok && src.array != nil {
		v = src.selectedCell(ref.axes)
	}

	if ref.bits != nil {
		if bits := knownBits(v); bits != nil {
			return bits.selectBits(ref.bits, true)
		}

		return runtimeScalar("bit", reg.typ.Width)
	}

	return v
}

// Capture the root before evaluating any indices. A cast owns a new
// array, so projections of its cells must keep that temporary alive.
func (r *resolver) evalReference(expr ir.Expr, ref *arrayRef) (any, bool, error) {
	if indexed, ok := expr.(*ir.IndexExpr); ok {
		return r.evalIndex(indexed, ref)
	}

	v, err := r.eval(expr)
	if err != nil {
		return v, false, err
	}

	switch root := expr.(type) {
	case *ir.Identifier:
		ref.base, _ = r.values[root.Name].(*variable)
	case *ir.CastExpr:
		if root.Type.Kind == "array" {
			ref.base = &variable{value: v}
		}
	}

	return v, false, nil
}

func indexChain(expr ir.Expr) (ir.Expr, []*ir.IndexExpr) {
	var chain []*ir.IndexExpr
	for {
		subscript, ok := expr.(*ir.IndexExpr)
		if !ok {
			slices.Reverse(chain)
			return expr, chain
		}

		chain = append(chain, subscript)
		expr = subscript.Value
	}
}

func (r *resolver) arrayArgument(expr ir.Expr, readonly bool) (arraySource, error) {
	root, _ := indexChain(expr)
	switch root := root.(type) {
	case *ir.CastExpr:
		if root.Type.Kind != "array" {
			return arraySource{}, fmt.Errorf("requires an array reference")
		}
	case *ir.Identifier:
		base, _ := r.values[root.Name].(*variable)
		if !readonly && (base == nil || base.readOnly) {
			return arraySource{}, fmt.Errorf("cannot pass a readonly array to a mutable parameter")
		}
	default:
		return arraySource{}, fmt.Errorf("requires an array reference")
	}

	var ref arrayRef
	v, word, err := r.evalReference(expr, &ref)
	if err != nil {
		return arraySource{}, err
	}

	if word {
		return arraySource{}, fmt.Errorf("word slices are not array references")
	}

	source := ref.source(v)
	if src, ok := v.(runtimeValue); !ok || src.array == nil {
		source.projected = true
	}

	return source, nil
}

// Discard only cells that may have changed. Tracking ranges keeps a large
// default-initialized array sparse and preserves known values outside a slice.
func (a *arrayValue) invalidate(axes []index.Selection, bits []int64) {
	if len(axes) == 0 && a.view == nil {
		a.items = nil
		a.zero = false
		a.writes = []arrayWrite{{}}
		return
	}

	if a.view != nil {
		view := arrayRef{axes: slices.Clone(a.view)}
		view.selectAxes(a.shape, axes)
		axes = view.axes
	}

	a.writes = append(a.writes, arrayWrite{
		axes: axes,
		bits: bits,
	})
}

// Scalar subscripts fix an axis. Later subscripts operate on the remaining axes.
func (ref *arrayRef) selectAxes(shape []int, selections []index.Selection) {
	if ref.axes == nil {
		for _, n := range shape {
			ref.axes = append(ref.axes, index.Selection{
				Count: n,
				Step:  1,
			})
		}
	}

	var i int
	for j, axis := range ref.axes {
		if i == len(selections) {
			break
		}

		if axis.Step == 0 {
			continue
		}

		sel := selections[i]
		i++
		sel.Start = axis.Start + axis.Step*sel.Start
		sel.Step *= axis.Step
		if axis.Count < 0 {
			sel.Count = value.Unsized
		}

		ref.axes[j] = sel
	}
}

func (ref arrayRef) empty() bool {
	return slices.ContainsFunc(ref.axes, func(axis index.Selection) bool { return axis.Count == 0 })
}

func (ref arrayRef) overlaps(previous []arrayRef) bool {
	if ref.empty() {
		return false
	}

	bits := make(map[int64]bool)
	for _, bit := range ref.bits {
		if bits[bit] {
			return true
		}

		bits[bit] = true
	}

	for _, other := range previous {
		if ref.base != other.base || other.empty() {
			continue
		}

		if len(ref.axes) == 0 || len(other.axes) == 0 || ref.intersects(other) {
			if ref.bits == nil || other.bits == nil {
				return true
			}

			for _, bit := range other.bits {
				if bits[bit] {
					return true
				}
			}
		}
	}

	return false
}

func (ref arrayRef) intersects(other arrayRef) bool {
	for i, axis := range ref.axes {
		if !axis.Intersects(other.axes[i]) {
			return false
		}
	}

	return true
}
