package compiler

import (
	"math"
	"strconv"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/eval"
	"github.com/itsubaki/qasm/ir"
)

// Keep the usual signed type for small literals and retain all 64 bits
// for magnitudes above MaxInt64.
func integerLiteral(text string, base int) (*ir.Literal, error) {
	n, err := strconv.ParseUint(text, base, 64)
	if err != nil {
		return nil, err
	}

	if n <= math.MaxInt64 {
		return &ir.Literal{Value: int64(n)}, nil
	}

	return &ir.Literal{Value: uint(n)}, nil
}

// caseLabel normalizes equal signed and unsigned values to the same map key.
func (c *compiler) caseLabel(expr ir.Expr) any {
	switch n := eval.Unwrap(c.constantExpression(expr)).(type) {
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

// An integer converted to a register wider than 64 bits has only zeroes
// above its low word. Keep that word without allocating the entire register.
type wideBits uint

func (c *compiler) castConstant(expr ir.Expr, typ ir.Type) any {
	switch typ.Kind {
	case "int", "uint", "float", "bool", "bit", "angle":
	default:
		return nil
	}

	width := 64
	if typ.Size != nil {
		n, err := eval.Integer(c.constantExpression(typ.Size))
		if err != nil {
			return nil
		}
		width = int(n)
	}

	v := c.constantExpression(expr)
	if v == nil {
		return nil
	}

	switch typ.Kind {
	case "angle":
		if phase, err := eval.CastAngle(v, width); err == nil {
			return phase
		}
	case "bit":
		v = eval.Unwrap(v)
		if phase, ok := v.(*angle.Angle); ok {
			if typ.Size == nil || width != int(phase.Bits) {
				return nil
			}
			v = phase.K
		}
		if typ.Size == nil {
			if bits, ok := v.([]bool); ok && len(bits) != 1 {
				return nil
			}
			b, err := eval.Boolean(v)
			if err != nil {
				return nil
			}
			return b
		}
		if width > 64 {
			switch n := v.(type) {
			case int64:
				return wideBits(n)
			case uint:
				return wideBits(n)
			case []bool:
				if len(n) == width {
					return n
				}
			}
			return nil
		}
		if bits, err := eval.CastBits(v, width); err == nil {
			return bits
		}
	case "float":
		n, err := eval.Number(v)
		if err != nil {
			return nil
		}

		switch width {
		case 32:
			return float64(float32(n))
		case 64:
			return n
		}
	case "bool":
		if b, err := eval.Boolean(v); err == nil {
			return b
		}
	case "int", "uint":
		if bits, ok := v.(wideBits); ok {
			v = uint(bits)
		}
		result, _ := eval.CastInteger(v, width, typ.Kind == "uint")
		return result
	}

	return nil
}

// constantExpression recognizes constant labels without executing calls.
// Expressions that require runtime evaluation have no compile-time value.
func (c *compiler) constantExpression(expr ir.Expr) any {
	switch expr := expr.(type) {
	case *ir.Literal:
		if expr.Kind == "bitstring" {
			if bits, err := eval.ParseBitString(expr.Value.(string)); err == nil {
				return bits
			}
		}
		if expr.Kind == "" {
			return expr.Value
		}
	case *ir.Identifier:
		sym, _ := c.env.get(expr.Name)
		return sym.constant
	case *ir.CastExpr:
		return c.castConstant(expr.Value, expr.Type)
	case *ir.UnaryExpr:
		if v := c.constantExpression(expr.Value); v != nil {
			result, _ := eval.Unary(v, expr.Operator)
			return result
		}
	case *ir.BinaryExpr:
		left := c.constantExpression(expr.Left)
		right := c.constantExpression(expr.Right)
		if left != nil && right != nil {
			result, _ := eval.Binary(left, right, expr.Operator)
			return result
		}
	}

	return nil
}
