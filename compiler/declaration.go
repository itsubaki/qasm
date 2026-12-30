package compiler

import (
	"fmt"

	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

func (c *compiler) classicalType(scalar parser.IScalarTypeContext, array parser.IArrayTypeContext) (ir.Type, error) {
	if scalar != nil {
		return c.typ(scalar)
	}

	return c.typ(array)
}

func (c *compiler) quantumDeclaration(ctx *parser.QuantumDeclarationStatementContext) (ir.Op, error) {
	typ, err := c.typ(ctx.QubitType())
	if err != nil {
		return nil, err
	}

	return c.declaration(&ir.Declaration{
		Name: ctx.Identifier().GetText(),
		Type: typ,
	}, nil)
}

func (c *compiler) classicalDeclaration(ctx *parser.ClassicalDeclarationStatementContext) (ir.Op, error) {
	typ, err := c.classicalType(ctx.ScalarType(), ctx.ArrayType())
	if err != nil {
		return nil, err
	}

	return c.declaration(&ir.Declaration{
		Name: ctx.Identifier().GetText(),
		Type: typ,
	}, ctx.DeclarationExpression())
}

func (c *compiler) constDeclaration(ctx *parser.ConstDeclarationStatementContext) (ir.Op, error) {
	typ, err := c.typ(ctx.ScalarType())
	if err != nil {
		return nil, err
	}

	return c.declaration(&ir.Declaration{
		Name:     ctx.Identifier().GetText(),
		Type:     typ,
		Constant: true,
	}, ctx.DeclarationExpression())
}

func (c *compiler) ioDeclaration(ctx *parser.IoDeclarationStatementContext) (ir.Op, error) {
	if c.env.outer != nil {
		return nil, fmt.Errorf("input and output declarations require global scope")
	}

	typ, err := c.classicalType(ctx.ScalarType(), ctx.ArrayType())
	if err != nil {
		return nil, err
	}

	return c.declaration(&ir.Declaration{
		Name:   ctx.Identifier().GetText(),
		Type:   typ,
		Input:  ctx.INPUT() != nil,
		Output: ctx.OUTPUT() != nil,
	}, nil)
}

func (c *compiler) oldStyleDeclaration(ctx *parser.OldStyleDeclarationStatementContext) (ir.Op, error) {
	kind := "bit"
	if ctx.QREG() != nil {
		kind = "qubit"
	}

	var size ir.Expr
	if ctx.Designator() != nil {
		s, err := c.expr(ctx.Designator().Expression())
		if err != nil {
			return nil, err
		}

		size = s
	}

	return c.declaration(&ir.Declaration{
		Name: ctx.Identifier().GetText(),
		Type: ir.Type{
			Kind: kind,
			Size: size,
		},
	}, nil)
}

func (c *compiler) aliasDeclaration(ctx *parser.AliasDeclarationStatementContext) (ir.Op, error) {
	value, err := c.expr(ctx.AliasExpression())
	if err != nil {
		return nil, err
	}

	if !c.aliasable(value) {
		return nil, fmt.Errorf("alias must refer to quantum operands declared by name")
	}

	if err := c.env.declare(ctx.Identifier().GetText(), symbol{kind: "qubit"}); err != nil {
		return nil, err
	}

	op := &ir.Alias{
		Name:  ctx.Identifier().GetText(),
		Value: value,
	}

	return op, nil
}

func (c *compiler) declaration(op *ir.Declaration, initializer parser.IDeclarationExpressionContext) (ir.Op, error) {
	if c.env.outer != nil && (op.Type.Kind == "qubit" || op.Type.Kind == "array") {
		return nil, fmt.Errorf("%s declarations require global scope", op.Type.Kind)
	}

	if initializer != nil {
		value, err := c.expr(initializer)
		if err != nil {
			return nil, err
		}

		op.Value = value
	}

	kind := "value"
	if op.Input {
		kind = "input"
	} else if op.Constant {
		kind = "constant"
	} else if op.Type.Kind == "qubit" || op.Type.Kind == "bit" {
		kind = op.Type.Kind
	}

	if err := c.env.declare(op.Name, symbol{kind: kind}); err != nil {
		return nil, err
	}

	return op, nil
}
