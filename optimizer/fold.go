package optimizer

import (
	"math"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

func foldConstants(circuit *ir.Circuit) (bool, error) {
	r := &rewriter{
		expression: func(expr ir.Expr, _ *scope) (ir.Expr, bool) {
			if literal := fold(expr); literal != nil {
				return literal, true
			}

			return expr, false
		},
	}

	return r.circuit(circuit)
}

func fold(expr ir.Expr) *ir.Literal {
	switch expr := expr.(type) {
	case *ir.UnaryExpr:
		literal, ok := expr.Value.(*ir.Literal)
		if !ok || literal.Kind != "" {
			return nil
		}

		operand := value.New(literal.Value)
		operations := map[string]func() (*value.Value, error){
			"+": operand.Positive,
			"-": operand.Negative,
			"!": operand.BoolNot,
			"~": operand.BitNot,
		}

		operation, ok := operations[expr.Operator]
		if !ok {
			return nil
		}

		result, err := operation()
		if err != nil {
			return nil
		}

		return scalarLiteral(result.Value())
	case *ir.BinaryExpr:
		left, ok := expr.Left.(*ir.Literal)
		if !ok || left.Kind != "" {
			return nil
		}

		if expr.Operator == "&&" || expr.Operator == "||" {
			condition, ok := truth(left)
			if !ok {
				return nil
			}

			if expr.Operator == "&&" && !condition || expr.Operator == "||" && condition {
				return scalarLiteral(condition)
			}

			right, ok := truth(expr.Right)
			if !ok {
				return nil
			}

			return scalarLiteral(right)
		}

		right, ok := expr.Right.(*ir.Literal)
		if !ok || right.Kind != "" {
			return nil
		}

		if expr.Operator == "**" {
			return foldPower(left.Value, right.Value)
		}

		return foldBinary(expr.Operator, left.Value, right.Value)
	default:
		return nil
	}
}

func foldBinary(operator string, left, right any) *ir.Literal {
	operations := map[string]func(*value.Value, *value.Value) (*value.Value, error){
		"+":  (*value.Value).Add,
		"-":  (*value.Value).Sub,
		"*":  (*value.Value).Mul,
		"/":  (*value.Value).Div,
		"%":  (*value.Value).Mod,
		"==": (*value.Value).Eq,
		"!=": (*value.Value).NotEq,
		"<":  (*value.Value).LessThan,
		"<=": (*value.Value).LessThanOrEqual,
		">":  (*value.Value).GreaterThan,
		">=": (*value.Value).GreaterThanOrEqual,
		"&":  (*value.Value).BitAnd,
		"|":  (*value.Value).BitOr,
		"^":  (*value.Value).BitXor,
		"<<": (*value.Value).ShiftLeft,
		">>": (*value.Value).ShiftRight,
	}

	operation, ok := operations[operator]
	if !ok {
		return nil
	}

	if operator == "/" || operator == "%" {
		if number, ok := numeric(right); ok && number == 0 {
			return nil
		}
	}

	result, err := operation(value.New(left), value.New(right))
	if err != nil {
		return nil
	}

	return scalarLiteral(result.Value())
}

func foldPower(left, right any) *ir.Literal {
	if base, ok := left.(int64); ok {
		if exponent, ok := right.(int64); ok && exponent >= 0 {
			var result int64 = 1
			for exponent > 0 {
				if exponent&1 != 0 {
					result *= base
				}
				base *= base
				exponent >>= 1
			}

			return scalarLiteral(result)
		}
	}

	base, baseOK := numeric(left)
	exponent, exponentOK := numeric(right)
	if !baseOK || !exponentOK {
		return nil
	}

	result := math.Pow(base, exponent)
	if _, ok := left.(int64); ok && exponent >= 0 && math.Trunc(exponent) == exponent && result < math.MaxInt64 && result >= math.MinInt64 {
		return scalarLiteral(int64(result))
	}

	return scalarLiteral(result)
}

func scalarLiteral(val any) *ir.Literal {
	switch val := val.(type) {
	case int64, bool:
		return &ir.Literal{
			Value: val,
		}
	case float64:
		if !math.IsNaN(val) && !math.IsInf(val, 0) {
			return &ir.Literal{
				Value: val,
			}
		}
	}

	return nil
}

func numeric(val any) (float64, bool) {
	switch val := val.(type) {
	case int64:
		return float64(val), true
	case float64:
		return val, true
	case bool:
		if val {
			return 1, true
		}

		return 0, true
	default:
		return 0, false
	}
}

func truth(expr ir.Expr) (bool, bool) {
	literal, ok := expr.(*ir.Literal)
	if !ok || literal.Kind != "" {
		return false, false
	}

	number, ok := numeric(literal.Value)
	return number != 0, ok
}
