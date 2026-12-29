package svg

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

// Keep the shape separate from the contents so bounds can still be
// checked when an initializer or a mutable argument depends on execution.
type arrayValue struct {
	shape []int
	items []any
	zero  bool // Default-initialized arrays need no per-element storage.

	// Keep selections in the original axes, even across chained slices.
	view []arraySelection
	*arrayWrites
}

// Slices share writes with their source until an expression copies the value.
type arrayWrites struct {
	writes [][]arraySelection
}

func (v runtimeValue) isBitArray() bool {
	return v.array != nil && len(v.array.shape) == 1 &&
		v.kind == "bit" && v.width == value.Unsized && !v.dynamicWidth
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
	case []bool:
		a.shape = []int{len(src)}

		a.items = make([]any, len(src))
		for i, bit := range src {
			a.items[i] = value.Bit(bit)
		}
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

	shape := src.array.shape
	if typ.Rank != nil {
		rank, err := r.arraySize(typ.Rank)
		if err != nil {
			return err
		}

		if rank != value.Unsized && rank != len(shape) {
			return fmt.Errorf("array rank mismatch: got=%d, want=%d", len(shape), rank)
		}
	} else {
		if len(typ.Dimensions) != len(shape) {
			return fmt.Errorf("array rank mismatch: got=%d, want=%d", len(shape), len(typ.Dimensions))
		}

		for i, dim := range typ.Dimensions {
			size, err := r.arraySize(dim)
			if err != nil {
				return err
			}

			if size >= 0 && shape[i] >= 0 && size != shape[i] {
				return fmt.Errorf("array dimension mismatch at axis %d: got=%d, want=%d", i, shape[i], size)
			}
		}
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
	// A cast evaluates its operand before the dimensions of the new array.
	var v any
	var err error
	var ref arrayRef
	if explicit {
		if index, ok := expr.(*ir.IndexExpr); ok {
			v, _, err = r.evalIndex(index, &ref)
		} else {
			v, err = r.eval(expr)
		}
		if err != nil {
			return runtimeValue{}, err
		}
	}
	element, err := r.scalarType(*typ.Element)
	if err != nil {
		return runtimeValue{}, err
	}

	a := &arrayValue{arrayWrites: &arrayWrites{}}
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

	if n < 0 || n > math.MaxInt {
		return 0, fmt.Errorf("invalid size %d", n)
	}

	return int(n), nil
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
	unknown := runtimeValue{kind: "bit", width: width, dynamicWidth: width == value.Unsized}
	if width == value.Unsized || a.items == nil && !a.zero {
		return unknown
	}
	bits := make([]bool, width)
	for i := range bits {
		bit, ok := src.cell(append(path, i)).(value.Bit)
		if !ok {
			return unknown
		}
		bits[i] = bool(bit)
	}
	return bits
}

// Resolve one cell of a snapshot, including writes made through a slice.
func (src runtimeValue) cell(path []int) any {
	selections := make([]arraySelection, len(path))
	for i, n := range path {
		selections[i] = arraySelection{start: int64(n), count: 1}
	}
	return src.selectedCell(selections)
}

// A measured or mutable cell has a known type but no static value.
func (src runtimeValue) selectedCell(selections []arraySelection) any {
	a := src.array
	src.array = nil
	if len(a.writes) > 0 {
		view := arrayRef{axes: slices.Clone(a.view)}
		view.selectAxes(a.shape, selections)
		for _, write := range a.writes {
			if len(write) == 0 || view.intersects(arrayRef{axes: write}) {
				return src
			}
		}
	}
	if a.zero && a.items == nil && !src.dynamicWidth {
		if zero, err := value.CastOperand(nil, src.kind, src.width); err == nil {
			return zero
		}
	}
	if !slices.ContainsFunc(selections, func(s arraySelection) bool { return s.count < 0 }) {
		if selected := selectArray(a.items, selections); selected != nil {
			return selected
		}
	}
	return src
}

// One innermost axis of scalar bits is equivalent to a bit register.
func (src runtimeValue) reshapeBits(element runtimeValue, rank int) runtimeValue {
	a := src.array
	out := &arrayValue{arrayWrites: &arrayWrites{}}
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
			bits, known := src.cell(next).([]bool)
			row := make([]any, src.width)
			for j := range row {
				if known {
					row[j] = value.Bit(bits[j])
				} else {
					row[j] = runtimeValue{kind: "bit", width: value.Unsized}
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
		// Resolve dimensions before embedding a row in new coordinates.
		if nested && (src.array.zero || len(src.array.writes) > 0) && !slices.Contains(shape, value.Unsized) {
			row := *src.array
			row.shape = shape
			src.array = &row
			items = src.snapshotItems(nil, len(shape))
		}
		if items == nil {
			// Even without stored items, each nonempty leaf must be convertible.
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

	// Every row must agree on the length inferred from the first row.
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

// A zero step selects a single element. An unknown count means the
// selection depends on a runtime value.
type arraySelection struct {
	start, step int64
	count       int
}

// Resolve each axis once. Ranges preserve their axis, scalar indices remove it.
func (r *resolver) indexArray(src runtimeValue, exprs []ir.Expr, ref *arrayRef) (any, error) {
	a := src.array
	if len(exprs) > len(a.shape) {
		return nil, fmt.Errorf("too many array indices: got=%d, rank=%d", len(exprs), len(a.shape))
	}

	var shape []int
	var selections []arraySelection
	for i, expr := range exprs {
		sel, err := r.arraySelection(expr, a.shape[i])
		if err != nil {
			return nil, err
		}

		selections = append(selections, sel)
		if sel.step != 0 {
			shape = append(shape, sel.count)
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
	if !slices.ContainsFunc(selections, func(s arraySelection) bool { return s.count < 0 }) {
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

func selectArray(v any, selections []arraySelection) any {
	if len(selections) == 0 {
		return v
	}

	items, _ := v.([]any)
	sel := selections[0]
	if items == nil {
		return nil
	}

	if sel.step == 0 {
		return selectArray(items[sel.start], selections[1:])
	}

	result := make([]any, sel.count)
	for i := range result {
		index := sel.start + int64(i)*sel.step
		result[i] = selectArray(items[index], selections[1:])
	}

	return result
}

func (r *resolver) arraySelection(expr ir.Expr, size int) (arraySelection, error) {
	switch expr := expr.(type) {
	case *ir.SetExpr:
		return arraySelection{}, fmt.Errorf("arrays do not support set indexing")
	case *ir.RangeExpr:
		return r.indexRange(expr, size)
	}

	n, known, err := r.indexInteger(expr)
	if err != nil {
		return arraySelection{}, err
	}

	if size == 0 {
		return arraySelection{}, fmt.Errorf("array index out of range for size 0")
	}

	if !known || size < 0 {
		return arraySelection{count: value.Unsized}, nil
	}

	if n < 0 {
		n += int64(size)
	}

	if n < 0 || n >= int64(size) {
		return arraySelection{}, fmt.Errorf("array index %d out of range for size %d", n, size)
	}

	return arraySelection{
		start: n,
		count: 1,
	}, nil
}

// Array and register ranges use inclusive bounds and count negative
// endpoints from the end. Keep the range compact until values are needed.
func (r *resolver) indexRange(expr *ir.RangeExpr, size int) (arraySelection, error) {
	start, step, stop := int64(0), int64(1), int64(size-1)
	bounds := []*int64{&start, &step, &stop}
	known := size >= 0
	for i, bound := range []ir.Expr{expr.Start, expr.Step, expr.Stop} {
		if bound == nil {
			continue
		}

		n, static, err := r.indexInteger(bound)
		if err != nil {
			return arraySelection{}, err
		}

		if !static {
			known = false
			continue
		}

		if i != 1 && size >= 0 {
			if n < 0 {
				n += int64(size)
			}

			if n < 0 || n >= int64(size) {
				return arraySelection{}, fmt.Errorf("range endpoint %d out of range for size %d", n, size)
			}
		}

		*bounds[i] = n
	}

	if step == 0 {
		return arraySelection{}, fmt.Errorf("range step must not be zero")
	}

	if !known {
		return arraySelection{
			step:  1,
			count: value.Unsized,
		}, nil
	}

	if step < 0 {
		if expr.Start == nil {
			start = int64(size - 1)
		}

		if expr.Stop == nil {
			stop = 0
		}
	}

	sel := arraySelection{start: start, step: step}
	if step > 0 && start <= stop || step < 0 && start >= stop {
		sel.count = int((stop-start)/step) + 1
	}

	return sel, nil
}

// Track the original cells of a mutable argument while evaluating its
// indices once. A nil axis or bit selection denotes the entire variable.
type arrayRef struct {
	base   *variable
	axes   []arraySelection
	bits   []int64
	source runtimeValue
}

// A bit register selected from an array is represented by a slice of bools.
// Check its source again after later arguments or cast dimensions have run,
// without re-evaluating any subscript expressions.
func (ref arrayRef) read(v any) any {
	bits, ok := v.([]bool)
	if !ok {
		return v
	}
	if ref.source.array != nil {
		if _, known := ref.source.selectedCell(ref.axes).([]bool); !known {
			return runtimeValue{kind: "bit", width: len(bits)}
		}
	} else if ref.base != nil {
		if src, ok := ref.base.value.(runtimeValue); ok && src.isBitVector() {
			return runtimeValue{kind: "bit", width: len(bits)}
		}
	}
	return v
}

func (r *resolver) arrayArgument(expr ir.Expr, readonly bool) (any, arrayRef, error) {
	var ref arrayRef
	root := expr
	for {
		index, ok := root.(*ir.IndexExpr)
		if !ok {
			break
		}
		root = index.Value
	}
	switch root := root.(type) {
	case *ir.CastExpr:
		if root.Type.Kind != "array" {
			return nil, ref, fmt.Errorf("requires an array reference")
		}
		// A cast owns fresh storage, but its subscripts still select references.
		ref.base = &variable{}
	case *ir.Identifier:
		ref.base, _ = r.values[root.Name].(*variable)
		if !readonly && (ref.base == nil || ref.base.readOnly) {
			return nil, ref, fmt.Errorf("cannot pass a readonly array to a mutable parameter")
		}
	default:
		return nil, ref, fmt.Errorf("requires an array reference")
	}
	if index, ok := expr.(*ir.IndexExpr); ok {
		v, word, err := r.evalIndex(index, &ref)
		if err == nil && word {
			return nil, ref, fmt.Errorf("word slices are not array references")
		}
		return v, ref, err
	}
	v, err := r.eval(expr)
	return v, ref, err
}

// Discard only cells that may have changed. Tracking ranges keeps a large
// default-initialized array sparse and preserves known values outside a slice.
func (a *arrayValue) invalidate(axes []arraySelection) {
	if len(axes) == 0 && a.view == nil {
		a.items = nil
		a.zero = false
		// Existing slices still hold their original items.
		a.writes = [][]arraySelection{nil}
		return
	}
	if a.view != nil {
		view := arrayRef{axes: slices.Clone(a.view)}
		view.selectAxes(a.shape, axes)
		axes = view.axes
	}
	a.writes = append(a.writes, axes)
}

// Scalar subscripts fix an axis. Later subscripts operate on the remaining axes.
func (ref *arrayRef) selectAxes(shape []int, selections []arraySelection) {
	if ref.axes == nil {
		for _, n := range shape {
			ref.axes = append(ref.axes, arraySelection{count: n, step: 1})
		}
	}
	i := 0
	for j, axis := range ref.axes {
		if i == len(selections) {
			break
		}
		if axis.step == 0 {
			continue
		}
		sel := selections[i]
		i++
		sel.start = axis.start + axis.step*sel.start
		sel.step *= axis.step
		if axis.count < 0 {
			sel.count = value.Unsized
		}
		ref.axes[j] = sel
	}
}

func (ref arrayRef) empty() bool {
	return slices.ContainsFunc(ref.axes, func(axis arraySelection) bool { return axis.count == 0 })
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
		if !axis.intersects(other.axes[i]) {
			return false
		}
	}
	return true
}

// An unknown bound cannot prove that two mutable references are disjoint.
func (a arraySelection) intersects(b arraySelection) bool {
	if a.count < 0 || b.count < 0 {
		return true
	}
	if a.count > b.count {
		a, b = b, a
	}
	for i := range a.count {
		d := a.start + int64(i)*a.step - b.start
		if d == 0 || b.step != 0 && d%b.step == 0 && d/b.step >= 0 && d/b.step < int64(b.count) {
			return true
		}
	}
	return false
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
	if _, ok := r.registers[id.Name]; ok {
		return r.operand(target)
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
	offset := 0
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
		var selections []arraySelection
		axis := 0
		for _, index := range indices {
			sel, err := r.arraySelection(index, shape[axis])
			if err != nil {
				return register{}, err
			}
			if sel.count < 1 {
				return register{}, fmt.Errorf("measurement requires static nonempty indices")
			}
			selections = append(selections, sel)
			offset += int(sel.start) * strides[axis]
			if sel.step == 0 {
				shape = slices.Delete(shape, axis, axis+1)
				strides = slices.Delete(strides, axis, axis+1)
				continue
			}
			shape[axis] = sel.count
			strides[axis] *= int(sel.step)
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
	// Array indices have selected an element. Its own bit width still applies.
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
		// The first word index yields a one-bit vector for further indexing.
		offsets, multiple = next, array || (word && i == 0 && len(chain) > 1)
	}
	if src.array != nil {
		src.array.invalidate(ref.axes)
	} else {
		v.value = src
	}
	if v.wires == nil {
		v.wires = make(map[int]ir.Clbit)
		// A one-dimensional bit array has the same wire order as bit[n].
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
	r.clbits = append(r.clbits, ir.Wire{Name: name, Index: &index})
	return wire
}
