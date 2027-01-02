package eval

import (
	"fmt"
	"iter"
	"math"

	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// CheckRange validates known bounds without iterating or evaluating dynamic expressions.
func CheckRange(expr *ir.RangeExpr, read func(ir.Expr) (int64, bool, error)) error {
	_, err := rangeBounds(expr, read)
	return err
}

func rangeBounds(expr *ir.RangeExpr, read func(ir.Expr) (int64, bool, error)) ([3]int64, error) {
	bounds := [3]int64{0, 1, 0}
	if expr.Start == nil || expr.Stop == nil {
		return bounds, fmt.Errorf("loop range requires both endpoints")
	}

	for i, item := range []ir.Expr{
		expr.Start,
		expr.Step,
		expr.Stop,
	} {
		if item == nil {
			continue
		}

		n, known, err := read(item)
		if err != nil {
			return bounds, err
		}

		if known {
			bounds[i] = n
		}
	}

	if bounds[1] == 0 {
		return bounds, fmt.Errorf("range step must not be zero")
	}

	return bounds, nil
}

// Range evaluates the bounds once in source order and yields inclusive indices.
func Range(expr *ir.RangeExpr, read func(ir.Expr) (any, error)) (iter.Seq[int64], error) {
	bounds, err := rangeBounds(expr, func(item ir.Expr) (int64, bool, error) {
		v, err := read(item)
		if err != nil {
			return 0, false, err
		}

		n, err := value.Integer(v)
		return n, true, err
	})
	if err != nil {
		return nil, err
	}

	start, step, stop := bounds[0], bounds[1], bounds[2]
	return func(yield func(int64) bool) {
		for i := start; step > 0 && i <= stop || step < 0 && i >= stop; i += step {
			if !yield(i) {
				return
			}

			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				return
			}
		}
	}, nil
}
