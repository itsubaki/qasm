package svg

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

	row := make(bits, width)
	for i := range row {
		if b, ok := src.cell(append(path, i)).(value.Bit); ok {
			row[i] = knownBit(bool(b))
		}
	}

	return row.pack()
}

// Resolve one cell of a snapshot, including writes made through a slice.
func (src runtimeValue) cell(path []int) any {
	selections := make([]index.Selection, len(path))
	for i, n := range path {
		selections[i] = index.Selection{
			Start: int64(n),
			Count: 1,
		}
	}

	return src.selectedCell(selections)
}

// A measured or mutable cell has a known type but no static value.
func (src runtimeValue) selectedCell(selections []index.Selection) any {
	a := src.array
	src.array = nil
	var changed []int64
	if len(a.writes) > 0 {
		view := arrayRef{axes: slices.Clone(a.view)}
		view.selectAxes(a.shape, selections)
		for _, write := range a.writes {
			if len(write.axes) != 0 && !view.intersects(arrayRef{axes: write.axes}) {
				continue
			}

			if write.bits == nil {
				return src
			}

			changed = append(changed, write.bits...)
		}
	}

	var cell any
	if a.zero && a.items == nil && !src.typ.DynamicWidth {
		cell, _ = value.CastOperand(nil, src.typ.Kind, src.typ.Width)
	} else if slices.ContainsFunc(selections, func(s index.Selection) bool { return s.Count < 0 }) {
		if src.typ.DynamicWidth || (!src.canBeInteger() && src.typ.Kind != "bit") {
			return src
		}

		src.bits = commonBits(a.items, selections)
		if len(changed) > 0 {
			src = src.withoutBits(changed)
		}

		if v, err := src.resolveBits(); err == nil {
			return v
		}

		return src
	} else {
		cell = selectArray(a.items, selections)
	}

	if cell == nil {
		return src
	}

	if len(changed) == 0 {
		return cell
	}

	src.bits = knownBits(cell)
	return src.withoutBits(changed)
}

// Follow fixed axes and merge candidates only along runtime axes.
// Sparse arrays use their default cell and write masks in selectedCell.
func commonBits(v any, axes []index.Selection) bits {
	if len(axes) == 0 {
		return slices.Clone(knownBits(v))
	}

	items, _ := v.([]any)
	if len(items) == 0 {
		return nil
	}

	axis := axes[0]
	if axis.Count >= 0 {
		return commonBits(items[axis.Start], axes[1:])
	}

	common := commonBits(items[0], axes[1:])
	for _, item := range items[1:] {
		if !slices.Contains(common, zeroBit) && !common.nonzero() {
			return nil
		}

		common.intersect(commonBits(item, axes[1:]))
	}

	return common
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

	view := arrayRef{axes: slices.Clone(a.view)}
	view.selectAxes(a.shape, selections)
	var selected any
	if !slices.ContainsFunc(selections, func(s index.Selection) bool { return s.Count < 0 }) {
		selected = selectArray(a.items, selections)
	}

	items, _ := selected.([]any)
	src.array = &arrayValue{
		shape:       shape,
		items:       items,
		zero:        a.zero,
		view:        view.axes,
		arrayWrites: a.arrayWrites,
	}

	return src, nil
}

func selectArray(v any, selections []index.Selection) any {
	if len(selections) == 0 {
		return v
	}

	items, _ := v.([]any)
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

	return result
}
