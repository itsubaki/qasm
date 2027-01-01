package resolver

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Keep the shape separate from the contents so bounds can still be
// checked when an initializer or a mutable argument depends on execution.
type arrayValue struct {
	shape      []int
	items      []any
	zero       bool
	view       []index.Selection // Coordinates for writes shared with the original array.
	candidates *arrayCandidates
	nonzeroRow nonzeroSet // A bit vector viewed as scalar cells.
	*arrayWrites
}

// A nested row can be known to contain a one even when its position is unknown.
// Keep that fact with the cells so row selections and copies carry it along.
type nonzeroBitRow struct {
	items []any
	set   nonzeroSet
}

func bitRowItems(items []any, set nonzeroSet) any {
	if set == nil {
		return items
	}

	return nonzeroBitRow{
		items: items,
		set:   set,
	}
}

func rowCells(v any) ([]any, nonzeroSet) {
	if row, ok := v.(nonzeroBitRow); ok {
		return row.items, row.set
	}

	items, _ := v.([]any)
	return items, nil
}

// Deferred reads retain their own coordinates, separate from write aliases.
type arrayCandidates struct {
	shape []int
	view  []index.Selection
	axes  []index.Selection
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
	return v.array != nil && len(v.array.shape) == 1 && v.typ.ScalarBit()
}

// A register can supply a one-dimensional array of scalar bits.
func arrayOperand(v any) any {
	a := arrayValue{arrayWrites: &arrayWrites{}}
	switch src := v.(type) {
	case runtimeValue:
		if !src.isBitVector() {
			return v
		}

		a.shape = []int{src.typ.Width}
		a.items = src.bits.items()
		a.nonzeroRow = src.nonzero
	case []bool:
		a.shape = []int{len(src)}

		a.items = bitItems(src).items()
	default:
		return v
	}

	return runtimeValue{
		typ: value.Type{
			Kind:  "bit",
			Width: value.Unsized,
		},
		array: &a,
	}
}

// Evaluate widths even when the result depends on a quantum call.
func (r *resolver) scalarType(typ ir.Type) (runtimeValue, error) {
	dst := runtimeScalar(typ.Kind, value.Unsized)

	if typ.Size == nil {
		return dst, nil
	}

	width, err := r.arraySize(typ.Size)
	if err != nil {
		return runtimeValue{}, err
	}

	dst.typ.Width = width
	dst.typ.DynamicWidth = width == value.Unsized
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
	sized := src.typ.Width != value.Unsized || src.typ.DynamicWidth
	if src.typ.Kind != element.typ.Kind || sized != (element.typ.Width != value.Unsized || element.typ.DynamicWidth) {
		return false
	}

	return src.typ.DynamicWidth || element.typ.DynamicWidth || src.typ.Width == element.typ.Width
}

func (r *resolver) arrayDeclaration(op *ir.Declaration) (runtimeValue, error) {
	return r.arrayValue(op.Type, op.Value, op.Input, false)
}

func (r *resolver) arrayValue(typ ir.Type, expr ir.Expr, input, explicit bool) (runtimeValue, error) {
	if len(typ.Dimensions) == 0 {
		return runtimeValue{}, fmt.Errorf("array requires dimensions")
	}

	var source arraySource
	var err error
	if explicit {
		source, err = r.arrayCastSource(expr)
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
			source.value, err = r.eval(expr)
			if err != nil {
				return runtimeValue{}, err
			}
		}

		if err := a.initialize(r.limits, element, source.load(), explicit); err != nil {
			return runtimeValue{}, err
		}
	}

	element.array = a
	return element, nil
}
