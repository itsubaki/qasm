package compiler_test

import (
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
)

func TestCompile_standardGates(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{
			name: "without include",
			text: `OPENQASM 3; qubit q; U(0,0,0) q;`,
			want: 0,
		},
		{
			name: "standard library with modified gates",

			text: `
				OPENQASM 3;
				include "stdgates.inc";
				qubit[3] q;
				ctrl @ h q[0], q[1];
				pow(0.5) @ negctrl @ swap q[0], q[1], q[2];
			`,

			want: 32,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		var definitions int
		for _, op := range circuit.Ops {
			if _, ok := op.(*ir.GateDefinition); ok {
				definitions++
			}
		}

		if definitions != c.want {
			t.Errorf("%s: got=%d standard gates, want=%d", c.name, definitions, c.want)
		}
	}
}
