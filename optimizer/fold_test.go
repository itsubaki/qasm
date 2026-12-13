package optimizer_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestFoldConstants(t *testing.T) {
	cases := []struct {
		name    string
		source  string
		want    any
		changed bool
	}{
		{
			name:    "arithmetic",
			source:  `int n = (1 + 2) * 3;`,
			want:    int64(9),
			changed: true,
		},
		{
			name:    "integerDivision",
			source:  `int n = 7 / 2;`,
			want:    int64(3),
			changed: true,
		},
		{
			name:    "mixedNumbers",
			source:  `float n = 1 + 0.5;`,
			want:    1.5,
			changed: true,
		},
		{
			name:    "unary",
			source:  `int n = ~(-2);`,
			want:    int64(1),
			changed: true,
		},
		{
			name:    "power",
			source:  `int n = 2 ** 5;`,
			want:    int64(32),
			changed: true,
		},
		{
			name:    "fractionalPower",
			source:  `float n = 4 ** 0.5;`,
			want:    2.0,
			changed: true,
		},
		{
			name:    "integerOverflow",
			source:  `int n = 9223372036854775807 + 1;`,
			want:    int64(math.MinInt64),
			changed: true,
		},
		{
			name:    "comparison",
			source:  `bool n = 2 < 3;`,
			want:    true,
			changed: true,
		},
		{
			name:    "logical",
			source:  `bool n = !false && (0 || 3);`,
			want:    true,
			changed: true,
		},
		{
			name:    "shift",
			source:  `int n = (1 << 4) | 3;`,
			want:    int64(19),
			changed: true,
		},
		{
			name:   "functionCall",
			source: `float n = sin(0);`,
		},
		{
			name:   "bitstring",
			source: `bit[2] n = "01";`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		changed, err := optimizer.FoldConstants(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.changed)
		}

		if c.want != nil {
			if got, ok := circuit.Ops[0].(*ir.Declaration).Value.(*ir.Literal); !ok || !reflect.DeepEqual(got.Value, c.want) {
				t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
			}
		}

		again, err := optimizer.FoldConstants(circuit)
		if err != nil {
			t.Fatal(err)
		}

		if again {
			t.Errorf("%s: second fold changed the circuit", c.name)
		}
	}
}

func TestFoldConstants_invalid(t *testing.T) {
	cases := []struct {
		name    string
		source  string
		want    any
		changed bool
	}{
		{
			name:   "divisionByZero",
			source: `int n = 1 / 0;`,
		},
		{
			name:   "nonFinite",
			source: `float n = 1e300 * 1e300;`,
		},
		{
			name:    "negativeShift",
			source:  `int n = 1 << -1;`,
			changed: true,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		changed, err := optimizer.FoldConstants(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.changed)
		}

		if c.want != nil {
			if got, ok := circuit.Ops[0].(*ir.Declaration).Value.(*ir.Literal); !ok || !reflect.DeepEqual(got.Value, c.want) {
				t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
			}
		}

		again, err := optimizer.FoldConstants(circuit)
		if err != nil {
			t.Fatal(err)
		}

		if again {
			t.Errorf("%s: second fold changed the circuit", c.name)
		}
	}
}
