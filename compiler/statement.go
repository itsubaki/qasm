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

			return singleOp(c.gateDefinition(ctx))
		case *parser.GateCallStatementContext:
			return singleOp(c.gateCall(ctx))
		case *parser.DefStatementContext:
			if c.env.outer != nil {
				return nil, fmt.Errorf("def declarations require global scope")
			}

			// Make the function visible to its own body, but not to earlier statements.
			if err := c.declareFunction(ctx); err != nil {
				return nil, err
			}

			return singleOp(c.functionDefinition(ctx))
		case *parser.QuantumDeclarationStatementContext:
			return singleOp(c.quantumDeclaration(ctx))
		case *parser.ClassicalDeclarationStatementContext:
			return singleOp(c.classicalDeclaration(ctx))
		case *parser.ConstDeclarationStatementContext:
			return singleOp(c.constDeclaration(ctx))
		case *parser.IoDeclarationStatementContext:
			return singleOp(c.ioDeclaration(ctx))
		case *parser.OldStyleDeclarationStatementContext:
			return singleOp(c.oldStyleDeclaration(ctx))
		case *parser.AliasDeclarationStatementContext:
			return singleOp(c.aliasDeclaration(ctx))
		case *parser.AssignmentStatementContext:
			return singleOp(c.assignment(ctx))
		case *parser.MeasureArrowAssignmentStatementContext:
			return singleOp(c.measurement(ctx))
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
			return singleOp(c.ifStatement(ctx))
		case *parser.WhileStatementContext:
			return singleOp(c.whileLoop(ctx))
		case *parser.ForStatementContext:
			return singleOp(c.forLoop(ctx))
		case *parser.SwitchStatementContext:
			return singleOp(c.switchStatement(ctx))
		case *parser.ReturnStatementContext:
			return singleOp(c.returnStatement(ctx))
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

// An include expands to multiple operations. Other statement handlers
// produce one operation and propagate conversion errors unchanged.
func singleOp(op ir.Op, err error) ([]ir.Op, error) {
	if err != nil {
		return nil, err
	}

	return []ir.Op{op}, nil
}

func (c *compiler) measurement(ctx *parser.MeasureArrowAssignmentStatementContext) (ir.Op, error) {
	if ctx.QuantumCallExpression() != nil {
		return nil, quantumCallError(ctx.QuantumCallExpression())
	}

	value, err := c.expr(ctx.MeasureExpression())
	if err != nil {
		return nil, err
	}

	if ctx.IndexedIdentifier() == nil {
		return &ir.ExpressionStatement{Expression: value}, nil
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
