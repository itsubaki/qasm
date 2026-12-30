package eval

import "github.com/itsubaki/qasm/ir"

// Walk visits each value expression in source order, including both sides
// of short-circuit operators. Returning false skips the children. The
// visitor handles cast types separately from the value being converted.
func Walk(visit func(ir.Expr) bool, exprs ...ir.Expr) {
	for _, expr := range exprs {
		if expr == nil {
			continue
		}

		if !visit(expr) {
			continue
		}

		switch x := expr.(type) {
		case *ir.UnaryExpr:
			Walk(visit, x.Value)
		case *ir.BinaryExpr:
			Walk(visit, x.Left, x.Right)
		case *ir.IndexExpr:
			Walk(visit, x.Value)
			Walk(visit, x.Indices...)
		case *ir.CastExpr:
			Walk(visit, x.Value)
		case *ir.RangeExpr:
			Walk(visit, x.Start, x.Step, x.Stop)
		case *ir.ArrayExpr:
			Walk(visit, x.Values...)
		case *ir.SetExpr:
			Walk(visit, x.Values...)
		case *ir.ConcatExpr:
			Walk(visit, x.Values...)
		case *ir.MeasureExpr:
			Walk(visit, x.Operand)
		case *ir.CallExpr:
			Walk(visit, x.Args...)
		}
	}
}
