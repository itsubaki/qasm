package semantic

import (
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/exprtext"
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

			typ.rank, err = remainingRank(typ.rank, sub.Indices)
			if err != nil {
				return inferredType{}, err
			}

			if typ.rank == 0 {
				typ = e.declared(*typ.element)
			}

			continue
		}

		typ, err = typ.selectBits(sub, i > 0)
		if err != nil {
			return inferredType{}, err
		}
	}

	return typ, nil
}

func remainingRank(rank int, indices []ir.Expr) (int, error) {
	if len(indices) > rank {
		return 0, fmt.Errorf("too many array indices: got=%d, rank=%d", len(indices), rank)
	}

	for _, idx := range indices {
		switch idx.(type) {
		case *ir.SetExpr:
			return 0, fmt.Errorf("arrays do not support set indexing")
		case *ir.RangeExpr:
			continue
		default:
			rank--
		}
	}

	return rank, nil
}

func scalarBit() value.Type {
	return value.Type{
		Kind:  "bit",
		Width: value.Unsized,
	}
}

func bitVector() value.Type {
	return value.Type{
		Kind:         "bit",
		Width:        value.Unsized,
		DynamicWidth: true,
	}
}

func (t inferredType) selectBits(sub *ir.IndexExpr, hasNext bool) (inferredType, error) {
	if t.ScalarBit() {
		return inferredType{}, fmt.Errorf("cannot index scalar bit")
	}

	if len(sub.Indices) != 1 {
		return inferredType{}, fmt.Errorf("expected one register index, got %d", len(sub.Indices))
	}

	switch t.Kind {
	case "float", "bool", "complex", "duration", "stretch":
		return inferredType{}, fmt.Errorf("cannot index %s", exprtext.Text(sub.Value))
	case "int", "uint", "angle":
		if t.Width == value.Unsized && !t.DynamicWidth {
			return inferredType{}, fmt.Errorf("cannot index %s", exprtext.Text(sub.Value))
		}

		// A word selection creates a temporary register for further
		// brackets, even when the first index selects a single bit.
		t = computed(bitVector())
		if hasNext {
			return t, nil
		}
	}

	switch sub.Indices[0].(type) {
	case *ir.RangeExpr, *ir.SetExpr:
		if t.BitVector() {
			t.Type = bitVector()
		}
	default:
		t.Type = scalarBit()
	}

	return t, nil
}
