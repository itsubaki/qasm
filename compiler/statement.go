package compiler

import (
	"fmt"

	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

func (c *compiler) statements(statements []parser.IStatementOrScopeContext) ([]ir.Op, error) {
	ops := make([]ir.Op, 0)
	for _, s := range statements {
		compiled, err := c.statement(s)
		if err != nil {
			return nil, fmt.Errorf("line %d:%d: %w", s.GetStart().GetLine(), s.GetStart().GetColumn(), err)
		}

		ops = append(ops, compiled...)
	}

	return ops, nil
}

func (c *compiler) body(ctx parser.IStatementOrScopeContext) ([]ir.Op, error) {
	return c.enclosed().bodyInScope(ctx)
}

func (c *compiler) bodyInScope(ctx parser.IStatementOrScopeContext) ([]ir.Op, error) {
	if ctx.Scope() != nil {
		return c.statements(ctx.Scope().AllStatementOrScope())
	}

	return c.statements([]parser.IStatementOrScopeContext{ctx})
}

func (c *compiler) statement(ctx parser.IStatementOrScopeContext) ([]ir.Op, error) {
	if ctx.Scope() != nil {
		body, err := c.enclosed().statements(ctx.Scope().AllStatementOrScope())
		if err != nil {
			return nil, err
		}

		return []ir.Op{
			&ir.Block{
				Body: body,
			},
		}, nil
	}

	s := ctx.Statement()
	if len(s.AllAnnotation()) > 0 {
		return nil, fmt.Errorf("annotations: %w", ErrNotSupported)
	}

	if c.inGate && s.GateCallStatement() == nil && s.BarrierStatement() == nil && s.NopStatement() == nil && s.ForStatement() == nil {
		return nil, fmt.Errorf("non-unitary gate statement %q", s.GetText())
	}

	for _, child := range s.GetChildren() {
		switch ctx := child.(type) {
		case *parser.IncludeStatementContext:
			return c.include(ctx)
		case *parser.GateStatementContext:
			if c.env.outer != nil {
				return nil, fmt.Errorf("gate declarations require global scope")
			}

			op, err := c.gateDefinition(ctx)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.GateCallStatementContext:
			op, err := c.gateCall(ctx)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.DefStatementContext:
			if c.env.outer != nil {
				return nil, fmt.Errorf("def declarations require global scope")
			}

			// Make the function visible to its own body, but not to earlier statements.
			if err := c.declareFunction(ctx); err != nil {
				return nil, err
			}

			op, err := c.functionDefinition(ctx)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.QuantumDeclarationStatementContext:
			typ, err := c.typ(ctx.QubitType())
			if err != nil {
				return nil, err
			}

			op, err := c.declaration(&ir.Declaration{
				Name: ctx.Identifier().GetText(),
				Type: typ,
			}, nil)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.ClassicalDeclarationStatementContext:
			typ, err := func(ctx *parser.ClassicalDeclarationStatementContext) (ir.Type, error) {
				if ctx.ScalarType() != nil {
					return c.typ(ctx.ScalarType())
				}

				return c.typ(ctx.ArrayType())
			}(ctx)
			if err != nil {
				return nil, err
			}

			op, err := c.declaration(&ir.Declaration{
				Name: ctx.Identifier().GetText(),
				Type: typ,
			}, ctx.DeclarationExpression())
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.ConstDeclarationStatementContext:
			typ, err := c.typ(ctx.ScalarType())
			if err != nil {
				return nil, err
			}

			op, err := c.declaration(&ir.Declaration{
				Name:     ctx.Identifier().GetText(),
				Type:     typ,
				Constant: true,
			}, ctx.DeclarationExpression())
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.IoDeclarationStatementContext:
			if c.env.outer != nil {
				return nil, fmt.Errorf("input and output declarations require global scope")
			}

			typ, err := func(ctx *parser.IoDeclarationStatementContext) (ir.Type, error) {
				if ctx.ScalarType() != nil {
					return c.typ(ctx.ScalarType())
				}

				return c.typ(ctx.ArrayType())
			}(ctx)
			if err != nil {
				return nil, err
			}

			op, err := c.declaration(&ir.Declaration{
				Name:   ctx.Identifier().GetText(),
				Type:   typ,
				Input:  ctx.INPUT() != nil,
				Output: ctx.OUTPUT() != nil,
			}, nil)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.OldStyleDeclarationStatementContext:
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

			op, err := c.declaration(&ir.Declaration{
				Name: ctx.Identifier().GetText(),
				Type: ir.Type{
					Kind: kind,
					Size: size,
				},
			}, nil)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.AliasDeclarationStatementContext:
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

			return []ir.Op{op}, nil
		case *parser.AssignmentStatementContext:
			op, err := c.assignment(ctx)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.MeasureArrowAssignmentStatementContext:
			if ctx.QuantumCallExpression() != nil {
				return nil, quantumCallError(ctx.QuantumCallExpression())
			}

			value, err := c.expr(ctx.MeasureExpression())
			if err != nil {
				return nil, err
			}

			if ctx.IndexedIdentifier() == nil {
				return []ir.Op{&ir.ExpressionStatement{Expression: value}}, nil
			}

			target, err := c.target(ctx.IndexedIdentifier())
			if err != nil {
				return nil, err
			}

			op := &ir.Assignment{
				Target:   target,
				Operator: "=",
				Value:    value,
			}

			return []ir.Op{op}, nil
		case *parser.ResetStatementContext:
			operand, err := c.operand(ctx.GateOperand())
			if err != nil {
				return nil, err
			}

			return []ir.Op{&ir.Reset{Operand: operand}}, nil
		case *parser.NopStatementContext:
			operands, err := c.operands(ctx.GateOperandList())
			if err != nil {
				return nil, err
			}

			return []ir.Op{&ir.Nop{Operands: operands}}, nil
		case *parser.BarrierStatementContext:
			operands, err := c.operands(ctx.GateOperandList())
			if err != nil {
				return nil, err
			}

			return []ir.Op{&ir.Barrier{Operands: operands}}, nil
		case *parser.ExpressionStatementContext:
			expr, err := c.expr(ctx.Expression())
			if err != nil {
				return nil, err
			}

			return []ir.Op{&ir.ExpressionStatement{Expression: expr}}, nil
		case *parser.IfStatementContext:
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

			return []ir.Op{op}, nil
		case *parser.WhileStatementContext:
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

			return []ir.Op{op}, nil
		case *parser.ForStatementContext:
			op, err := c.forLoop(ctx)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.SwitchStatementContext:
			op, err := c.switchStatement(ctx)
			if err != nil {
				return nil, err
			}

			return []ir.Op{op}, nil
		case *parser.ReturnStatementContext:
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

				return []ir.Op{&ir.Return{Value: value}}, nil
			}

			if ctx.Expression() != nil {
				value, err := c.expr(ctx.Expression())
				if err != nil {
					return nil, err
				}

				return []ir.Op{&ir.Return{Value: value}}, nil
			}

			return []ir.Op{&ir.Return{}}, nil
		case *parser.BreakStatementContext:
			if !c.inLoop {
				return nil, fmt.Errorf("break outside a loop")
			}

			return []ir.Op{&ir.Break{}}, nil
		case *parser.ContinueStatementContext:
			if !c.inLoop {
				return nil, fmt.Errorf("continue outside a loop")
			}

			return []ir.Op{&ir.Continue{}}, nil
		case *parser.EndStatementContext:
			return []ir.Op{&ir.End{}}, nil
		default:
			return nil, fmt.Errorf("statement %q: %w", s.GetText(), ErrNotSupported)
		}
	}

	return nil, fmt.Errorf("statement %q: %w", s.GetText(), ErrNotSupported)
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

func (c *compiler) target(ctx parser.IIndexedIdentifierContext) (ir.Expr, error) {
	name := ctx.Identifier().GetText()
	sym, ok := c.env.get(name)
	if !ok {
		return nil, fmt.Errorf("undefined %q", name)
	}

	if sym.kind != "value" && sym.kind != "bit" {
		return nil, fmt.Errorf("cannot assign to %q", name)
	}

	return c.indexed(ctx)
}

func (c *compiler) assignment(ctx *parser.AssignmentStatementContext) (ir.Op, error) {
	target, err := c.target(ctx.IndexedIdentifier())
	if err != nil {
		return nil, err
	}

	value, err := func(ctx *parser.AssignmentStatementContext) (ir.Expr, error) {
		if ctx.QuantumCallExpression() != nil {
			return nil, quantumCallError(ctx.QuantumCallExpression())
		}

		if ctx.MeasureExpression() != nil {
			return c.expr(ctx.MeasureExpression())
		}

		return c.expr(ctx.Expression())
	}(ctx)
	if err != nil {
		return nil, err
	}

	return &ir.Assignment{
		Target:   target,
		Operator: ctx.GetOp().GetText(),
		Value:    value,
	}, nil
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
