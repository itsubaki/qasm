package emitter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/itsubaki/qasm/ir"
)

func operands(exprs []ir.Expr, ids []ir.Qubit, format string) string {
	if len(exprs) != 0 {
		return expressions(exprs)
	}
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = fmt.Sprintf(format, id)
	}
	return strings.Join(names, ", ")
}

func (e *emitter) gate(g *ir.Gate, format string) (string, error) {
	var call strings.Builder
	for _, m := range g.Modifiers {
		call.WriteString(string(m.Kind))
		switch m.Kind {
		case ir.Ctrl, ir.NegCtrl:
			call.WriteString(params(strconv.Itoa(m.Count)))
		case ir.Pow:
			call.WriteString(params(number(m.Power)))
		}

		call.WriteString(" @ ")
	}

	var name string
	var err error
	if g.Body == nil {
		name, err = e.primitive(g)
	} else {
		name, err = e.define(g)
	}

	if err != nil {
		return "", err
	}

	return call.String() + name + " " + operands(nil, g.Qubits, format), nil
}

func (e *emitter) primitive(g *ir.Gate) (string, error) {
	name := g.Name
	if name == "i" {
		name = "id"
	}

	args := make([]string, len(g.Params))
	for i, n := range g.Params {
		args[i] = number(n)
	}

	call := name + params(strings.Join(args, ", "))
	if name == "U" || name == "gphase" {
		return call, nil
	}

	std, err := standardLibrary()
	if err != nil {
		return "", err
	}

	for _, op := range std.Ops {
		if def, ok := op.(*ir.GateDefinition); ok && def.Name == name {
			e.standard = true
			return call, nil
		}
	}

	return "", fmt.Errorf("unknown primitive gate %q", name)
}

// Lowering specializes each body with concrete parameters. Keep modifiers
// on the entire call (especially pow), and use local target IDs in the body.
func (e *emitter) define(g *ir.Gate) (string, error) {
	targets, err := g.Targets()
	if err != nil {
		return "", err
	}

	if len(targets) == 0 {
		return "", fmt.Errorf("cannot emit composite gate %q without targets", g.Name)
	}

	args := make([]string, len(targets))
	for i := range args {
		args[i] = fmt.Sprintf("a%d", i)
	}

	var body strings.Builder
	fmt.Fprintln(&body, strings.Join(args, ", "), "{")
	for _, op := range g.Body {
		switch child := op.(type) {
		case *ir.Gate:
			call, err := e.gate(child, "a%d")
			if err != nil {
				return "", err
			}
			body.WriteString(call)
		case *ir.Barrier:
			fmt.Fprint(&body, "barrier ", operands(child.Operands, child.Qubits, "a%d"))
		case *ir.Nop:
			fmt.Fprint(&body, "nop ", operands(child.Operands, child.Qubits, "a%d"))
		}

		body.WriteString(";\n")
	}

	body.WriteString("}\n")

	key := g.Name + " " + body.String()
	if name, ok := e.gates[key]; ok {
		return name, nil
	}

	name := fmt.Sprintf("gate%d_%s", len(e.gates), g.Name)
	e.gates[key] = name
	fmt.Fprint(&e.definitions, "gate ", name, " ", body.String())
	return name, nil
}
