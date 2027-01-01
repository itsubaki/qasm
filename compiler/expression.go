package compiler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

func (c *compiler) expr(tree antlr.ParseTree) (ir.Expr, error) {
	switch ctx := tree.(type) {
	case *parser.LiteralExpressionContext:
		if ctx.Identifier() != nil {
			name := ctx.Identifier().GetText()
			sym, ok := c.env.get(name)
			if !ok || sym.kind == "gate" || sym.kind == "function" {
				return nil, fmt.Errorf("undefined value %q", name)
			}

			return &ir.Identifier{
				Name: name,
			}, nil
		}

		text := strings.ReplaceAll(ctx.GetText(), "_", "")
		switch {
		case ctx.DecimalIntegerLiteral() != nil:
			value, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Value: value,
			}, nil
		case ctx.BinaryIntegerLiteral() != nil:
			value, err := strconv.ParseInt(text[2:], 2, 64)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Value: value,
			}, nil
		case ctx.OctalIntegerLiteral() != nil:
			value, err := strconv.ParseInt(text[2:], 8, 64)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Value: value,
			}, nil
		case ctx.HexIntegerLiteral() != nil:
			value, err := strconv.ParseInt(text[2:], 16, 64)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Value: value,
			}, nil
		case ctx.FloatLiteral() != nil:
			value, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Value: value,
			}, nil
		case ctx.BooleanLiteral() != nil:
			value, err := strconv.ParseBool(text)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Value: value,
			}, nil
		case ctx.BitstringLiteral() != nil:
			value, err := strconv.Unquote(text)
			if err != nil {
				return nil, err
			}

			return &ir.Literal{
				Kind:  "bitstring",
				Value: value,
			}, nil
		case ctx.TimingLiteral() != nil:
			return &ir.Literal{
				Kind:  "duration",
				Value: text,
			}, nil
		case ctx.ImaginaryLiteral() != nil:
			return &ir.Literal{
				Kind:  "imaginary",
				Value: text,
			}, nil
		case ctx.HardwareQubit() != nil:
			return c.hardwareQubit(text)
		default:
			return nil, fmt.Errorf("literal %q: %w", ctx.GetText(), ErrNotSupported)
		}
	case *parser.ParenthesisExpressionContext:
		return c.expr(ctx.Expression())
	case *parser.UnaryExpressionContext:
		value, err := c.expr(ctx.Expression())
		if err != nil {
			return nil, err
		}

		return &ir.UnaryExpr{
			Operator: ctx.GetOp().GetText(),
			Value:    value,
		}, nil
	case *parser.AdditiveExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), ctx.GetOp().GetText())
	case *parser.MultiplicativeExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), ctx.GetOp().GetText())
	case *parser.ComparisonExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), ctx.GetOp().GetText())
	case *parser.EqualityExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), ctx.GetOp().GetText())
	case *parser.BitshiftExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), ctx.GetOp().GetText())
	case *parser.PowerExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), "**")
	case *parser.LogicalAndExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), "&&")
	case *parser.LogicalOrExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), "||")
	case *parser.BitwiseAndExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), "&")
	case *parser.BitwiseOrExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), "|")
	case *parser.BitwiseXorExpressionContext:
		return c.binary(ctx.Expression(0), ctx.Expression(1), "^")
	case *parser.IndexExpressionContext:
		value, err := c.expr(ctx.Expression())
		if err != nil {
			return nil, err
		}

		return c.indexExpr(value, ctx.IndexOperator())
	case *parser.CallExpressionContext:
		name := ctx.Identifier().GetText()
		sym, ok := c.env.get(name)
		if !ok || sym.kind != "function" {
			return nil, fmt.Errorf("undefined function %q", name)
		}

		args, err := c.expressions(ctx.ExpressionList())
		if err != nil {
			return nil, err
		}

		if name == "sizeof" {
			if len(args) != 1 && len(args) != 2 {
				return nil, fmt.Errorf("sizeof expects one or two arguments, got %d", len(args))
			}
		} else if len(args) != sym.params {
			return nil, fmt.Errorf("%s expects %d arguments, got %d", name, sym.params, len(args))
		}

		return &ir.CallExpr{
			Name: name,
			Args: args,
		}, nil
	case *parser.CastExpressionContext:
		typ, err := func(ctx *parser.CastExpressionContext) (ir.Type, error) {
			if ctx.ScalarType() != nil {
				return c.typ(ctx.ScalarType())
			}

			return c.typ(ctx.ArrayType())
		}(ctx)
		if err != nil {
			return nil, err
		}

		value, err := c.expr(ctx.Expression())
		if err != nil {
			return nil, err
		}

		return &ir.CastExpr{
			Type:  typ,
			Value: value,
		}, nil
	case *parser.QuantumCallExpressionContext:
		return nil, quantumCallError(ctx)
	case *parser.MeasureExpressionContext:
		operand, err := c.operand(ctx.GateOperand())
		if err != nil {
			return nil, err
		}

		return &ir.MeasureExpr{
			Operand: operand,
		}, nil
	case *parser.DeclarationExpressionContext:
		switch {
		case ctx.QuantumCallExpression() != nil:
			return nil, quantumCallError(ctx.QuantumCallExpression())
		case ctx.Expression() != nil:
			return c.expr(ctx.Expression())
		case ctx.MeasureExpression() != nil:
			return c.expr(ctx.MeasureExpression())
		default:
			return c.expr(ctx.ArrayLiteral())
		}
	case *parser.ArrayLiteralContext:
		var values []ir.Expr
		for _, child := range ctx.GetChildren() {
			switch child := child.(type) {
			case parser.IExpressionContext:
				expr, err := c.expr(child)
				if err != nil {
					return nil, err
				}

				values = append(values, expr)
			case parser.IArrayLiteralContext:
				expr, err := c.expr(child)
				if err != nil {
					return nil, err
				}

				values = append(values, expr)
			}
		}

		return &ir.ArrayExpr{Values: values}, nil
	case *parser.SetExpressionContext:
		values, err := c.expressionList(ctx.AllExpression())
		return &ir.SetExpr{Values: values}, err
	case *parser.RangeExpressionContext:
		fields := make([]ir.Expr, len(ctx.AllCOLON())+1)
		var cursor int
		for _, child := range ctx.GetChildren() {
			if expr, ok := child.(parser.IExpressionContext); ok {
				field, err := c.expr(expr)
				if err != nil {
					return nil, err
				}

				fields[cursor] = field
			}

			if token, ok := child.(antlr.TerminalNode); ok && token.GetText() == ":" {
				cursor++
			}
		}

		rangeExpr := &ir.RangeExpr{
			Start: fields[0],
			Stop:  fields[len(fields)-1],
		}

		if len(fields) == 3 {
			rangeExpr.Step = fields[1]
		}

		return rangeExpr, nil
	case *parser.AliasExpressionContext:
		values, err := c.expressionList(ctx.AllExpression())
		if err != nil {
			return nil, err
		}

		if len(values) == 1 {
			return values[0], nil
		}

		return &ir.ConcatExpr{
			Values: values,
		}, nil
	default:
		if tree == nil {
			return nil, fmt.Errorf("missing expression")
		}

		return nil, fmt.Errorf("expression %q: %w", tree.GetText(), ErrNotSupported)
	}
}

