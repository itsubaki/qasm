package compiler

import (
	"fmt"

	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

func (c *compiler) ifStatement(ctx *parser.IfStatementContext) (ir.Op, error) {
	condition, err := c.expr(ctx.Expression())
	if err != nil {
		return nil, err
	}

	then, err := c.body(ctx.GetIf_body())
	if err != nil {
		return nil, err
	}

	var other []ir.Op
	if ctx.GetElse_body() != nil {
		body, err := c.body(ctx.GetElse_body())
		if err != nil {
			return nil, err
		}

		other = body
	}

	op := &ir.If{
		Condition: condition,
		Then:      then,
		Else:      other,
	}

	return op, nil
}

func (c *compiler) whileLoop(ctx *parser.WhileStatementContext) (ir.Op, error) {
	condition, err := c.expr(ctx.Expression())
	if err != nil {
		return nil, err
	}

	enclosed := *c
	enclosed.inLoop = true
	body, err := enclosed.body(ctx.StatementOrScope())
	if err != nil {
		return nil, err
	}

	op := &ir.While{
		Condition: condition,
		Body:      body,
	}

	return op, nil
}

func (c *compiler) forLoop(ctx *parser.ForStatementContext) (ir.Op, error) {
	typ, err := c.typ(ctx.ScalarType())
	if err != nil {
		return nil, err
	}

	iterable, err := func(ctx *parser.ForStatementContext) (ir.Expr, error) {
		if ctx.RangeExpression() != nil {
			return c.expr(ctx.RangeExpression())
		}

		if ctx.SetExpression() != nil {
			return c.expr(ctx.SetExpression())
		}

		return c.expr(ctx.Expression())
	}(ctx)
	if err != nil {
		return nil, err
	}

	enclosed := c.enclosed()
	enclosed.inLoop = true
	name := ctx.Identifier().GetText()
	if err := enclosed.env.declare(name, symbol{kind: "value"}); err != nil {
		return nil, err
	}

	body, err := enclosed.bodyInScope(ctx.GetBody())
	if err != nil {
		return nil, err
	}

	return &ir.For{
		Variable: name,
		Type:     typ,
		Iterable: iterable,
		Body:     body,
	}, nil
}

func (c *compiler) switchStatement(ctx *parser.SwitchStatementContext) (ir.Op, error) {
	value, err := c.expr(ctx.Expression())
	if err != nil {
		return nil, err
	}

	var cases []ir.SwitchCase
	for _, item := range ctx.AllSwitchCaseItem() {
		values, err := c.expressions(item.ExpressionList())
		if err != nil {
			return nil, err
		}

		body, err := c.enclosed().statements(item.Scope().AllStatementOrScope())
		if err != nil {
			return nil, err
		}

		cases = append(cases, ir.SwitchCase{
			Values:  values,
			Default: item.DEFAULT() != nil,
			Body:    body,
		})
	}

	return &ir.Switch{
		Value: value,
		Cases: cases,
	}, nil
}

func (c *compiler) returnStatement(ctx *parser.ReturnStatementContext) (ir.Op, error) {
	if !c.inFunction {
		return nil, fmt.Errorf("return outside a function")
	}

	if ctx.QuantumCallExpression() != nil {
		return nil, quantumCallError(ctx.QuantumCallExpression())
	}

	if ctx.MeasureExpression() != nil {
		value, err := c.expr(ctx.MeasureExpression())
		if err != nil {
			return nil, err
		}

		return &ir.Return{Value: value}, nil
	}

	if ctx.Expression() != nil {
		value, err := c.expr(ctx.Expression())
		if err != nil {
			return nil, err
		}

		return &ir.Return{Value: value}, nil
	}

	return &ir.Return{}, nil
}
