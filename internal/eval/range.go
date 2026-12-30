package eval

import (
	"fmt"
	"iter"
	"math"

	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Range evaluates the bounds once in source order and yields inclusive indices.
func Range(expr *ir.RangeExpr, read func(ir.Expr) (any, error)) (iter.Seq[int64], error) {
	start, step, stop := int64(0), int64(1), int64(0)
	if expr.Start == nil || expr.Stop == nil {
		return nil, fmt.Errorf("loop range requires both endpoints")
	}

	values := []*int64{&start, &step, &stop}
	for i, item := range []ir.Expr{
		expr.Start,
		expr.Step,
		expr.Stop,
	} {
		if item == nil {
			continue
		}

		v, err := read(item)
		if err != nil {
			return nil, err
		}

		n, err := value.Integer(v)
		if err != nil {
			return nil, err
		}

		*values[i] = n
	}

	if step == 0 {
		return nil, fmt.Errorf("range step must not be zero")
	}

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
