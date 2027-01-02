package eval_test

import (
	"errors"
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

func TestPostorder(t *testing.T) {
	expr := &ir.CallExpr{
		Name: "outer",
		Args: []ir.Expr{
			&ir.CallExpr{
				Name: "inner",
				Args: []ir.Expr{
					&ir.CallExpr{Name: "first"},
				},
			},
			&ir.CallExpr{Name: "second"},
		},
	}

	type want struct {
		Names []string
		Err   error
	}

	stop := errors.New("stop")
	cases := []struct {
		name   string
		failAt string
		want   want
	}{
		{
			name: "operandsBeforeCall",
			want: want{
				Names: []string{"first", "inner", "second", "outer"},
			},
		},
		{
			name:   "stopOnError",
			failAt: "inner",
			want: want{
				Names: []string{"first", "inner"},
				Err:   stop,
			},
		},
	}

	for _, c := range cases {
		var got []string
		err := eval.Postorder(func(x ir.Expr) error {
			name := x.(*ir.CallExpr).Name
			got = append(got, name)
			if name == c.failAt {
				return stop
			}

			return nil
		}, expr)
		if !errors.Is(err, c.want.Err) {
			t.Errorf("%s: Postorder() error = %v, want %v", c.name, err, c.want.Err)
		}

		if !slices.Equal(got, c.want.Names) {
			t.Errorf("%s: Postorder() names = %v, want %v", c.name, got, c.want.Names)
		}
	}
}
