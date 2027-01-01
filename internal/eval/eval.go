// Package eval shares expression evaluation order and size validation.
package eval

import (
	"fmt"
	"math"

	"github.com/itsubaki/qasm/internal/value"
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

// Assign captures the destination once, evaluates the source while the
// destination is still readable, then commits the write.
func Assign[T, V any](
	target, source ir.Expr,
	resolve func(ir.Expr) (T, error),
	read func(ir.Expr, T) (V, error),
	write func(T, V) error,
) error {
	dst, err := resolve(target)
	if err != nil {
		return err
	}

	v, err := read(source, dst)
	if err != nil {
		return err
	}

	return write(dst, v)
}

// Sizeof reads the shape of the selected view before evaluating the optional axis.
func Sizeof(args []ir.Expr, shape func(ir.Expr) ([]int, error), read func(ir.Expr) (any, error)) (uint, error) {
	if len(args) != 1 && len(args) != 2 {
		return 0, fmt.Errorf("sizeof expects one or two arguments")
	}

	dims, err := shape(args[0])
	if err != nil {
		return 0, err
	}

	if len(dims) == 0 {
		return 0, fmt.Errorf("sizeof requires an array")
	}

	var axis int64
	if len(args) == 2 {
		v, err := read(args[1])
		if err != nil {
			return 0, err
		}

		axis, err = value.Integer(v)
		if err != nil {
			return 0, fmt.Errorf("sizeof dimension: %w", err)
		}
	}

	if axis < 0 || axis >= int64(len(dims)) {
		return 0, fmt.Errorf("sizeof dimension %d out of range for rank %d", axis, len(dims))
	}

	if dims[axis] < 0 {
		return 0, fmt.Errorf("sizeof dimension %d is unknown", axis)
	}

	return uint(dims[axis]), nil
}
