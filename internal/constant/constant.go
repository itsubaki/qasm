// Package constant checks expression dependencies without evaluating them.
package constant

import (
	"fmt"
	"math"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Numbers returns a fresh set of the predefined mathematical constants.
func Numbers() map[string]float64 {
	return map[string]float64{
		"pi":    math.Pi,
		"π":     math.Pi,
		"tau":   2 * math.Pi,
		"τ":     2 * math.Pi,
		"euler": math.E,
		"ℇ":     math.E,
	}
}

// Lookup reports whether a name is a compile-time constant and whether it
// is bound. Only unbound call names can refer to mathematical builtins.
type Lookup func(name string) (constant, defined bool)

const maxRank = 7

// CheckWidth checks scalar and quantum widths, array lengths and ranks, including in signatures.
// Pass nil for size if the caller resolves the type immediately afterwards.
func (lookup Lookup) CheckWidth(t ir.Type, size func(ir.Expr) (int, error)) error {
	if len(t.Dimensions) > maxRank {
		return fmt.Errorf("array rank exceeds %d", maxRank)
	}

	if err := lookup.CheckCasts(size, t.Dimensions...); err != nil {
		return err
	}

	if err := lookup.CheckCasts(size, t.Size, t.Rank); err != nil {
		return err
	}

	if !lookup.Expr(t.Dimensions...) {
		return fmt.Errorf("array size requires a constant expression")
	}

	if size != nil {
		for _, dim := range t.Dimensions {
			if _, err := size(dim); err != nil {
				return err
			}
		}
	}

	if t.Size != nil {
		if !lookup.Expr(t.Size) {
			return fmt.Errorf("%s size requires a constant expression", t.Kind)
		}

		if size != nil {
			width, err := size(t.Size)
			if err != nil {
				return err
			}

			if width == value.Unsized {
				// A parameter's shape may only be known at the call site.
				return nil
			}

			switch t.Kind {
			case "qubit":
				if width == 0 {
					return fmt.Errorf("invalid qubit register size %d", width)
				}
			case "float", "int", "uint", "angle":
				if _, err := value.Cast(nil, t.Kind, width); err != nil {
					return err
				}
			}
		}
	}

	if t.Rank != nil {
		if !lookup.Expr(t.Rank) {
			return fmt.Errorf("array rank requires a constant expression")
		}

		if size != nil {
			rank, err := size(t.Rank)
			if err != nil {
				return err
			}

			if rank > maxRank {
				return fmt.Errorf("array rank exceeds %d", maxRank)
			}
		}
	}

	if t.Element != nil {
		return lookup.CheckWidth(*t.Element, size)
	}

	return nil
}

// CheckCasts inspects cast types without evaluating values, including short-circuited operands.
func (lookup Lookup) CheckCasts(size func(ir.Expr) (int, error), exprs ...ir.Expr) error {
	var err error
	eval.Walk(func(expr ir.Expr) bool {
		if err != nil {
			return false
		}

		if cast, ok := expr.(*ir.CastExpr); ok {
			err = lookup.CheckWidth(cast.Type, size)
		}

		return err == nil
	}, exprs...)

	return err
}

// Type reports whether all sizes, ranks and dimensions are constant.
func (lookup Lookup) Type(t ir.Type) bool {
	return lookup.Expr(t.Size, t.Rank) && lookup.Expr(t.Dimensions...) && (t.Element == nil || lookup.Type(*t.Element))
}

// Expr checks every operand, including both sides of short-circuit operators.
func (lookup Lookup) Expr(exprs ...ir.Expr) bool {
	for _, expr := range exprs {
		var ok bool
		switch x := expr.(type) {
		case nil, *ir.Literal:
			continue
		case *ir.Identifier:
			ok, _ = lookup(x.Name)
		case *ir.UnaryExpr:
			ok = lookup.Expr(x.Value)
		case *ir.BinaryExpr:
			ok = lookup.Expr(x.Left, x.Right)
		case *ir.CastExpr:
			ok = lookup.Type(x.Type) && lookup.Expr(x.Value)
		case *ir.IndexExpr:
			ok = lookup.Expr(x.Value) && lookup.Expr(x.Indices...)
		case *ir.RangeExpr:
			ok = lookup.Expr(x.Start, x.Step, x.Stop)
		case *ir.ArrayExpr:
			ok = lookup.Expr(x.Values...)
		case *ir.SetExpr:
			ok = lookup.Expr(x.Values...)
		case *ir.CallExpr:
			_, defined := lookup(x.Name)
			if !defined && x.Name == "sizeof" && len(x.Args) > 0 {
				ok = lookup.fixedShape(x.Args[0]) && lookup.Expr(x.Args[1:]...)
			} else {
				ok = !defined && lookup.Expr(x.Args...)
			}
		}

		if !ok {
			return false
		}
	}

	return true
}

// A mutable array has a fixed shape. Subscripts must still be constant
// to prevent a sizeof query from invoking user code in a constant expression.
func (lookup Lookup) fixedShape(expr ir.Expr) bool {
	switch x := expr.(type) {
	case *ir.Identifier:
		_, ok := lookup(x.Name)
		return ok
	case *ir.IndexExpr:
		return lookup.fixedShape(x.Value) && lookup.Expr(x.Indices...)
	default:
		return lookup.Expr(expr)
	}
}
