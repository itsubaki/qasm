package index_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/ir"
)

func TestSelection_Intersects(t *testing.T) {
	reversed := index.Selection{
		Start: 6,
		Step:  -2,
		Count: 4,
	}
	inner := index.Selection{
		Start: 1,
		Step:  1,
		Count: 2,
	}
	dynamic := index.Selection{Count: index.Unknown}

	cases := []struct {
		name string
		a, b index.Selection
		want bool
	}{
		{
			name: "nestedRuntimeInside",
			a:    reversed.Compose(inner).Compose(dynamic),
			b:    index.Selection{Start: 4, Count: 1},
			want: true,
		},
		{
			name: "nestedRuntimeOutside",
			a:    reversed.Compose(inner.Compose(dynamic)),
			b:    index.Selection{Start: 6, Count: 1},
			want: false,
		},
		{
			name: "runtimeStrideGap",
			a:    reversed.Compose(dynamic),
			b:    index.Selection{Start: 3, Count: 1},
			want: false,
		},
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

func TestBounds_At(t *testing.T) {
	dynamic := &ir.Identifier{Name: "i"}
	type want struct {
		position int64
		known    bool
	}

	cases := []struct {
		name   string
		expr   ir.RangeExpr
		offset int64
		want   want
	}{
		{
			name: "fixedStrideSkipsStop",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(0)},
				Step:  &ir.Literal{Value: int64(2)},
				Stop:  &ir.Literal{Value: int64(3)},
			},
			offset: -1,
			want: want{
				position: 2,
				known:    true,
			},
		},
		{
			name: "negativeStop",
			expr: ir.RangeExpr{
				Start: dynamic,
				Stop:  &ir.Literal{Value: int64(-1)},
			},
			offset: -1,
			want: want{
				position: 3,
				known:    true,
			},
		},
		{
			name: "descendingImplicitStop",
			expr: ir.RangeExpr{
				Start: dynamic,
				Step:  &ir.Literal{Value: int64(-1)},
			},
			offset: -1,
			want: want{
				position: 0,
				known:    true,
			},
		},
		{
			name: "knownPrefix",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(1)},
				Step:  &ir.Literal{Value: int64(2)},
				Stop:  dynamic,
			},
			offset: 1,
			want: want{
				position: 3,
				known:    true,
			},
		},
		{
			name: "unknownStrideAlignment",
			expr: ir.RangeExpr{
				Start: dynamic,
				Step:  &ir.Literal{Value: int64(2)},
				Stop:  &ir.Literal{Value: int64(3)},
			},
			offset: -1,
			want: want{
				known: false,
			},
		},
		{
			name: "dynamicStep",
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(1)},
				Step:  dynamic,
				Stop:  &ir.Literal{Value: int64(3)},
			},
			offset: -1,
			want: want{
				known: false,
			},
		},
	}

	for _, c := range cases {
		bounds, err := index.ResolveRange(&c.expr, 4, func(x ir.Expr) (int64, bool, error) {
			n, ok := x.(*ir.Literal)
			if !ok {
				return 0, false, nil
			}

			return n.Value.(int64), true, nil
		})
		if err != nil {
			t.Errorf("%s: ResolveRange(%+v, 4): %v", c.name, c.expr, err)
			continue
		}

		position, known := bounds.At(c.offset)
		if known != c.want.known || known && position != c.want.position {
			t.Errorf("%s: At(%d) = (%d, %t), want (%d, %t)", c.name, c.offset, position, known, c.want.position, c.want.known)
		}
	}
}

func TestBounds_RegisterSelection(t *testing.T) {
	cases := []struct {
		name string
		size int
		expr ir.RangeExpr
		want index.Selection
	}{
		{
			name: "fixedPrefix",
			size: index.Unknown,
			expr: ir.RangeExpr{
				Stop: &ir.Literal{Value: int64(1)},
			},
			want: index.Selection{
				Start: 0,
				Step:  1,
				Count: 2,
			},
		},
		{
			name: "descendingSuffix",
			size: index.Unknown,
			expr: ir.RangeExpr{
				Step: &ir.Literal{Value: int64(-2)},
				Stop: &ir.Literal{Value: int64(-4)},
			},
			want: index.Selection{
				Start: -1,
				Step:  -2,
				Count: 2,
			},
		},
		{
			name: "oppositeEnds",
			size: index.Unknown,
			expr: ir.RangeExpr{
				Start: &ir.Literal{Value: int64(1)},
				Stop:  &ir.Literal{Value: int64(-1)},
			},
			want: index.Selection{
				Step:  1,
				Count: index.Unknown,
			},
		},
		{
			name: "empty",
			size: 0,
			want: index.Selection{
				Start: 0,
				Step:  1,
				Count: 0,
			},
		},
	}

	for _, c := range cases {
		bounds, err := index.ResolveRange(&c.expr, c.size, func(x ir.Expr) (int64, bool, error) {
			return x.(*ir.Literal).Value.(int64), true, nil
		})
		if err != nil {
			t.Errorf("%s: ResolveRange(%+v, %d): %v", c.name, c.expr, c.size, err)
			continue
		}

		if got := bounds.RegisterSelection(); got != c.want {
			t.Errorf("%s: RegisterSelection() = %+v, want %+v", c.name, got, c.want)
		}
	}
}
