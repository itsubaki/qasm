package svg

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Keep the shape separate from the contents so bounds can still be
// checked when an initializer or a mutable argument depends on execution.
type arrayValue struct {
	shape []int
	items []any
	zero  bool
	view  []index.Selection
	*arrayWrites
}

// Slices share writes with their source until an expression copies the value.
type arrayWrites struct {
	writes []arrayWrite
}

type arrayWrite struct {
	axes []index.Selection
	bits []int64 // nil denotes all bits of each selected element.
}

func (v runtimeValue) isBitArray() bool {
	return v.array != nil && len(v.array.shape) == 1 &&
		v.kind == "bit" && v.width == value.Unsized && !v.dynamicWidth
}

// Preserve known bits across partial writes, whether the storage is a
// register, a sized number or an array cell. A nil slice means all unknown.
func knownBits(v any) []any {
	switch src := v.(type) {
	case runtimeValue:
		return src.bits
	case value.Bit:
		return []any{src}
	case []bool:
		return bitItems(src)
	}

	src := runtimeOperand(v)
	if !src.isWord() {
		return nil
	}

	encoded, err := value.Cast(v, "bit", src.width)
	if err != nil {
		return nil
	}

	return bitItems(encoded.([]bool))
}

// Stored bit slices are immutable snapshots. Invalidation copies them so
// changing a register never changes a previously copied word.
func bitItems(bits []bool) []any {
	items := make([]any, len(bits))
	for i, bit := range bits {
		items[i] = value.Bit(bit)
	}

	return items
}

func (v runtimeValue) withoutBits(indices []int64) runtimeValue {
	if indices == nil || v.bits == nil {
		v.bits = nil
		return v
	}

	v.bits = slices.Clone(v.bits)
	for _, i := range indices {
		v.bits[i] = runtimeValue{
			kind:  "bit",
			width: value.Unsized,
		}
	}

	return v
}

// A register can supply a one-dimensional array of scalar bits.
func arrayOperand(v any) any {
	a := arrayValue{arrayWrites: &arrayWrites{}}
	switch src := v.(type) {
	case runtimeValue:
		if !src.isBitVector() {
			return v
		}

		a.shape = []int{src.width}
		a.items = src.bits
	case []bool:
		a.shape = []int{len(src)}

		a.items = bitItems(src)
	default:
		return v
	}

	return runtimeValue{
		kind:  "bit",
		width: value.Unsized,
		array: &a,
	}
}

// Evaluate widths even when the result depends on a quantum call.
func (r *resolver) scalarType(typ ir.Type) (runtimeValue, error) {
	dst := runtimeValue{
		kind:  typ.Kind,
		width: value.Unsized,
	}

	if typ.Size == nil {
		return dst, nil
	}

	width, err := r.arraySize(typ.Size)
	if err != nil {
		return runtimeValue{}, err
	}

	dst.width = width
	dst.dynamicWidth = width == value.Unsized
	return dst, dst.validateWidth()
}

// A reference keeps its element type and shape, including any sliced axes.
// Evaluate the declared sizes even when they depend on quantum calls.
func (r *resolver) arrayParameter(typ ir.Type, src runtimeValue) error {
	element, err := r.scalarType(*typ.Element)
	if err != nil {
		return err
	}

	if err := semantic.CheckShape(typ, src.array.shape, r.arraySize); err != nil {
		return err
	}

	if !element.matchesElement(src) {
		return fmt.Errorf("array element type mismatch")
	}

	return nil
}

func (element runtimeValue) matchesElement(src runtimeValue) bool {
	sized := src.width != value.Unsized || src.dynamicWidth
	if src.kind != element.kind || sized != (element.width != value.Unsized || element.dynamicWidth) {
		return false
	}

	return src.dynamicWidth || element.dynamicWidth || src.width == element.width
}

func (r *resolver) arrayDeclaration(op *ir.Declaration) (runtimeValue, error) {
	return r.arrayValue(op.Type, op.Value, op.Input, false)
}

