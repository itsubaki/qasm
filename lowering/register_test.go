package lowering_test

import (
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
)

func TestLower_registers(t *testing.T) {
	cases := []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "slices and aliases",
			text: `include "stdgates.inc"; qubit[4] q;
			let a = q[3:-1:1] ++ q[0]; x a[{0, 2}]; h q[:];
			cx q[0:1], q[2:3]; barrier a;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "measurement and reset",
			text: `include "stdgates.inc"; qubit[2] q;
			x q[0]; h q[1]; bit[2] m = measure q; reset q;
			h q[0]; m[{1, 0}] = measure q; measure q[1];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "measurement evaluation order",
			text: `int index = 0;
			def next() -> int { int n = index; index += 1; return n; }
			qubit[2] q; bit[2] m; U(pi,0,pi) q[1];
			m[next()] = measure q[next()];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "phase before allocation",
			text: `gphase(pi/7); qubit a;
			U(pi/2,0,pi) a; gphase(pi/9); qubit b; U(pi,0,pi) b;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "zero classical initializers",
			text: `qubit[2] q; bit[2] m = "00"; bit n = 0;
			m = measure q; n = measure q[0];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "empty registers",
			text: `qubit[0] q; bit[0] c; U(0, 0, 0) q; c = measure q; reset q;`,
		}),
	}

	for _, c := range cases {
		assertEquivalent(t, c)
	}
}

func TestLower_barrierAllocation(t *testing.T) {
	cases := []struct {
		name string
		text string
		want [][]ir.Qubit
	}{
		{
			name: "laterDeclaration",
			text: `qubit a; barrier; qubit b; barrier;`,
			want: [][]ir.Qubit{
				{0},
				{0, 1},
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

		if len(resolved.Ops) != len(c.want) {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(resolved.Ops), len(c.want))
			continue
		}

		for i, op := range resolved.Ops {
			if got := op.QubitIDs(); !reflect.DeepEqual(got, c.want[i]) {
				t.Errorf("%s: barrier[%d] qubits=%v, want=%v", c.name, i, got, c.want[i])
			}
		}
	}
}
