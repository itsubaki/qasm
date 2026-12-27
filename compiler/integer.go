package compiler

import (
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/ir"
)

// caseLabel normalizes equal signed and unsigned values to the same map key.
func (c *compiler) caseLabel(expr ir.Expr) any {
	switch n := eval.Unwrap(c.integerExpression(expr)).(type) {
	case int64:
		if n < 0 {
			return n
		}
		return uint(n)
	case uint:
		return n
	}
	return nil
}

func (c *compiler) constantInteger(expr ir.Expr, typ ir.Type) any {
	if typ.Kind != "int" && typ.Kind != "uint" {
		return nil
	}

	width := 64
	if typ.Size != nil {
		n, err := eval.Integer(c.integerExpression(typ.Size))
		if err != nil {
			return nil
		}
		width = int(n)
	}

	v := c.integerExpression(expr)
	if v == nil {
		return nil
	}

	result, _ := eval.CastInteger(v, width, typ.Kind == "uint")
	return result
}

// integerExpression recognizes constant labels without executing calls.
// Expressions that require runtime evaluation have no compile-time value.
func (c *compiler) integerExpression(expr ir.Expr) any {
	switch expr := expr.(type) {
	case *ir.Literal:
		if expr.Kind == "" {
			return expr.Value
		}
	case *ir.Identifier:
		sym, _ := c.env.get(expr.Name)
		return sym.integer
	case *ir.CastExpr:
		return c.constantInteger(expr.Value, expr.Type)
	case *ir.UnaryExpr:
		if v := c.integerExpression(expr.Value); v != nil {
			result, _ := eval.Unary(v, expr.Operator)
			return result
		}
	case *ir.BinaryExpr:
		left := c.integerExpression(expr.Left)
		right := c.integerExpression(expr.Right)
		if left != nil && right != nil {
			result, _ := eval.Binary(left, right, expr.Operator)
			return result
		}
	}

	return nil
}
