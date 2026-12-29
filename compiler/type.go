package compiler

import (
	"fmt"

	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

func (c *compiler) typ(tree antlr.ParseTree) (ir.Type, error) {
	switch ctx := tree.(type) {
	case parser.IQubitTypeContext:
		var size ir.Expr
		if ctx.Designator() != nil {
			x, err := c.expr(ctx.Designator().Expression())
			if err != nil {
				return ir.Type{}, err
			}

			size = x
		}

		return ir.Type{
			Kind: "qubit",
			Size: size,
		}, nil

	case parser.IScalarTypeContext:
		var size ir.Expr
		if ctx.Designator() != nil {
			x, err := c.expr(ctx.Designator().Expression())
			if err != nil {
				return ir.Type{}, err
			}

			size = x
		}

		var element *ir.Type
		if ctx.ScalarType() != nil {
			ele, err := c.typ(ctx.ScalarType())
			if err != nil {
				return ir.Type{}, err
			}

			element = &ele
		}

		return ir.Type{
			Kind:    ctx.GetChild(0).(antlr.TerminalNode).GetText(),
			Size:    size,
			Element: element,
		}, nil
	case parser.IArrayTypeContext:
		element, err := c.typ(ctx.ScalarType())
		if err != nil {
			return ir.Type{}, err
		}

		dims, err := c.expressions(ctx.ExpressionList())
		if err != nil {
			return ir.Type{}, err
		}

		return ir.Type{
			Kind:       "array",
			Element:    &element,
			Dimensions: dims,
		}, nil
	case parser.IArrayReferenceTypeContext:
		element, err := c.typ(ctx.ScalarType())
		if err != nil {
			return ir.Type{}, err
		}

		typ := ir.Type{
			Kind:     "array",
			ReadOnly: ctx.READONLY() != nil,
			Element:  &element,
		}

		if ctx.Expression() != nil {
			rank, err := c.expr(ctx.Expression())
			if err != nil {
				return ir.Type{}, err
			}

			typ.Rank = rank
			return typ, nil
		}

		dims, err := c.expressions(ctx.ExpressionList())
		if err != nil {
			return ir.Type{}, err
		}

		typ.Dimensions = dims
		return typ, nil
	default:
		return ir.Type{}, fmt.Errorf("unsupported type")
	}
}

func (c *compiler) parameterType(ctx parser.IArgumentDefinitionContext) (ir.Type, error) {
	switch {
	case ctx.QubitType() != nil:
		return c.typ(ctx.QubitType())
	case ctx.ScalarType() != nil:
		return c.typ(ctx.ScalarType())
	case ctx.ArrayReferenceType() != nil:
		return c.typ(ctx.ArrayReferenceType())
	default:
		typ := "bit"
		if ctx.QREG() != nil {
			typ = "qubit"
		}

		var size ir.Expr
		if ctx.Designator() != nil {
			s, err := c.expr(ctx.Designator().Expression())
			if err != nil {
				return ir.Type{}, err
			}

			size = s
		}

		return ir.Type{
			Kind: typ,
			Size: size,
		}, nil
	}
}
