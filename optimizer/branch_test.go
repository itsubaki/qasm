package optimizer_test

import (
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestSimplifyBranches(t *testing.T) {
	cases := []struct {
		name    string
		source  string
		want    int64
		changed bool
	}{
		{
			name:    "then",
			source:  `if (true) { int result = 1; } else { int result = 2; }`,
			want:    1,
			changed: true,
		},
		{
			name:    "else",
			source:  `if (false) { int result = 1; } else { int result = 2; }`,
			want:    2,
			changed: true,
		},
		{
			name:    "numeric",
			source:  `if (2) { int result = 1; }`,
			want:    1,
			changed: true,
		},
		{
			name:   "dynamic",
			source: `if (pi > 2) { int result = 1; }`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		changed, err := optimizer.SimplifyBranches(circuit)
		if err != nil {
			t.Fatal(err)
		}

		if changed != c.changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.changed)
		}

		if c.changed {
			block, ok := circuit.Ops[0].(*ir.Block)
			if !ok {
				t.Fatalf("%s: lexical block was not preserved", c.name)
			}

			if got := block.Body[0].(*ir.Declaration).Value.(*ir.Literal).Value; got != c.want {
				t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
			}
		}
	}
}
