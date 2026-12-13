package lowering_test

import (
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
)

func TestLower_gates(t *testing.T) {
	cases := []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "broadcast",
			text: `include "stdgates.inc"; qubit[3] q; qubit c;
			x c; h q; ctrl @ rz(pi/3) c, q;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "gate local indices and phase",
			text: `include "stdgates.inc";
			gate pair(a) p, q { h q; cx q, p; gphase(a); }
			qubit[4] q; x q[3]; negctrl @ inv @ pair(pi/7) q[0], q[3], q[2];
			pow(0.5) @ ctrl @ pair(pi/9) q[3], q[1], q[2];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "modifier order",
			text: `include "stdgates.inc"; qubit[3] q; h q;
			pow(0.5) @ negctrl @ inv @ rx(pi/3) q[2], q[0];
			inv @ ctrl @ pow(-2) @ rz(pi/5) q[0], q[1];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "gate loop and empty body",
			text: `include "stdgates.inc";
			gate empty p { }
			gate repeated(a) p { for int i in [0:2] { rx(a) p; barrier p; } }
			qubit[2] q; repeated(pi/8) q; ctrl @ empty q[1], q[0];`,
		}),
	}

	for _, c := range cases {
		assertEquivalent(t, c)
	}
}

func TestLower_gateBody(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		want     []ir.Qubit
		wantBody [][]ir.Qubit
	}{
		{
			name: "localTargetIndices",
			text: `include "stdgates.inc";
				gate g(a) p, q { rx(a) q; cx q, p; }
				qubit[4] q; ctrl @ g(pi/3) q[3], q[2], q[0];`,
			want: []ir.Qubit{3, 2, 0},
			wantBody: [][]ir.Qubit{
				{1},
				{1, 0},
			},
		},
	}

	for _, c := range cases {
		circuit := compile(t, c.name, c.text)
		if circuit == nil {
			continue
		}

		resolved, err := lowering.Lower(circuit)
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		if len(resolved.Ops) != 1 {
			t.Errorf("%s: got=%d operations, want=1", c.name, len(resolved.Ops))
			continue
		}

		gate, ok := resolved.Ops[0].(*ir.Gate)
		if !ok {
			t.Errorf("%s: got=%T, want=*ir.Gate", c.name, resolved.Ops[0])
			continue
		}

		if !reflect.DeepEqual(gate.Qubits, c.want) {
			t.Errorf("%s: qubits=%v, want=%v", c.name, gate.Qubits, c.want)
		}

		if len(gate.Body) != len(c.wantBody) {
			t.Errorf("%s: body length=%d, want=%d", c.name, len(gate.Body), len(c.wantBody))
			continue
		}

		for i, op := range gate.Body {
			if got := op.QubitIDs(); !reflect.DeepEqual(got, c.wantBody[i]) {
				t.Errorf("%s: body[%d] qubits=%v, want=%v", c.name, i, got, c.wantBody[i])
			}
		}
	}
}
