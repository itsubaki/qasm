package resolver

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// An unknown integer can be used in a classical expression. A known
// non-integer type is invalid even when its value is not available.
func (r *resolver) indexInteger(expr ir.Expr) (int64, bool, error) {
	v, err := r.eval(expr)
	if err != nil {
		return 0, false, err
	}

	if src, ok := v.(runtimeValue); ok && !src.canBeInteger() {
		return 0, false, fmt.Errorf("expected an integer, got %s", src.typ.Kind)
	}

	if !isStatic(v) {
		return 0, false, nil
	}

	n, err := value.Integer(v)
	return n, true, err
}

func (r *resolver) arraySize(expr ir.Expr) (int, error) {
	n, known, err := r.indexInteger(expr)
	if err != nil || !known {
		return value.Unsized, err
	}

	return eval.Size(n)
}

// Read a bit array as a register only in value contexts. Indexing and
// reference arguments still need the array's shape and storage identity.
func readBits(v any) any {
	src, ok := v.(runtimeValue)
	if !ok || !src.isBitArray() {
		return v
	}

	return src.bitRow(nil)
}

func (src runtimeValue) bitRow(path []int) any {
	a := src.array
	width := a.shape[len(path)]
	unknown := runtimeVector(width)

	if width == value.Unsized || a.items == nil && !a.zero {
		return unknown
	}

	axes := cellAxes(path)
	if a.candidates != nil {
		return src.commonValue(axes, true)
	}

	axes = append(axes, index.Selection{
		Step:  1,
		Count: width,
	})
	return src.selectedRow(axes, len(path)).pack()
}

// Resolve one cell of a snapshot, including writes made through a slice.
func (src runtimeValue) cell(path []int) any {
	return src.selectedCell(cellAxes(path))
}

func cellAxes(path []int) []index.Selection {
	selections := make([]index.Selection, len(path))
	for i, n := range path {
		selections[i] = index.Selection{
			Start: int64(n),
			Count: 1,
		}
	}

	return selections
}

// A measured or mutable cell has a known type but no static value.
func (src runtimeValue) selectedCell(selections []index.Selection) any {
	a := src.array
	if a.items != nil && (a.candidates != nil || hasRuntimeIndex(selections)) {
		return src.commonValue(selections, false)
	}

	src.array = nil
	changed, overwritten := a.changedBits(selections)
	if overwritten {
		return src
	}

	var cell any
	if a.zero && a.items == nil && !src.typ.DynamicWidth {
		cell, _ = value.CastOperand(nil, src.typ.Kind, src.typ.Width)
	} else {
		cell = fixedCell(a.items, selections)
	}

	if cell == nil {
		return src
	}

	if len(changed) == 0 {
		return cell
	}

	src.knownValue = knowledge(cell)
	return src.withoutBits(changed)
}

// Compare writes in the backing array's coordinates. The boolean reports
// a full cell write, while bit offsets describe partial word updates.
func (a *arrayValue) changedBits(selections []index.Selection) ([]int64, bool) {
	if len(a.writes) == 0 {
		return nil, false
	}

	view := arrayRef{axes: composeAxes(a.view, a.shape, selections)}
	var changed []int64
	for _, write := range a.writes {
		if len(write.axes) != 0 && !view.intersects(arrayRef{axes: write.axes}) {
			continue
		}

		if write.bits == nil {
			return nil, true
		}

		changed = append(changed, write.bits...)
	}

	return changed, false
}

// Read each candidate with its own writes before merging values. A bit
// row is one candidate, so different set positions can still prove truth.
func (src runtimeValue) commonValue(selections []index.Selection, row bool) any {
	a := *src.array
	if c := a.candidates; c != nil {
		selections = composeAxes(c.axes, a.shape, selections)
		a.shape, a.view, a.candidates = c.shape, c.view, nil
	} else {
		selections = slices.Clone(selections)
	}

	src.array = &a
	dst := runtimeValue{
		typ: src.typ,
	}

	rowAxis := -1
	if row {
		// The remaining axis can be a column or a middle dimension.
		rowAxis = slices.IndexFunc(selections, func(s index.Selection) bool { return s.Step != 0 })
		dst = runtimeVector(selections[rowAxis].Count)
	}

	if dst.typ.DynamicWidth {
		return dst
	}

	var common commonCell
	allZero := dst.typ.Kind == "float"
	visitCandidates(a.shape, selections, func() bool {
		if row {
			return common.add(src.selectedRow(selections, rowAxis))
		}

		cell := src.selectedCell(selections)
		allZero = allZero && cell == float64(0)
		return common.add(knowledge(cell)) || allZero
	})

	if common.seen && allZero {
		return float64(0)
	}

	dst.knownValue = common.knownValue
	if v, err := dst.resolveBits(); err == nil {
		return v
	}

	return dst
}

func (src runtimeValue) selectedRow(selections []index.Selection, pos int) knownValue {
	axis := selections[pos]
	word := make(bits, axis.Count)
	for i := range word {
		selections[pos] = index.Selection{
			Start: axis.At(i),
			Count: 1,
		}

		if b, ok := src.selectedCell(selections).(value.Bit); ok {
			word[i] = knownBit(bool(b))
		}
	}

	selections[pos] = axis
	return knownValue{
		bits:    word,
		nonzero: src.array.selectedSet(selections, pos),
	}
}

func (a *arrayValue) rowSet() nonzeroSet {
	if a.nonzeroRow == nil || len(a.writes) == 0 {
		return a.nonzeroRow
	}

	return a.selectedSet([]index.Selection{{
		Step:  1,
		Count: a.shape[0],
	}}, 0)
}

