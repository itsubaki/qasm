package exprtext_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/ir"
)

func TestValues_Text(t *testing.T) {
	left := &ir.Identifier{Name: "a"}
	right := &ir.Identifier{Name: "a"}
	expr := &ir.BinaryExpr{
		Operator: "+",
		Left:     left,
		Right:    right,
	}

	cases := []struct {
		name   string
		values exprtext.Values
		want   string
	}{
		{
			name: "original",
			want: "a+a",
		},
		{
			name: "distinctReads",
			values: exprtext.Values{
				left:  int64(1),
				right: int64(-2),
			},
			want: "1+(-2)",
		},
		{
			name: "wireReference",
			values: exprtext.Values{
				right: exprtext.Reference("b#2[0]"),
			},
			want: "a+b#2[0]",
		},
	}

	for _, c := range cases {
		if got := c.values.Text(expr); got != c.want {
			t.Errorf("%s: Text(a+a) = %q, want %q", c.name, got, c.want)
		}

		if got := exprtext.Text(expr); got != "a+a" {
			t.Errorf("%s: Text changed the original expression to %q", c.name, got)
		}
	}
}