func (r *resolver) arrayValue(typ ir.Type, expr ir.Expr, input, explicit bool) (runtimeValue, error) {
	if len(typ.Dimensions) == 0 {
		return runtimeValue{}, fmt.Errorf("array requires dimensions")
	}

	var v any
	var err error
	var ref arrayRef
	if explicit {
		v, _, err = r.evalReference(expr, &ref)
		if err != nil {
			return runtimeValue{}, err
		}
	}

	element, err := r.scalarType(*typ.Element)
	if err != nil {
		return runtimeValue{}, err
	}

	a := &arrayValue{
		arrayWrites: &arrayWrites{},
	}

	for _, dim := range typ.Dimensions {
		size, err := r.arraySize(dim)
		if err != nil {
			return runtimeValue{}, err
		}

		a.shape = append(a.shape, size)
	}

	if expr == nil {
		a.zero = !input
	} else {
		if !explicit {
			v, err = r.eval(expr)
			if err != nil {
				return runtimeValue{}, err
			}
		}

		if element.kind == "bit" && typ.Element.Size == nil && len(a.shape) == 1 {
			v, ref = ref.forward(v)
			v = arrayOperand(ref.read(v))
		}

		if src, ok := v.(runtimeValue); ok && src.array != nil {
			if explicit && src.kind == "bit" {
				src = src.reshapeBits(element, len(a.shape))
				v = src
			}

			a.zero = src.array.zero
			a.view = src.array.view
			a.writes = slices.Clone(src.array.writes)
			sourceElement := src
			sourceElement.array = nil
			if !element.matchesElement(src) && !sourceElement.scalar().PreservesBits(element.scalar()) {
				// A conversion can change the meaning of each bit position.
				for i := range a.writes {
					a.writes[i].bits = nil
				}
			}
		}

		a.items, err = element.arrayItems(a.shape, v, explicit, false)
		if err != nil {
			return runtimeValue{}, err
		}
	}

	element.array = a
	return element, nil
}

