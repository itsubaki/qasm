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

	rank, known := e.arrayRank(typ.array)
	if !known {
		return inferredType{}, nil
	}

	for _, sub := range slices.Backward(chain) {
		if typ.Kind == "array" {
			if typ.array == nil || typ.array.Element == nil {
				return inferredType{}, nil
			}

			rank, err = remainingRank(rank, sub.Indices)
			if err != nil {
				return inferredType{}, err
			}

			if rank == 0 {
				typ = declared(*typ.array.Element)
			}

			continue
		}

		typ, err = typ.selectBits(sub)
		if err != nil {
			return inferredType{}, err
		}
	}

	// Only selections on stored registers carry a register width out
	// of the chain. Temporary views retain bit semantics for operators.
	if typ.temporary {
		typ.Type = scalarBit()
	}

	return typ, nil
}

func (e checker) arrayRank(t *ir.Type) (int, bool) {
	if t == nil {
		return 0, true
	}

	if t.Rank == nil {
		return len(t.Dimensions), true
	}

	if !e.constantExpr(t.Rank) {
		return 0, false
	}

	n, err := e.size(t.Rank)
	return n, err == nil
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

func (t inferredType) selectBits(sub *ir.IndexExpr) (inferredType, error) {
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

		// The first selection on a word creates a temporary register even
		// for one bit. Subsequent selections follow bit register rules.
		return computed(value.Type{
			Kind:         "bit",
			Width:        value.Unsized,
			DynamicWidth: true,
		}), nil
	}

	switch sub.Indices[0].(type) {
	case *ir.RangeExpr, *ir.SetExpr:
		return t, nil
	default:
		t.Type = scalarBit()
		return t, nil
	}
}
