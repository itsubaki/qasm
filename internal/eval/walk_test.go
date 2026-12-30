package eval_test

import (
	"slices"
	"testing"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/ir"
)

func TestWalk(t *testing.T) {
	expr := &ir.BinaryExpr{
		Operator: "&&",
		Left: &ir.CallExpr{
			Name: "f",
			Args: []ir.Expr{
				&ir.Identifier{Name: "a"},
				&ir.Identifier{Name: "b"},
			},
		},
		Right: &ir.CastExpr{
			Type: ir.Type{
				Kind: "uint",
				Size: &ir.Identifier{Name: "width"},
			},
			Value: &ir.Identifier{Name: "c"},
		},
	}

	cases := []struct {
		name      string
		skipCalls bool
		want      []string
	}{
		{
			name: "bothOperands",
			want: []string{"f", "a", "b", "c"},
		},
		{
			name:      "skipArguments",
			skipCalls: true,
			want:      []string{"f", "c"},
		},
	}

	for _, c := range cases {
		var got []string
		eval.Walk(func(x ir.Expr) bool {
			switch x := x.(type) {
			case *ir.CallExpr:
				got = append(got, x.Name)
				return !c.skipCalls
			case *ir.Identifier:
				got = append(got, x.Name)
			}

			return true
		}, expr)

		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Walk() names = %v, want %v", c.name, got, c.want)
		}
	}
}
