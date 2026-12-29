// Package eval shares expression evaluation order and size validation.
package eval

import (
	"fmt"
	"math"

	"github.com/itsubaki/qasm/ir"
)

// Binary reads operands left to right. Fully reading the left value before
// the right expression runs protects it from writes through mutable arguments.
func Binary(
	expr *ir.BinaryExpr,
	read func(ir.Expr) (any, error),
	condition func(any) (bool, error),
	apply func(string, any, any) (any, error),
) (any, error) {
	left, err := read(expr.Left)
	if err != nil {
		return nil, err
	}

	op := expr.Operator
	if op == "&&" || op == "||" {
		b, err := condition(left)
		if err != nil {
			return nil, err
		}

		if op == "&&" && !b || op == "||" && b {
			return b, nil
		}
	}

	right, err := read(expr.Right)
	if err != nil {
		return nil, err
	}

	return apply(op, left, right)
}

func Size(n int64) (int, error) {
	if n < 0 || n > math.MaxInt {
		return 0, fmt.Errorf("invalid size %d", n)
	}

	return int(n), nil
}
