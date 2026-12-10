// Package compiler translates a subset of OpenQASM 3.0 and 3.1 into structured
// circuit IR. Expressions, control flow, register broadcasting, and gate
// definitions are preserved for later optimization or execution; compilation
// does not evaluate the program.
package compiler

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
	xparser "github.com/itsubaki/qasm/parser"
)

var ErrNotSupported = errors.New("not supported by circuit compiler")

var functions = map[string]int{
	"sin":     1,
	"cos":     1,
	"tan":     1,
	"arcsin":  1,
	"arccos":  1,
	"arctan":  1,
	"ceiling": 1,
	"floor":   1,
	"sqrt":    1,
	"exp":     1,
	"log":     1,
	"mod":     2,
}

type symbol struct {
	kind       string
	params     int
	qubits     int
	definition *parser.DefStatementContext
}

type scope struct {
	outer   *scope
	symbols map[string]symbol
}

type compiler struct {
	env        *scope
	dir        string
	includes   map[string]bool
	inGate     bool
	inFunction bool
	inLoop     bool
}

// Compile parses source and builds IR. Version declarations may specify 3,
// 3.0, or 3.1, or be omitted. Relative includes use the current directory;
// CompileFile additionally supports source-relative include paths.
func Compile(text string) (*ir.Circuit, error) {
	return compile(text, ".", "")
}

// CompileFile resolves includes relative to the source file, falling back to
// the current directory for existing project-relative include paths.
func CompileFile(path string) (*ir.Circuit, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	symlinks, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, err
	}

	text, err := os.ReadFile(symlinks)
	if err != nil {
		return nil, err
	}

	return compile(string(text), filepath.Dir(symlinks), symlinks)
}

func compile(text, dir, path string) (*ir.Circuit, error) {
	program, err := xparser.Parse(text)
	if err != nil {
		return nil, err
	}

	var version string
	if program.Version() != nil {
		version = program.Version().VersionSpecifier().GetText()
		if version != "3" && version != "3.0" && version != "3.1" {
			return nil, fmt.Errorf("OpenQASM version %q: %w", version, ErrNotSupported)
		}
	}

	c := &compiler{
		env:      newScope(nil),
		dir:      dir,
		includes: make(map[string]bool),
	}

	c.env.symbols["U"] = symbol{
		kind:   "gate",
		params: 3,
		qubits: 1,
	}

	c.env.symbols["gphase"] = symbol{
		kind:   "gate",
		params: 1,
	}

	for _, name := range []string{
		"pi",
		"π",
		"tau",
		"τ",
		"euler",
		"ℇ",
	} {
		c.env.symbols[name] = symbol{
			kind: "constant",
		}
	}

	for name, arity := range functions {
		c.env.symbols[name] = symbol{
			kind:   "function",
			params: arity,
		}
	}

	if path != "" {
		c.includes[path] = true
	}

	ops, err := c.statements(program.AllStatementOrScope())
	if err != nil {
		return nil, err
	}

	circuit := &ir.Circuit{
		Version: version,
		Ops:     ops,
	}

	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	return circuit, nil
}

func newScope(outer *scope) *scope {
	return &scope{
		outer:   outer,
		symbols: make(map[string]symbol),
	}
}

func (s *scope) get(name string) (symbol, bool) {
	if sym, ok := s.symbols[name]; ok {
		return sym, true
	}

	if s.outer != nil {
		return s.outer.get(name)
	}

	return symbol{}, false
}

func (s *scope) declare(name string, sym symbol) error {
	if _, ok := s.symbols[name]; ok {
		return fmt.Errorf("%q redeclared", name)
	}

	s.symbols[name] = sym
	return nil
}

func (c *compiler) enclosed() *compiler {
	enclosed := *c
	enclosed.env = newScope(c.env)
	return &enclosed
}

func (c *compiler) statements(statements []parser.IStatementOrScopeContext) ([]ir.Op, error) {
	// Function bodies may call functions defined later in the same scope.
	for _, s := range statements {
		if s.Statement() == nil || s.Statement().DefStatement() == nil {
			continue
		}

		ctx := s.Statement().DefStatement().(*parser.DefStatementContext)
		if err := c.declareFunction(ctx); err != nil {
			return nil, fmt.Errorf("line %d:%d: %w", ctx.GetStart().GetLine(), ctx.GetStart().GetColumn(), err)
		}
	}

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
	enclosed := c.enclosed()
	if ctx.Scope() != nil {
		return enclosed.statements(ctx.Scope().AllStatementOrScope())
	}

	return enclosed.statement(ctx)
}