// Row guarantees belong to the innermost axis. Check writes only at
// marked positions, in the coordinates of the backing array.
func (a *arrayValue) selectedSet(selections []index.Selection, pos int) nonzeroSet {
	if pos != len(a.shape)-1 {
		return nil
	}

	set := a.nonzeroRow
	if pos > 0 {
		_, set = rowCells(fixedCell(a.items, selections[:pos]))
	}

	axis := selections[pos]
	if axis.Start != 0 || axis.Step != 1 || axis.Count != a.shape[pos] {
		set = set.slice(axis)
	}

	if set == nil || len(a.writes) == 0 {
		return set
	}

	defer func() { selections[pos] = axis }()
	return set.remap(func(i int) int {
		selections[pos] = index.Selection{
			Start: axis.At(i),
			Count: 1,
		}

		if changed, overwritten := a.changedBits(selections); overwritten || len(changed) != 0 {
			return -1
		}

		return i
	})
}

func (set nonzeroSet) slice(axis index.Selection) nonzeroSet {
	return set.selectPositions(axis.Count, func(i int) int {
		return int(axis.At(i))
	})
}

// Visit the Cartesian product in place and stop when nothing is known.
func visitCandidates(shape []int, axes []index.Selection, visit func() bool) bool {
	for i, axis := range axes {
		if axis.Count != index.Unknown {
			continue
		}

		options := axis.Candidates(shape[i])
		for n := range options.Count {
			axes[i] = index.Selection{Start: options.At(n), Count: 1}
			if !visitCandidates(shape[i+1:], axes[i+1:], visit) {
				axes[i] = axis
				return false
			}
		}

		axes[i] = axis
		return true
	}

	return visit()
}

type commonCell struct {
	knownValue
	seen bool
}

func (c *commonCell) add(k knownValue) bool {
	if !c.seen {
		c.seen = true
		c.bits = slices.Clone(k.bits)
		c.nonzero = slices.Clone(k.positions())
	} else {
		if c.nonzero != nil {
			c.nonzero = c.nonzero.merge(k.positions())
		}

		c.bits.intersect(k.bits)
	}

	return c.nonzero != nil || slices.Contains(c.bits, zeroBit) || c.bits.nonzero()
}

// Resolve each axis once. Ranges preserve their axis, scalar indices remove it.
func (r *resolver) arraySelections(shape []int, exprs []ir.Expr) ([]index.Selection, []int, error) {
	if len(exprs) > len(shape) {
		return nil, nil, fmt.Errorf("too many array indices: got=%d, rank=%d", len(exprs), len(shape))
	}

	var remaining []int
	var selections []index.Selection
	for i, expr := range exprs {
		sel, err := index.Select(expr, shape[i], r.indexInteger)
		if err != nil {
			return nil, nil, err
		}

		selections = append(selections, sel)
		if sel.Step != 0 {
			remaining = append(remaining, sel.Count)
		}
	}

	return selections, append(remaining, shape[len(exprs):]...), nil
}

func (r *resolver) indexArray(src runtimeValue, exprs []ir.Expr, ref *arrayRef) (any, error) {
	a := src.array
	selections, shape, err := r.arraySelections(a.shape, exprs)
	if err != nil {
		return nil, err
	}

	ref.selectAxes(a.shape, selections)
	if ref.base != nil && ref.base.projection != nil {
		// A projected row is rebuilt from its register on every load.
		src = ref.base.load().(runtimeValue)
		a = src.array
		selections = ref.axes
	}

	if len(shape) == 0 {
		return src.selectedCell(selections), nil
	}

	out := &arrayValue{
		shape:       shape,
		zero:        a.zero,
		view:        composeAxes(a.view, a.shape, selections),
		arrayWrites: a.arrayWrites,
	}

	// A runtime scalar removes an axis but leaves several possible rows.
	// Keep the original items until a cell is read or the view is copied.
	if a.items != nil && !slices.Contains(shape, index.Unknown) {
		if a.candidates != nil || hasRuntimeIndex(selections) {
			out.items = a.items
			c := arrayCandidates{
				shape: a.shape,
				view:  a.view,
			}

			if a.candidates != nil {
				c = *a.candidates
			}

			c.axes = composeAxes(c.axes, a.shape, selections)
			out.candidates = &c
		} else {
			items := bitRowItems(a.items, a.nonzeroRow)
			out.items, out.nonzeroRow = rowCells(selectArray(items, selections))
		}
	}

	src.array = out
	return src, nil
}

func hasRuntimeIndex(selections []index.Selection) bool {
	return slices.ContainsFunc(selections, func(s index.Selection) bool { return s.Count == index.Unknown })
}

func composeAxes(axes []index.Selection, shape []int, selections []index.Selection) []index.Selection {
	ref := arrayRef{axes: slices.Clone(axes)}
	ref.selectAxes(shape, selections)
	return ref.axes
}

// A fixed path selects one leaf. Keep the outer slice unboxed during
// candidate scans instead of allocating an interface for each read.
func fixedCell(items []any, selections []index.Selection) any {
	var cell any
	for _, axis := range selections {
		if items == nil {
			return nil
		}

		cell = items[axis.Start]
		items, _ = rowCells(cell)
	}

	return cell
}

func selectArray(v any, selections []index.Selection) any {
	if len(selections) == 0 {
		return v
	}

	items, nonzero := rowCells(v)
	sel := selections[0]
	if items == nil {
		return nil
	}

	if sel.Step == 0 {
		return selectArray(items[sel.Start], selections[1:])
	}

	result := make([]any, sel.Count)
	for i := range result {
		index := sel.At(i)
		result[i] = selectArray(items[index], selections[1:])
	}

	return bitRowItems(result, nonzero.slice(sel))
}