func quantumCallError(ctx parser.IQuantumCallExpressionContext) error {
	return fmt.Errorf("defcal call %q: %w", ctx.Identifier().GetText(), ErrNotSupported)
}

func (c *compiler) binary(left, right parser.IExpressionContext, operator string) (ir.Expr, error) {
	a, err := c.expr(left)
	if err != nil {
		return nil, err
	}

	b, err := c.expr(right)
	if err != nil {
		return nil, err
	}

	return &ir.BinaryExpr{
		Operator: operator,
		Left:     a,
		Right:    b,
	}, nil
}

func (c *compiler) expressions(ctx parser.IExpressionListContext) ([]ir.Expr, error) {
	if ctx == nil {
		return nil, nil
	}

	return c.expressionList(ctx.AllExpression())
}

func (c *compiler) expressionList(expressions []parser.IExpressionContext) ([]ir.Expr, error) {
	var values []ir.Expr
	for _, expression := range expressions {
		value, err := c.expr(expression)
		if err != nil {
			return nil, err
		}

		values = append(values, value)
	}

	return values, nil
}

func (c *compiler) indices(ctx parser.IIndexOperatorContext) ([]ir.Expr, error) {
	var indices []ir.Expr
	for _, child := range ctx.GetChildren() {
		switch child := child.(type) {
		case parser.IExpressionContext:
			value, err := c.expr(child)
			if err != nil {
				return nil, err
			}

			indices = append(indices, value)
		case parser.IRangeExpressionContext:
			value, err := c.expr(child)
			if err != nil {
				return nil, err
			}

			indices = append(indices, value)
		case parser.ISetExpressionContext:
			value, err := c.expr(child)
			if err != nil {
				return nil, err
			}

			indices = append(indices, value)
		}
	}

	return indices, nil
}

func (c *compiler) indexed(ctx parser.IIndexedIdentifierContext) (ir.Expr, error) {
	name := ctx.Identifier().GetText()
	if _, ok := c.env.get(name); !ok {
		return nil, fmt.Errorf("undefined %q", name)
	}

	var value ir.Expr = &ir.Identifier{
		Name: name,
	}

	for _, index := range ctx.AllIndexOperator() {
		v, err := c.indexExpr(value, index)
		if err != nil {
			return nil, err
		}

		value = v
	}

	return value, nil
}

func (c *compiler) indexExpr(value ir.Expr, index parser.IIndexOperatorContext) (ir.Expr, error) {
	if id, ok := value.(*ir.Identifier); ok && c.inGate {
		if sym, ok := c.env.get(id.Name); ok && sym.kind == "qubit" {
			return nil, fmt.Errorf("cannot index gate operand %q", id.Name)
		}
	}

	indices, err := c.indices(index)
	if err != nil {
		return nil, err
	}

	return &ir.IndexExpr{
		Value:   value,
		Indices: indices,
	}, nil
}
