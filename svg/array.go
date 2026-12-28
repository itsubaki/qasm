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
	shape  []int
	clbits []ir.Clbit
	items  []any
	zero   bool        // Default-initialized arrays need no per-element storage.
	origin *arrayValue // Slices share the original mutable argument.
}

func (v runtimeValue) isBitArray() bool {
	return v.array != nil && len(v.array.shape) == 1 &&
		v.kind == "bit" && v.width == value.Unsized && !v.dynamicWidth
}

// A register can supply a one-dimensional array of scalar bits.
func arrayOperand(v any) any {
	var a arrayValue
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
			a.items[i] = bit
		}
	default:
		return v
	}

	a.origin = &a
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
	typ := op.Type
	element, err := r.scalarType(*typ.Element)
	if err != nil {
		return runtimeValue{}, err
	}

	a := &arrayValue{}
	a.origin = a
	for _, dim := range typ.Dimensions {
		size, err := r.arraySize(dim)
		if err != nil {
			return runtimeValue{}, err
		}

		a.shape = append(a.shape, size)
	}

	if op.Value == nil {
		a.zero = !op.Input
	} else {
		v, err := r.eval(op.Value)
		if err != nil {
			return runtimeValue{}, err
		}

		if element.kind == "bit" && typ.Element.Size == nil && len(a.shape) == 1 {
			v = arrayOperand(v)
		}

		if src, ok := v.(runtimeValue); ok && src.array != nil {
			a.zero = src.array.zero
		}

		a.items, err = element.arrayItems(a.shape, v)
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

// Convert each leaf using the declared element type. Check every row, not
// just the first, and copy values when initializing from another array.
func (element runtimeValue) arrayItems(shape []int, v any) ([]any, error) {
	items, ok := v.([]any)
	if src, typed := v.(runtimeValue); typed && src.array != nil {
		if !element.matchesElement(src) {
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
			out[i], err = element.arrayItems(shape[1:], item)
		} else {
			_, nested := item.([]any)
			if nested {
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
func (r *resolver) indexArray(src runtimeValue, exprs []ir.Expr) (any, error) {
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

	shape = append(shape, a.shape[len(exprs):]...)

	var selected any
	if !slices.ContainsFunc(selections, func(s arraySelection) bool { return s.count < 0 }) {
		selected = selectArray(a.items, selections)
	}

	if len(shape) == 0 {
		if selected != nil {
			return selected, nil
		}

		src.array = nil
		if a.zero && !src.dynamicWidth {
			return value.CastOperand(nil, src.kind, src.width)
		}

		return src, nil
	}

	items, _ := selected.([]any)
	src.array = &arrayValue{
		shape:  shape,
		items:  items,
		origin: a.origin,
		zero:   a.zero,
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
