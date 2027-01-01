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

	for i, sub := range slices.Backward(chain) {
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

		typ, err = e.selectBits(typ, sub, i > 0)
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
		switch idx.(type) {
		case *ir.SetExpr:
			return inferredType{}, fmt.Errorf("arrays do not support set indexing")
		case *ir.RangeExpr:
			shape = append(shape, e.selectionWidth(idx, t.extent(axis)))
		default:
			t.rank--
		}
	}

	if len(t.shape) > len(indices) {
		shape = append(shape, t.shape[len(indices):]...)
	}

	t.shape = shape
	return t, nil
}

// Use the same inclusive range arithmetic as execution. Leave bounds
// diagnostics to evaluation when a range is invalid or not yet known.
func (e checker) selectionWidth(expr ir.Expr, width int) int {
	switch x := expr.(type) {
	case *ir.SetExpr:
		return len(x.Values)
	case *ir.RangeExpr:
		span, err := index.Range(x, width, func(bound ir.Expr) (int64, bool, error) {
			if !e.constantExpr(bound) || e.needsShape(bound) {
				return 0, false, nil
			}

			v, err := e.Eval(bound)
			if err != nil {
				return 0, false, err
			}

			n, err := value.Integer(v)
			return n, true, err
		})
		if err == nil {
			return span.Count
		}
	}

	return value.Unsized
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

func (e checker) selectBits(t inferredType, sub *ir.IndexExpr, hasNext bool) (inferredType, error) {
	if t.ScalarBit() {
		return inferredType{}, fmt.Errorf("cannot index scalar bit")
	}

	if len(sub.Indices) != 1 {
		return inferredType{}, fmt.Errorf("expected one register index, got %d", len(sub.Indices))
	}

	var word bool
	switch t.Kind {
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
	switch idx.(type) {
	case *ir.RangeExpr, *ir.SetExpr:
		if t.BitVector() || t.Kind == "qubit" {
			width := e.selectionWidth(idx, t.Width)
			if width == 0 {
				return inferredType{}, fmt.Errorf("cannot index register with an empty index set")
			}

			t.Type = vector(t.Kind, width)
		}
	default:
		switch {
		case t.Kind == "qubit":
			t.Type = value.Type{
				Kind:  "qubit",
				Width: value.Unsized,
			}
		case hasNext && word:
			t.Type = vector("bit", 1)
		default:
			t.Type = scalarBit()
		}
	}

	return t, nil
}
