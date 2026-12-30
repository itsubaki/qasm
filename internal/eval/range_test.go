package eval_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/ir"
)

func ExampleRange() {
	expr := &ir.RangeExpr{
		Start: &ir.Literal{Value: int64(1)},
		Step:  &ir.Literal{Value: int64(2)},
		Stop:  &ir.Literal{Value: int64(5)},
	}

	indices, err := eval.Range(expr, func(x ir.Expr) (any, error) {
		return x.(*ir.Literal).Value, nil
	})
	if err != nil {
		panic(err)
	}

	fmt.Println(slices.Collect(indices))

	// Output:
	// [1 3 5]
}

func TestRange(t *testing.T) {
	type want struct {
		Reads   []int64
		Indices []int64
		Err     string
	}

	cases := []struct {
		name string
		expr ir.RangeExpr
		want want
	}{
		{
			name: "defaultStep",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(0)},
				Stop:  &ir.Literal{Value: int64(2)},
			},
			want: want{
				Reads:   []int64{0, 2},
				Indices: []int64{0, 1, 2},
			},
		},
		{
			name: "descendingInclusive",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(3)},
				Step:  &ir.Literal{Value: int64(-2)},
				Stop:  &ir.Literal{Value: int64(-1)},
			},
			want: want{
				Reads:   []int64{3, -2, -1},
				Indices: []int64{3, 1, -1},
			},
		},
		{
			name: "emptyRange",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(2)},
				Stop:  &ir.Literal{Value: int64(1)},
			},
			want: want{
				Reads:   []int64{2, 1},
				Indices: []int64{},
			},
		},
		{
			name: "zeroStep",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(1)},
				Step:  &ir.Literal{Value: int64(0)},
				Stop:  &ir.Literal{Value: int64(3)},
			},
			want: want{
				Reads: []int64{1, 0, 3},
				Err:   "step must not be zero",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var reads []int64
			indices, err := eval.Range(&c.expr, func(x ir.Expr) (any, error) {
				n := x.(*ir.Literal).Value.(int64)
				reads = append(reads, n)
				return n, nil
			})
			if c.want.Err != "" {
				if err == nil || !strings.Contains(err.Error(), c.want.Err) {
					t.Errorf("Range error = %v, want error containing %q", err, c.want.Err)
				}
			} else if err != nil {
				t.Fatalf("Range: %v", err)
			} else if got := slices.Collect(indices); !slices.Equal(got, c.want.Indices) {
				t.Errorf("Range indices = %v, want %v", got, c.want.Indices)
			}

			if !slices.Equal(reads, c.want.Reads) {
				t.Errorf("Range operand reads = %v, want %v", reads, c.want.Reads)
			}
		})
	}
}
