package compiler

import (
	"fmt"
	"strconv"

	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

func (c *compiler) gateCall(ctx *parser.GateCallStatementContext) (ir.Op, error) {
	name := "gphase"
	if ctx.Identifier() != nil {
		name = ctx.Identifier().GetText()
	}

	sym, ok := c.env.get(name)
	if !ok || sym.kind != "gate" {
		return nil, fmt.Errorf("undefined gate %q", name)
	}

	params, err := c.expressions(ctx.ExpressionList())
	if err != nil {
		return nil, err
	}

	if len(params) != sym.params {
		return nil, fmt.Errorf("%s expects %d parameters, got %d", name, sym.params, len(params))
	}

	operands, err := c.operands(ctx.GateOperandList())
	if err != nil {
		return nil, err
	}

	controls, known := int64(0), true
	var modifiers []ir.GateModifier
	for _, modifier := range ctx.AllGateModifier() {
		switch {
		case modifier.POW() != nil:
			arg, err := c.expr(modifier.Expression())
			if err != nil {
				return nil, err
			}

			modifiers = append(modifiers, ir.GateModifier{
				Kind:     ir.Pow,
				Argument: arg,
			})
		case modifier.CTRL() != nil || modifier.NEGCTRL() != nil:
			kind := ir.Ctrl
			if modifier.NEGCTRL() != nil {
				kind = ir.NegCtrl
			}

			var arg ir.Expr = &ir.Literal{Value: int64(1)}
			if modifier.Expression() != nil {
				x, err := c.expr(modifier.Expression())
				if err != nil {
					return nil, err
				}

				arg = x
			}

			if literal, ok := arg.(*ir.Literal); ok {
				count, ok := literal.Value.(int64)
				if !ok || count < 1 || count > int64(len(operands))-controls {
					return nil, fmt.Errorf("invalid control count for %q", name)
				}

				controls += count
			} else {
				known = false
			}

			modifiers = append(modifiers, ir.GateModifier{
				Kind:     kind,
				Argument: arg,
			})
		case modifier.INV() != nil:
			modifiers = append(modifiers, ir.GateModifier{
				Kind: ir.Inv,
			})
		default:
			return nil, fmt.Errorf("unknown gate modifier for %q", name)
		}
	}

	if known && int64(len(operands)) != int64(sym.qubits)+controls {
		return nil, fmt.Errorf("%s expects %d operands, got %d", name, int64(sym.qubits)+controls, len(operands))
	}

	var duration ir.Expr
	if ctx.Designator() != nil {
		duration, err = c.expr(ctx.Designator().Expression())
		if err != nil {
			return nil, err
		}
	}

	return &ir.GateCall{
		Name:      name,
		Params:    params,
		Operands:  operands,
		Modifiers: modifiers,
		Duration:  duration,
	}, err
}

func (c *compiler) operands(ctx parser.IGateOperandListContext) ([]ir.Expr, error) {
	var operands []ir.Expr
	if ctx == nil {
		return operands, nil
	}

	for _, operand := range ctx.AllGateOperand() {
		expr, err := c.operand(operand)
		if err != nil {
			return nil, err
		}

		operands = append(operands, expr)
	}

	return operands, nil
}

func (c *compiler) hardwareQubit(text string) (ir.Expr, error) {
	if c.inGate || c.inFunction {
		return nil, fmt.Errorf("physical qubit %s cannot be referenced inside a gate or subroutine definition", text)
	}

	index, err := strconv.ParseInt(text[1:], 10, 64)
	if err != nil {
		return nil, err
	}

	return &ir.HardwareQubit{Index: index}, nil
}

func (c *compiler) operand(ctx parser.IGateOperandContext) (ir.Expr, error) {
	if ctx.HardwareQubit() != nil {
		return c.hardwareQubit(ctx.HardwareQubit().GetText())
	}

	name := ctx.IndexedIdentifier().Identifier().GetText()
	sym, ok := c.env.get(name)
	if !ok || sym.kind != "qubit" {
		return nil, fmt.Errorf("undefined quantum operand %q", name)
	}

	return c.indexed(ctx.IndexedIdentifier())
}

func (c *compiler) aliasable(expr ir.Expr) bool {
	switch expr := expr.(type) {
	case *ir.Identifier:
		sym, ok := c.env.get(expr.Name)
		return ok && sym.kind == "qubit"
	case *ir.IndexExpr:
		return c.aliasable(expr.Value)
	case *ir.ConcatExpr:
		for _, value := range expr.Values {
			if !c.aliasable(value) {
				return false
			}
		}

		return true
	default:
		return false
	}
}
