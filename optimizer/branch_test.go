package optimizer_test

import (
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestSimplifyBranches(t *testing.T) {
	type want struct {
		Value   int64
		Changed bool
	}

	cases := []struct {
		name   string
		source string
		want   want
	}{
		{
			name:   "then",
			source: `if (true) { int result = 1; } else { int result = 2; }`,
			want: want{
				Value:   1,
				Changed: true,
			},
		},
		{
			name:   "else",
			source: `if (false) { int result = 1; } else { int result = 2; }`,
			want: want{
				Value:   2,
				Changed: true,
			},
		},
		{
			name:   "numeric",
			source: `if (2) { int result = 1; }`,
			want: want{
				Value:   1,
				Changed: true,
			},
		},
		{
			name:   "dynamic",
			source: `if (pi > 2) { int result = 1; }`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		changed, err := optimizer.SimplifyBranches(circuit)
		if err != nil {
			t.Errorf("%s: optimizer.SimplifyBranches: %v", c.name, err)
			continue
		}

		if changed != c.want.Changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.want.Changed)
		}

		if c.want.Changed {
			block, ok := circuit.Ops[0].(*ir.Block)
			if !ok {
				t.Errorf("%s: lexical block was not preserved", c.name)
				continue
			}

			if got := block.Body[0].(*ir.Declaration).Value.(*ir.Literal).Value; got != c.want.Value {
				t.Errorf("%s: got=%v, want=%v", c.name, got, c.want.Value)
			}
		}
	}
}
