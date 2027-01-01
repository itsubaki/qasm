package eval

import (
	"slices"

	"github.com/itsubaki/qasm/ir"
)

// Walk visits each value expression in source order, including both sides
// of short-circuit operators. Returning false skips the children. The
// visitor handles cast types separately from the value being converted.
func Walk(visit func(ir.Expr) bool, exprs ...ir.Expr) {
	for _, expr := range exprs {
		if expr == nil {
			continue
		}

		if visit(expr) {
			Walk(visit, children(expr)...)
		}
	}
}

// Postorder checks operands before the expressions whose types depend on them.
func Postorder(check func(ir.Expr) error, exprs ...ir.Expr) error {
	for _, expr := range exprs {
		if expr == nil {
			continue
		}

		if err := Postorder(check, children(expr)...); err != nil {
			return err
		}

		if err := check(expr); err != nil {
			return err
		}
	}

	return nil
}

func children(expr ir.Expr) []ir.Expr {
	switch x := expr.(type) {
	case *ir.UnaryExpr:
		return []ir.Expr{x.Value}
	case *ir.BinaryExpr:
		return []ir.Expr{x.Left, x.Right}
	case *ir.IndexExpr:
		return slices.Concat([]ir.Expr{x.Value}, x.Indices)
	case *ir.CastExpr:
		return []ir.Expr{x.Value}
	case *ir.RangeExpr:
		return []ir.Expr{x.Start, x.Step, x.Stop}
	case *ir.ArrayExpr:
		return x.Values
	case *ir.SetExpr:
		return x.Values
	case *ir.ConcatExpr:
		return x.Values
	case *ir.MeasureExpr:
		return []ir.Expr{x.Operand}
	case *ir.CallExpr:
		return x.Args
	}

	return nil
}
