package value_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/value"
)

func TestPow(t *testing.T) {
	cases := []struct {
		name string
		a    int
		r    int
		want int
	}{
		{
			name: "zeroBase",
			a:    0,
			r:    4,
			want: 0,
		},
		{
			name: "zeroExponent",
			a:    2,
			r:    0,
			want: 1,
		},
		{
			name: "positiveExponent",
			a:    2,
			r:    3,
			want: 8,
		},
	}

	for _, c := range cases {
		if got := value.Pow(c.a, c.r); got != c.want {
			t.Errorf("%s: Pow(%d, %d) = %d, want %d", c.name, c.a, c.r, got, c.want)
		}
	}
}
