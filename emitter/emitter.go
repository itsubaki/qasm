// Package emitter writes circuit IR as OpenQASM 3 source.
package emitter

import (
	"fmt"
	"strings"
	"sync"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/formatter"
	"github.com/itsubaki/qasm/ir"
)

// Emit returns formatted source for a structured or lowered circuit.
// File includes are expanded. Lowered wires are identified by position, since
// their original labels may be missing or shared by multiple wires.
func Emit(circuit *ir.Circuit) (string, error) {
	if err := ir.Validate(circuit); err != nil {
		return "", fmt.Errorf("emitter input: %w", err)
	}

	version := circuit.Version
	if version == "" {
		version = "3.0"
	}

	var source strings.Builder
	fmt.Fprintf(&source, "OPENQASM %s;\n", version)
	e := &emitter{
		gates: make(map[string]string),
	}

	if n := len(circuit.Qubits); n > 0 {
		fmt.Fprintf(&e.body, "qubit[%d] q;\n", n)
	}

	if n := len(circuit.Clbits); n > 0 {
		fmt.Fprintf(&e.body, "bit[%d] c;\n", n)
	}

	ops, err := e.program(circuit.Ops)
	if err != nil {
		return "", err
	}

	if err := e.ops(ops); err != nil {
		return "", err
	}

	if e.standard {
		source.WriteString(standardInclude + "\n")
	}

	source.WriteString(e.definitions.String())
	source.WriteString(e.body.String())
	return formatter.Format(source.String())
}

const standardInclude = `include "stdgates.inc";`

var standardLibrary = sync.OnceValues(func() (*ir.Circuit, error) {
	return compiler.Compile(standardInclude, compiler.WithFileIncludes(false))
})

type emitter struct {
	body, definitions strings.Builder
	gates             map[string]string
	standard          bool
}

// Replace only a complete match. User definitions may share standard
// gate names while having different bodies or global phases.
func (e *emitter) program(ops []ir.Op) ([]ir.Op, error) {
	if len(ops) == 0 {
		return ops, nil
	}

	if _, ok := ops[0].(*ir.GateDefinition); !ok {
		return ops, nil
	}

	std, err := standardLibrary()
	if err != nil {
		return nil, err
	}

	if n := len(std.Ops); len(ops) >= n && ir.Equal(std, &ir.Circuit{Ops: ops[:n]}) {
		e.standard = true
		return ops[n:], nil
	}

	return ops, nil
}

func params(s string) string {
	if s == "" {
		return ""
	}

	return "(" + s + ")"
}

func (e *emitter) block(header string, body []ir.Op) error {
	fmt.Fprintln(&e.body, header, "{")
	if err := e.ops(body); err != nil {
		return err
	}

	e.body.WriteString("}\n")
	return nil
}

func (e *emitter) ops(ops []ir.Op) error {
	for _, op := range ops {
		if err := e.op(op); err != nil {
			return err
		}
	}

	return nil
}

func (e *emitter) op(op ir.Op) error {
	w := &e.body
	switch v := op.(type) {
	case *ir.Declaration:
		switch {
		case v.Constant:
			w.WriteString("const ")
		case v.Input:
			w.WriteString("input ")
		case v.Output:
			w.WriteString("output ")
		}

		fmt.Fprint(w, typeName(v.Type), " ", v.Name)
		if v.Value != nil {
			fmt.Fprint(w, " = ", expression(v.Value))
		}
	case *ir.Alias:
		fmt.Fprint(w, "let ", v.Name, " = ", expression(v.Value))
	case *ir.GateCall:
		for _, mod := range v.Modifiers {
			fmt.Fprint(w, mod.Kind, params(expression(mod.Argument)), " @ ")
		}

		fmt.Fprint(w, v.Name, params(expressions(v.Params)), designator(v.Duration), " ", expressions(v.Operands))
	case *ir.GateDefinition:
		return e.block("gate "+v.Name+params(strings.Join(v.Params, ", "))+" "+strings.Join(v.Qubits, ", "), v.Body)
	case *ir.FunctionDefinition:
		args := make([]string, len(v.Params))
		for i, p := range v.Params {
			args[i] = typeName(p.Type) + " " + p.Name
			if p.Type.Kind == "array" {
				if p.Type.ReadOnly {
					args[i] = "readonly " + args[i]
				} else {
					args[i] = "mutable " + args[i]
				}
			}
		}

		header := "def " + v.Name + "(" + strings.Join(args, ", ") + ")"
		if v.ReturnType != nil {
			header += " -> " + typeName(*v.ReturnType)
		}

		return e.block(header, v.Body)
	case *ir.Assignment:
		fmt.Fprint(w, expression(v.Target), " ", v.Operator, " ", expression(v.Value))
	case *ir.ExpressionStatement:
		w.WriteString(expression(v.Expression))
	case *ir.Block:
		return e.block("", v.Body)
	case *ir.If:
		if err := e.block("if ("+expression(v.Condition)+")", v.Then); err != nil {
			return err
		}

		if v.Else != nil {
			return e.block("else", v.Else)
		}

		return nil
	case *ir.While:
		return e.block("while ("+expression(v.Condition)+")", v.Body)
	case *ir.For:
		iter := expression(v.Iterable)
		if _, ok := v.Iterable.(*ir.RangeExpr); ok {
			iter = "[" + iter + "]"
		}

		return e.block("for "+typeName(v.Type)+" "+v.Variable+" in "+iter, v.Body)
	case *ir.Switch:
		fmt.Fprintln(w, "switch ("+expression(v.Value)+") {")
		for _, c := range v.Cases {
			header := "case " + expressions(c.Values)
			if c.Default {
				header = "default"
			}
			if err := e.block(header, c.Body); err != nil {
				return err
			}
		}

		w.WriteString("}\n")
		return nil
	case *ir.Return:
		fmt.Fprint(w, "return ", expression(v.Value))
	case *ir.Break:
		w.WriteString("break")
	case *ir.Continue:
		w.WriteString("continue")
	case *ir.End:
		w.WriteString("end")
	case *ir.Gate:
		call, err := e.gate(v, "q[%d]")
		if err != nil {
			return err
		}

		w.WriteString(call)
	case *ir.Measurement:
		for i, q := range v.Qubits {
			if len(v.Clbits) != 0 {
				fmt.Fprintf(w, "c[%d] = ", v.Clbits[i])
			}
			fmt.Fprintf(w, "measure q[%d];\n", q)
		}

		return nil
	case *ir.Reset:
		if v.Operand == nil {
			for _, q := range v.Qubits {
				fmt.Fprintf(w, "reset q[%d];\n", q)
			}

			return nil
		}

		fmt.Fprint(w, "reset ", expression(v.Operand))
	case *ir.Barrier:
		fmt.Fprint(w, "barrier ", operands(v.Operands, v.Qubits, "q[%d]"))
	case *ir.Nop:
		fmt.Fprint(w, "nop ", operands(v.Operands, v.Qubits, "q[%d]"))
	default:
		return fmt.Errorf("cannot emit %T", op)
	}

	w.WriteString(";\n")
	return nil
}