// An unknown integer can be used in a classical expression. A known
// non-integer type is invalid even when its value is not available.
func (r *resolver) indexInteger(expr ir.Expr) (int64, bool, error) {
	v, err := r.eval(expr)
	if err != nil {
		return 0, false, err
	}

	if src, ok := v.(runtimeValue); ok && !src.canBeInteger() {
		return 0, false, fmt.Errorf("expected an integer, got %s", src.kind)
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
	unknown := runtimeValue{
		kind:         "bit",
		width:        width,
		dynamicWidth: width == value.Unsized,
	}

	if width == value.Unsized || a.items == nil && !a.zero {
		return unknown
	}

	items := make([]any, width)
	for i := range items {
		items[i] = src.cell(append(path, i))
	}

	return packBits(items)
}

func packBits(items []any) any {
	bits := make([]bool, len(items))
	for i, item := range items {
		bit, ok := item.(value.Bit)
		if !ok {
			return runtimeValue{
				kind:  "bit",
				width: len(items),
				bits:  items,
			}
		}

		bits[i] = bool(bit)
	}

	return bits
}

func selectBits(bits []any, indices []int64, multiple bool) any {
	if !multiple {
		return bits[indices[0]]
	}

	items := make([]any, len(indices))
	for i, index := range indices {
		items[i] = bits[index]
	}

	return packBits(items)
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
	if a.zero && a.items == nil && !src.dynamicWidth {
		cell, _ = value.CastOperand(nil, src.kind, src.width)
	} else if !slices.ContainsFunc(selections, func(s index.Selection) bool { return s.Count < 0 }) {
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

// One innermost axis of scalar bits is equivalent to a bit register.
func (src runtimeValue) reshapeBits(element runtimeValue, rank int) runtimeValue {
	a := src.array
	out := &arrayValue{
		arrayWrites: &arrayWrites{},
	}

	var width int
	switch {
	case src.width == value.Unsized && len(a.shape) == rank+1:
		out.shape = a.shape[:rank]
		width = a.shape[rank]
	case src.width > 0 && len(a.shape)+1 == rank && element.kind == "bit" && element.width == value.Unsized:
		out.shape = append(slices.Clone(a.shape), src.width)
		width = value.Unsized
	default:
		return src
	}

	if a.items != nil || len(a.writes) > 0 {
		out.items = src.snapshotItems(nil, rank)
	} else {
		out.zero = a.zero
	}

	src.array = out
	src.width = width
	return src
}

// Nested rows and rank-changing casts cannot reuse the source axes.
// Read the current cells, including any values made unknown by writes.
func (src runtimeValue) snapshotItems(path []int, rank int) []any {
	shape := src.array.shape
	n := shape[len(path)]
	if n < 0 {
		return nil
	}

	items := make([]any, n)
	for i := range items {
		next := append(path, i)
		switch {
		case len(next) < rank && len(next) < len(shape):
			items[i] = src.snapshotItems(next, rank)
		case rank < len(shape):
			items[i] = src.bitRow(next)
		case rank > len(shape):
			cell := src.cell(next)
			if partial, ok := cell.(runtimeValue); ok && partial.bits != nil {
				items[i] = partial.bits
				continue
			}

			bits, known := cell.([]bool)
			row := make([]any, src.width)
			for j := range row {
				if known {
					row[j] = value.Bit(bits[j])
				} else {
					row[j] = runtimeValue{
						kind:  "bit",
						width: value.Unsized,
					}
				}
			}

			items[i] = row
		default:
			items[i] = src.cell(next)
		}
	}

	return items
}

// Convert each leaf using the declared element type. Check every row, not
// just the first, and copy values when initializing from another array.
func (element runtimeValue) arrayItems(shape []int, v any, explicit, nested bool) ([]any, error) {
	items, ok := v.([]any)
	if src, typed := v.(runtimeValue); typed && src.array != nil {
		if !explicit && !element.matchesElement(src) {
			return nil, fmt.Errorf("array element type or width mismatch")
		}

		if len(src.array.shape) != len(shape) {
			return nil, fmt.Errorf("array rank mismatch: got=%d, want=%d", len(src.array.shape), len(shape))
		}

		for i, n := range src.array.shape {
			if shape[i] == value.Unsized {
				shape[i] = n
			}

			if n >= 0 && n != shape[i] {
				return nil, fmt.Errorf("array size mismatch: got=%d, want=%d", n, shape[i])
			}
		}

		items, ok = src.array.items, true
		if nested && (src.array.zero || len(src.array.writes) > 0) && !slices.Contains(shape, value.Unsized) {
			row := *src.array
			row.shape = shape
			src.array = &row
			items = src.snapshotItems(nil, len(shape))
		}

		if items == nil {
			if !slices.Contains(shape, 0) {
				src.array = nil
				if _, err := element.convert(src); err != nil {
					return nil, err
				}
			}

			return nil, nil
		}
	}

	if !ok || len(shape) == 0 {
		return nil, fmt.Errorf("expected array initializer")
	}

	if shape[0] == value.Unsized {
		shape[0] = len(items)
	}

	if len(items) != shape[0] {
		return nil, fmt.Errorf("array size mismatch: got=%d, want=%d", len(items), shape[0])
	}

	out := make([]any, len(items))
	for i, item := range items {
		var err error
		if len(shape) > 1 {
			out[i], err = element.arrayItems(shape[1:], item, explicit, true)
		} else {
			if _, ok := item.([]any); ok {
				return nil, fmt.Errorf("expected scalar array element")
			}

			out[i], err = element.convert(item)
		}

		if err != nil {
			return nil, fmt.Errorf("array[%d]: %w", i, err)
		}
	}

	return out, nil
}

// Resolve each axis once. Ranges preserve their axis, scalar indices remove it.
func (r *resolver) indexArray(src runtimeValue, exprs []ir.Expr, ref *arrayRef) (any, error) {
	a := src.array
	if len(exprs) > len(a.shape) {
		return nil, fmt.Errorf("too many array indices: got=%d, rank=%d", len(exprs), len(a.shape))
	}

	var shape []int
	var selections []index.Selection
	for i, expr := range exprs {
		sel, err := index.Select(expr, a.shape[i], r.indexInteger)
		if err != nil {
			return nil, err
		}

		selections = append(selections, sel)
		if sel.Step != 0 {
			shape = append(shape, sel.Count)
		}
	}

	if ref != nil {
		ref.selectAxes(a.shape, selections)
	}

	shape = append(shape, a.shape[len(exprs):]...)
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
