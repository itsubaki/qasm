// Package constant checks expression dependencies without evaluating them.
package constant

import (
	"fmt"
	"math"

	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Numbers returns a fresh set of the predefined mathematical constants.
func Numbers() map[string]float64 {
	return map[string]float64{
		"pi": math.Pi, "π": math.Pi, "tau": 2 * math.Pi, "τ": 2 * math.Pi, "euler": math.E, "ℇ": math.E,
	}
}

// Lookup reports whether a name is a compile-time constant and whether it
// is bound. Only unbound call names can refer to mathematical builtins.
type Lookup func(name string) (constant, defined bool)

// CheckWidth checks classical widths and array ranks, including in signatures.
// Array lengths and qubit parameter sizes may depend on earlier arguments.
// Pass nil for size if the caller resolves the type immediately afterwards.
func (lookup Lookup) CheckWidth(t ir.Type, size func(ir.Expr) (int, error)) error {
	if err := lookup.CheckCasts(size, t.Dimensions...); err != nil {
		return err
	}

	if err := lookup.CheckCasts(size, t.Size, t.Rank); err != nil {
		return err
	}

	if t.Kind != "qubit" && t.Size != nil {
		if !lookup.Expr(t.Size) {
			return fmt.Errorf("%s size requires a constant expression", t.Kind)
		}

		if size != nil {
			width, err := size(t.Size)
			if err != nil {
				return err
			}

			switch t.Kind {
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
			if _, err := size(t.Rank); err != nil {
				return err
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
	for _, expr := range exprs {
		var err error
		switch x := expr.(type) {
		case *ir.CastExpr:
			if err = lookup.CheckWidth(x.Type, size); err == nil {
				err = lookup.CheckCasts(size, x.Value)
			}
		case *ir.UnaryExpr:
			err = lookup.CheckCasts(size, x.Value)
		case *ir.BinaryExpr:
			err = lookup.CheckCasts(size, x.Left, x.Right)
		case *ir.IndexExpr:
			if err = lookup.CheckCasts(size, x.Value); err == nil {
				err = lookup.CheckCasts(size, x.Indices...)
			}
		case *ir.RangeExpr:
			err = lookup.CheckCasts(size, x.Start, x.Step, x.Stop)
		case *ir.ArrayExpr:
			err = lookup.CheckCasts(size, x.Values...)
		case *ir.SetExpr:
			err = lookup.CheckCasts(size, x.Values...)
		case *ir.ConcatExpr:
			err = lookup.CheckCasts(size, x.Values...)
		case *ir.CallExpr:
			err = lookup.CheckCasts(size, x.Args...)
		case *ir.MeasureExpr:
			err = lookup.CheckCasts(size, x.Operand)
		}

		if err != nil {
			return err
		}
	}

	return nil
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
			ok = !defined && lookup.Expr(x.Args...)
		}

		if !ok {
			return false
		}
	}

	return true
}
