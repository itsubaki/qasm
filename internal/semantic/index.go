package semantic

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Apply brackets from the base outwards. Ranges preserve axes, but each
// axis can be selected only once per bracket.
func (e checker) indexedType(expr *ir.IndexExpr) (inferredType, error) {
	var chain []*ir.IndexExpr
	for {
		chain = append(chain, expr)
		parent, ok := expr.Value.(*ir.IndexExpr)
		if !ok {
			break
		}

		expr = parent
	}

	typ, err := e.expressionType(expr.Value)
	if err != nil {
		return inferredType{}, err
	}

	for _, sub := range slices.Backward(chain) {
		if typ.Kind == "array" {
			if typ.element == nil || typ.rank == value.Unsized {
				return inferredType{}, nil
			}

			typ, err = e.selectArray(typ, sub.Indices)
			if err != nil {
				return inferredType{}, err
			}

			if typ.rank == 0 {
				typ = e.declared(*typ.element)
			}

			continue
		}

		typ, err = e.selectBits(typ, sub)
		if err != nil {
			return inferredType{}, err
		}
	}

	return typ, nil
}

func (e checker) selectArray(t inferredType, indices []ir.Expr) (inferredType, error) {
	if len(indices) > t.rank {
		return inferredType{}, fmt.Errorf("too many array indices: got=%d, rank=%d", len(indices), t.rank)
	}

	var shape []int
	for axis, idx := range indices {
		selection, err := index.Select(idx, t.extent(axis), e.indexInteger)
		if err != nil {
			return inferredType{}, err
		}

		if selection.Step == 0 {
			t.rank--
		} else {
			shape = append(shape, selection.Count)
		}
	}

	if len(t.shape) > len(indices) {
		shape = append(shape, t.shape[len(indices):]...)
	}

	t.shape = shape
	return t, nil
}

// Only a set can repeat a position. Check the final selection, since a
// later slice may discard one of the repeated positions.
func (e checker) checkWriteTarget(op *ir.Assignment) error {
	var chain []*ir.IndexExpr
	for sub, ok := op.Target.(*ir.IndexExpr); ok; sub, ok = sub.Value.(*ir.IndexExpr) {
		chain = append(chain, sub)
	}

	var view wireView
	for _, sub := range slices.Backward(chain) {
		if len(sub.Indices) != 1 {
			continue
		}

		if view == nil {
			if _, ok := sub.Indices[0].(*ir.SetExpr); !ok {
				continue
			}

			t, err := e.expressionType(sub.Value)
			if err != nil {
				return err
			}

			view = registerView(exprtext.Text(sub.Value), t.Width)
		}

		selected, err := e.selectView(view, sub.Indices[0])
		if err != nil {
			return err
		}

		view = selected.capture(exprtext.Text(sub.Value), sub)
	}

	if _, measuring := op.Value.(*ir.MeasureExpr); measuring {
		return view.unique("measurement target")
	}

	return view.unique("assignment target")
}

// Bounds depending on runtime values remain unknown. A known invalid
// subscript is an error, not a dynamic extent.
func (e checker) indexInteger(x ir.Expr) (int64, bool, error) {
	if !e.constantExpr(x) || e.needsShape(x) {
		return 0, false, e.checkInteger(x, "expected an integer")
	}

	v, err := e.Eval(x)
	if err != nil {
		return 0, false, err
	}

	n, err := value.Integer(v)
	return n, true, err
}

func (e checker) registerIndex(x ir.Expr, width int) error {
	n, known, err := e.indexInteger(x)
	if err != nil || !known || width == value.Unsized {
		return err
	}

	_, err = index.Register(n, width)
	return err
}

func (e checker) selectionWidth(expr ir.Expr, width int) (int, error) {
	switch x := expr.(type) {
	case *ir.SetExpr:
		for _, item := range x.Values {
			if err := e.registerIndex(item, width); err != nil {
				return 0, err
			}
		}

		return len(x.Values), nil
	case *ir.RangeExpr:
		bounds, err := index.ResolveRange(x, width, e.indexInteger)
		if err != nil {
			return 0, err
		}

		return bounds.RegisterSelection().Count, nil
	}

	return 1, e.registerIndex(expr, width)
}

func scalarBit() value.Type {
	return value.Type{
		Kind:  "bit",
		Width: value.Unsized,
	}
}

func vector(kind string, width int) value.Type {
	return value.Type{
		Kind:         kind,
		Width:        width,
		DynamicWidth: width == value.Unsized,
	}
}

func (e checker) selectBits(t inferredType, sub *ir.IndexExpr) (inferredType, error) {
	if t.ScalarBit() {
		return inferredType{}, fmt.Errorf("cannot index scalar bit")
	}

	if len(sub.Indices) != 1 {
		return inferredType{}, fmt.Errorf("expected one register index, got %d", len(sub.Indices))
	}

	t.wordBit = false
	var word bool
	switch t.Kind {
	case "qubit":
		if t.Width == value.Unsized && !t.DynamicWidth {
			return inferredType{}, fmt.Errorf("cannot index scalar qubit")
		}
	case "float", "bool", "complex", "duration", "stretch":
		return inferredType{}, fmt.Errorf("cannot index %s", exprtext.Text(sub.Value))
	case "int", "uint", "angle":
		if t.Width == value.Unsized && !t.DynamicWidth {
			return inferredType{}, fmt.Errorf("cannot index %s", exprtext.Text(sub.Value))
		}

		// A word selection creates a temporary register for further
		// brackets, even when the first index selects a single bit.
		word = true
		t = computed(vector("bit", t.Width))
	}

	idx := sub.Indices[0]
	width, err := e.selectionWidth(idx, t.Width)
	if err != nil {
		return inferredType{}, err
	}

	if width == 0 {
		return inferredType{}, fmt.Errorf("cannot index register with an empty index set")
	}

	switch idx.(type) {
	case *ir.RangeExpr, *ir.SetExpr:
		if t.BitVector() || t.Kind == "qubit" {
			t.Type = vector(t.Kind, width)
		}
	default:
		switch {
		case t.Kind == "qubit":
			t.Type = value.Type{
				Kind:  "qubit",
				Width: value.Unsized,
			}
		case word:
			t.wordBit = true
			t.Type = vector("bit", 1)
		default:
			t.Type = scalarBit()
		}
	}

	return t, nil
}
