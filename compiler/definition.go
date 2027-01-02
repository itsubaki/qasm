package compiler

import (
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
)

// Definitions can refer to global constants and callable symbols, but
// mutable values and virtual qubits must be supplied as arguments.
func (c *compiler) definitionScope() *scope {
	captured := newScope(nil)
	for name, sym := range c.env.symbols {
		if sym.kind == "gate" || sym.kind == "function" || sym.kind == "constant" {
			captured.symbols[name] = sym
		}
	}

	return newScope(captured)
}

func (c *compiler) gateDefinition(ctx *parser.GateStatementContext) (ir.Op, error) {
	enclosed := c.enclosed()
	enclosed.env = c.definitionScope()
	enclosed.inGate = true
	enclosed.inFunction = false
	enclosed.inLoop = false

	var params []string
	if ctx.GetParams() != nil {
		for _, id := range ctx.GetParams().AllIdentifier() {
			if err := enclosed.env.declare(id.GetText(), symbol{
				kind: "parameter",
			}); err != nil {
				return nil, err
			}

			params = append(params, id.GetText())
		}
	}

	var qubits []string
	for _, id := range ctx.GetQubits().AllIdentifier() {
		if err := enclosed.env.declare(id.GetText(), symbol{
			kind: "qubit",
		}); err != nil {
			return nil, err
		}

		qubits = append(qubits, id.GetText())
	}

	body, err := enclosed.statements(ctx.Scope().AllStatementOrScope())
	if err != nil {
		return nil, err
	}

	op := &ir.GateDefinition{
		Name:   ctx.Identifier().GetText(),
		Params: params,
		Qubits: qubits,
		Body:   body,
	}

	if err := c.env.declare(op.Name, symbol{
		kind:   "gate",
		params: len(op.Params),
		qubits: len(op.Qubits),
	}); err != nil {
		return nil, err
	}

	return op, nil
}

func (c *compiler) functionDefinition(ctx *parser.DefStatementContext) (ir.Op, error) {
	var params []parser.IArgumentDefinitionContext
	if ctx.ArgumentDefinitionList() != nil {
		params = ctx.ArgumentDefinitionList().AllArgumentDefinition()
	}

	enclosed := c.enclosed()
	enclosed.env = c.definitionScope()
	enclosed.inFunction = true
	enclosed.inGate = false
	enclosed.inLoop = false

	var opParams []ir.Parameter
	for _, param := range params {
		typ, err := enclosed.parameterType(param)
		if err != nil {
			return nil, err
		}

		kind := "value"
		if typ.Kind == "qubit" || typ.Kind == "bit" {
			kind = typ.Kind
		}

		if typ.ReadOnly {
			kind = "constant"
		}

		if err := enclosed.env.declare(param.Identifier().GetText(), symbol{
			kind: kind,
		}); err != nil {
			return nil, err
		}

		opParams = append(opParams, ir.Parameter{
			Name: param.Identifier().GetText(),
			Type: typ,
		})
	}

	var returnType *ir.Type
	if ctx.ReturnSignature() != nil {
		typ, err := enclosed.typ(ctx.ReturnSignature().ScalarType())
		if err != nil {
			return nil, err
		}

		returnType = &typ
	}

	body, err := enclosed.statements(ctx.Scope().AllStatementOrScope())
	if err != nil {
		return nil, err
	}

	return &ir.FunctionDefinition{
		Name:       ctx.Identifier().GetText(),
		Params:     opParams,
		Body:       body,
		ReturnType: returnType,
	}, nil
}

func (c *compiler) declareFunction(ctx *parser.DefStatementContext) error {
	var params int
	if ctx.ArgumentDefinitionList() != nil {
		params = len(ctx.ArgumentDefinitionList().AllArgumentDefinition())
	}

	return c.env.declare(ctx.Identifier().GetText(), symbol{
		kind:   "function",
		params: params,
	})
}
