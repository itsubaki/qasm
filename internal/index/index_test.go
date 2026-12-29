package index_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/index"
)

func TestSelection_Intersects(t *testing.T) {
	cases := []struct {
		name string
		a, b index.Selection
		want bool
	}{
		{
			name: "reversedRangeIncludesScalar",
			a: index.Selection{
				Start: 5,
				Step:  -2,
				Count: 3,
			},
			b: index.Selection{
				Start: 1,
				Count: 1,
			},
			want: true,
		},
		{
			name: "interleavedRanges",
			a: index.Selection{
				Start: 5,
				Step:  -2,
				Count: 3,
			},
			b: index.Selection{
				Start: 0,
				Step:  2,
				Count: 3,
			},
			want: false,
		},
		{
			name: "runtimeScalar",
			a:    index.Selection{Count: index.Unknown},
			b: index.Selection{
				Start: 2,
				Count: 1,
			},
			want: true,
		},
		{
			name: "emptyRangeAndRuntimeScalar",
			a: index.Selection{
				Step:  1,
				Count: 0,
			},
			b:    index.Selection{Count: index.Unknown},
			want: false,
		},
	}

	for _, c := range cases {
		if got := c.a.Intersects(c.b); got != c.want {
			t.Errorf("%s: %v.Intersects(%v)=%v, want %v", c.name, c.a, c.b, got, c.want)
		}

		if got := c.b.Intersects(c.a); got != c.want {
			t.Errorf("%s: %v.Intersects(%v)=%v, want %v", c.name, c.b, c.a, got, c.want)
		}
	}
}