func (c *compiler) statement(ctx parser.IStatementOrScopeContext) ([]ir.Op, error) {
	if ctx.Scope() != nil {
		body, err := c.enclosed().statements(ctx.Scope().AllStatementOrScope())
		if err != nil {
			return nil, err
		}

		return []ir.Op{&ir.Block{Body: body}}, nil
	}

	s := ctx.Statement()
	if len(s.AllAnnotation()) > 0 {
		return nil, fmt.Errorf("annotations: %w", ErrNotSupported)
	}

	if c.inGate && s.GateCallStatement() == nil && s.BarrierStatement() == nil && s.ForStatement() == nil {
		return nil, fmt.Errorf("non-unitary gate statement %q", s.GetText())
	}

	for _, child := range s.GetChildren() {
		switch ctx := child.(type) {
		case *parser.IncludeStatementContext:
			return c.include(ctx)
		case *parser.GateStatementContext:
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

			if !c.quantum(value) {
				return nil, fmt.Errorf("alias must refer to quantum operands")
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

func (c *compiler) include(ctx *parser.IncludeStatementContext) ([]ir.Op, error) {
	name, err := strconv.Unquote(ctx.StringLiteral().GetText())
	if err != nil {
		return nil, err
	}

	text, path, err := func(dir, name string) ([]byte, string, error) {
		path := name
		if !filepath.IsAbs(name) {
			path = filepath.Join(dir, name)
		}

		text, err := os.ReadFile(path)
		if err != nil && path != name {
			text, err := os.ReadFile(name)
			return text, name, err
		}

		return text, path, err
	}(c.dir, name)
	if errors.Is(err, os.ErrNotExist) && name == "stdgates.inc" {
		program, err := xparser.Parse(standardGates)
		if err != nil {
			return nil, err
		}

		return c.statements(program.AllStatementOrScope())
	}

	if err != nil {
		return nil, fmt.Errorf("include %q: %w", name, err)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	symlinks, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, err
	}

	if c.includes[symlinks] {
		return nil, fmt.Errorf("cyclic include %q", name)
	}

	c.includes[symlinks] = true
	defer delete(c.includes, symlinks)

	program, err := xparser.Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("include %q: %w", name, err)
	}

	if program.Version() != nil {
		return nil, fmt.Errorf("include %q contains a version declaration", name)
	}

	included := *c
	included.dir = filepath.Dir(symlinks)
	return included.statements(program.AllStatementOrScope())
}

func (c *compiler) declaration(op *ir.Declaration, initializer parser.IDeclarationExpressionContext) (ir.Op, error) {
	if initializer != nil {
		value, err := c.expr(initializer)
		if err != nil {
			return nil, err
		}

		op.Value = value
	}

	kind := "value"
	if op.Constant || op.Input {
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
		if ctx.MeasureExpression() != nil {
			if ctx.GetOp().GetText() != "=" {
				return nil, fmt.Errorf("measurement requires plain assignment")
			}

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
	if err := enclosed.env.declare(name, symbol{kind: "constant"}); err != nil {
		return nil, err
	}

	body, err := enclosed.body(ctx.GetBody())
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

	op := &ir.Switch{Value: value}
	for _, item := range ctx.AllSwitchCaseItem() {
		values, err := c.expressions(item.ExpressionList())
		if err != nil {
			return nil, err
		}

		body, err := c.enclosed().statements(item.Scope().AllStatementOrScope())
		if err != nil {
			return nil, err
		}

		op.Cases = append(op.Cases, ir.SwitchCase{
			Values:  values,
			Default: item.DEFAULT() != nil,
			Body:    body,
		})
	}

	return op, nil
}

// gateScope excludes mutable globals and registers while retaining visible gate
// definitions, math functions, and constants for lexical name checking.
func (c *compiler) gateScope() *scope {
	captured := newScope(nil)
	seen := make(map[string]bool)
	for current := c.env; current != nil; current = current.outer {
		for name, sym := range current.symbols {
			if seen[name] {
				continue
			}

			seen[name] = true
			if sym.kind == "gate" || sym.kind == "function" || sym.kind == "constant" {
				captured.symbols[name] = sym
			}
		}
	}

	return captured
}

func (c *compiler) gateDefinition(ctx *parser.GateStatementContext) (ir.Op, error) {
	enclosed := c.enclosed()
	enclosed.env = newScope(c.gateScope())
	enclosed.inGate = true
	enclosed.inFunction = false
	enclosed.inLoop = false

	var params []string
	if ctx.GetParams() != nil {
		for _, id := range ctx.GetParams().AllIdentifier() {
			if err := enclosed.env.declare(id.GetText(), symbol{kind: "parameter"}); err != nil {
				return nil, err
			}

			params = append(params, id.GetText())
		}
	}

	var qubits []string
	for _, id := range ctx.GetQubits().AllIdentifier() {
		if err := enclosed.env.declare(id.GetText(), symbol{kind: "qubit"}); err != nil {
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

	if err := c.declareFunction(ctx); err != nil {
		return nil, err
	}

	enclosed := c.enclosed()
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

		if err := enclosed.env.declare(param.Identifier().GetText(), symbol{kind: kind}); err != nil {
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
		mod := ir.GateModifier{Kind: ir.Inv}
		switch {
		case modifier.POW() != nil:
			mod.Kind = ir.Pow
			mod.Argument, err = c.expr(modifier.Expression())
		case modifier.CTRL() != nil || modifier.NEGCTRL() != nil:
			mod.Kind = ir.Ctrl
			if modifier.NEGCTRL() != nil {
				mod.Kind = ir.NegCtrl
			}

			mod.Argument = &ir.Literal{Value: int64(1)}
			if modifier.Expression() != nil {
				mod.Argument, err = c.expr(modifier.Expression())
			}

			if literal, ok := mod.Argument.(*ir.Literal); ok {
				count, ok := literal.Value.(int64)
				if !ok || count < 1 || count > int64(len(operands))-controls {
					return nil, fmt.Errorf("invalid control count for %q", name)
				}

				controls += count
			} else {
				known = false
			}
		}

		if err != nil {
			return nil, err
		}

		modifiers = append(modifiers, mod)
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

func (c *compiler) operand(ctx parser.IGateOperandContext) (ir.Expr, error) {
	if ctx.HardwareQubit() != nil {
		index, err := strconv.ParseInt(ctx.HardwareQubit().GetText()[1:], 10, 64)
		return &ir.HardwareQubit{Index: index}, err
	}

	name := ctx.IndexedIdentifier().Identifier().GetText()
	sym, ok := c.env.get(name)
	if !ok || sym.kind != "qubit" {
		return nil, fmt.Errorf("undefined quantum operand %q", name)
	}

	if c.inGate && len(ctx.IndexedIdentifier().AllIndexOperator()) > 0 {
		return nil, fmt.Errorf("cannot index gate operand %q", name)
	}

	return c.indexed(ctx.IndexedIdentifier())
}

func (c *compiler) quantum(expr ir.Expr) bool {
	switch expr := expr.(type) {
	case *ir.Identifier:
		sym, ok := c.env.get(expr.Name)
		return ok && sym.kind == "qubit"
	case *ir.HardwareQubit:
		return true
	case *ir.IndexExpr:
		return c.quantum(expr.Value)
	case *ir.ConcatExpr:
		for _, value := range expr.Values {
			if !c.quantum(value) {
				return false
			}
		}

		return true
	default:
		return false
	}
}

func (c *compiler) declareFunction(ctx *parser.DefStatementContext) error {
	name := ctx.Identifier().GetText()
	if sym, ok := c.env.symbols[name]; ok {
		if sym.definition == ctx {
			return nil
		}

		return fmt.Errorf("%q redeclared", name)
	}

	var params int
	if ctx.ArgumentDefinitionList() != nil {
		params = len(ctx.ArgumentDefinitionList().AllArgumentDefinition())
	}

	return c.env.declare(name, symbol{
		kind:       "function",
		params:     params,
		definition: ctx,
	})
}

func (c *compiler) expr(tree antlr.ParseTree) (ir.Expr, error) {
	switch ctx := tree.(type) {
	case *parser.LiteralExpressionContext:
		if ctx.Identifier() != nil {
			name := ctx.Identifier().GetText()
			sym, ok := c.env.get(name)
			if !ok || sym.kind == "gate" || sym.kind == "function" {
				return nil, fmt.Errorf("undefined value %q", name)
			}

			return &ir.Identifier{Name: name}, nil
		}

		text := strings.ReplaceAll(ctx.GetText(), "_", "")
		var value any
		var err error
		var kind string
		switch {
		case ctx.DecimalIntegerLiteral() != nil:
			value, err = strconv.ParseInt(text, 10, 64)
		case ctx.BinaryIntegerLiteral() != nil:
			value, err = strconv.ParseInt(text[2:], 2, 64)
		case ctx.OctalIntegerLiteral() != nil:
			value, err = strconv.ParseInt(text[2:], 8, 64)
		case ctx.HexIntegerLiteral() != nil:
			value, err = strconv.ParseInt(text[2:], 16, 64)
		case ctx.FloatLiteral() != nil:
			value, err = strconv.ParseFloat(text, 64)
		case ctx.BooleanLiteral() != nil:
			value, err = strconv.ParseBool(text)
		case ctx.BitstringLiteral() != nil:
			kind = "bitstring"
			value, err = strconv.Unquote(text)
		case ctx.TimingLiteral() != nil:
			kind, value = "duration", text
		case ctx.ImaginaryLiteral() != nil:
			kind, value = "imaginary", text
		case ctx.HardwareQubit() != nil:
			index, err := strconv.ParseInt(text[1:], 10, 64)
			return &ir.HardwareQubit{Index: index}, err
		default:
			return nil, fmt.Errorf("literal %q: %w", ctx.GetText(), ErrNotSupported)
		}

		return &ir.Literal{
			Kind:  kind,
			Value: value,
		}, err
	case *parser.ParenthesisExpressionContext:
		return c.expr(ctx.Expression())
	case *parser.UnaryExpressionContext:
		value, err := c.expr(ctx.Expression())
		return &ir.UnaryExpr{
			Operator: ctx.GetOp().GetText(),
			Value:    value,
		}, err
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

		indices, err := c.indices(ctx.IndexOperator())
		return &ir.IndexExpr{
			Value:   value,
			Indices: indices,
		}, err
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

		if len(args) != sym.params {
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
		return &ir.CastExpr{
			Type:  typ,
			Value: value,
		}, err
	case *parser.MeasureExpressionContext:
		operand, err := c.operand(ctx.GateOperand())
		return &ir.MeasureExpr{Operand: operand}, err
	case *parser.DeclarationExpressionContext:
		switch {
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

		return &ir.ConcatExpr{Values: values}, nil
	default:
		if tree == nil {
			return nil, fmt.Errorf("missing expression")
		}

		return nil, fmt.Errorf("expression %q: %w", tree.GetText(), ErrNotSupported)
	}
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

	var value ir.Expr = &ir.Identifier{Name: name}
	for _, index := range ctx.AllIndexOperator() {
		indices, err := c.indices(index)
		if err != nil {
			return nil, err
		}

		value = &ir.IndexExpr{
			Value:   value,
			Indices: indices,
		}
	}

	return value, nil
}

func (c *compiler) typ(tree antlr.ParseTree) (ir.Type, error) {
	var typ ir.Type
	var designator parser.IDesignatorContext
	switch ctx := tree.(type) {
	case parser.IQubitTypeContext:
		typ.Kind = "qubit"
		designator = ctx.Designator()
	case parser.IScalarTypeContext:
		typ.Kind = ctx.GetChild(0).(antlr.TerminalNode).GetText()
		designator = ctx.Designator()
		if ctx.ScalarType() != nil {
			element, err := c.typ(ctx.ScalarType())
			if err != nil {
				return ir.Type{}, err
			}

			typ.Element = &element
		}
	case parser.IArrayTypeContext:
		typ.Kind = "array"
		element, err := c.typ(ctx.ScalarType())
		if err != nil {
			return ir.Type{}, err
		}

		typ.Element = &element
		typ.Dimensions, err = c.expressions(ctx.ExpressionList())
		if err != nil {
			return ir.Type{}, err
		}
	case parser.IArrayReferenceTypeContext:
		typ.Kind = "array"
		typ.ReadOnly = ctx.READONLY() != nil
		element, err := c.typ(ctx.ScalarType())
		if err != nil {
			return ir.Type{}, err
		}

		typ.Element = &element
		if ctx.Expression() != nil {
			typ.Rank, err = c.expr(ctx.Expression())
		} else {
			typ.Dimensions, err = c.expressions(ctx.ExpressionList())
		}

		if err != nil {
			return ir.Type{}, err
		}
	default:
		return ir.Type{}, fmt.Errorf("unsupported type")
	}

	if designator != nil {
		size, err := c.expr(designator.Expression())
		if err != nil {
			return ir.Type{}, err
		}

		typ.Size = size
	}

	return typ, nil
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
