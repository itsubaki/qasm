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
	type want struct {
		Value   any
		Changed bool
	}

	cases := []struct {
		name   string
		source string
		want   want
	}{
		{
			name:   "arithmetic",
			source: `int n = (1 + 2) * 3;`,
			want: want{
				Value:   int64(9),
				Changed: true,
			},
		},
		{
			name:   "integerDivision",
			source: `int n = 7 / 2;`,
			want: want{
				Value:   int64(3),
				Changed: true,
			},
		},
		{
			name:   "mixedNumbers",
			source: `float n = 1 + 0.5;`,
			want: want{
				Value:   1.5,
				Changed: true,
			},
		},
		{
			name:   "unary",
			source: `int n = ~(-2);`,
			want: want{
				Value:   int64(1),
				Changed: true,
			},
		},
		{
			name:   "power",
			source: `int n = 2 ** 5;`,
			want: want{
				Value:   int64(32),
				Changed: true,
			},
		},
		{
			name:   "integralFloatExponent",
			source: `float n = 2 ** 2.0;`,
			want: want{
				Value:   4.0,
				Changed: true,
			},
		},
		{
			name:   "fractionalPower",
			source: `float n = 4 ** 0.5;`,
			want: want{
				Value:   2.0,
				Changed: true,
			},
		},
		{
			name:   "integerOverflow",
			source: `int n = 9223372036854775807 + 1;`,
			want: want{
				Value:   int64(math.MinInt64),
				Changed: true,
			},
		},
		{
			name:   "comparison",
			source: `bool n = 2 < 3;`,
			want: want{
				Value:   true,
				Changed: true,
			},
		},
		{
			name:   "logical",
			source: `bool n = !false && (0 || 3);`,
			want: want{
				Value:   true,
				Changed: true,
			},
		},
		{
			name:   "shift",
			source: `int n = (1 << 4) | 3;`,
			want: want{
				Value:   int64(19),
				Changed: true,
			},
		},
		{
			name:   "functionCall",
			source: `float n = sin(0);`,
		},
		{
			name:   "bitstring",
			source: `bit[2] n = "01";`,
		},
		{
			name:   "divisionByZero",
			source: `int n = 1 / 0;`,
		},
		{
			name:   "nonFinite",
			source: `float n = 1e300 * 1e300;`,
		},
		{
			name:   "negativeShift",
			source: `int n = 1 << -1;`,
			want: want{
				Changed: true,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		changed, err := optimizer.FoldConstants(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if changed != c.want.Changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.want.Changed)
		}

		if c.want.Value != nil {
			if got, ok := circuit.Ops[0].(*ir.Declaration).Value.(*ir.Literal); !ok || !reflect.DeepEqual(got.Value, c.want.Value) {
				t.Errorf("%s: got=%v, want=%v", c.name, got, c.want.Value)
			}
		}

		again, err := optimizer.FoldConstants(circuit)
		if err != nil {
			t.Errorf("%s: optimizer.FoldConstants: %v", c.name, err)
			continue
		}

		if again {
			t.Errorf("%s: second fold changed the circuit", c.name)
		}
	}
}
