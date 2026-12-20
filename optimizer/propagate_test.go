package optimizer_test

import (
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestPropagateConstants(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   any
	}{
		{
			name:   "integer",
			source: `const int a = 2; int result = a;`,
			want:   int64(2),
		},
		{
			name:   "sizedInteger",
			source: `const int[3] a = 7; int result = a;`,
			want:   int64(-1),
		},
		{
			name:   "floatConversion",
			source: `const float a = 2; float result = a;`,
			want:   2.0,
		},
		{
			name:   "float32Conversion",
			source: `const float[32] a = 1.00000001; float result = a;`,
			want:   1.0,
		},
		{
			name:   "boolConversion",
			source: `const bool a = 2; bool result = a;`,
			want:   true,
		},
		{
			name:   "mutable",
			source: `int a = 2; int result = a;`,
		},
		{
			name:   "input",
			source: `input int a; int result = a;`,
		},
		{
			name:   "unsigned",
			source: `const uint a = 2; uint result = a;`,
		},
		{
			name:   "angleConversion",
			source: `const angle[4] a = 0.3; angle result = a;`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		changed, err := optimizer.PropagateConstants(circuit)
		if err != nil {
			t.Errorf("%s: optimizer.PropagateConstants: %v", c.name, err)
			continue
		}

		if changed != (c.want != nil) {
			t.Errorf("%s: changed=%v", c.name, changed)
		}

		if got := circuit.Ops[1].(*ir.Declaration).Value; c.want != nil {
			if literal, ok := got.(*ir.Literal); !ok || !reflect.DeepEqual(literal.Value, c.want) {
				t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
			}
		} else if _, ok := got.(*ir.Identifier); !ok {
			t.Errorf("%s: unresolved value changed: %v", c.name, got)
		}
	}
}
