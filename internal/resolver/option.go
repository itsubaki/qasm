package resolver

import (
	"fmt"
	"math"
)

const DefaultMaxExpansion = 1 << 13

// Option configures a single resolution.
type Option func(*resolver)

// WithMaxExpansion sets the limit for each expansion category independently.
func WithMaxExpansion(n int) Option {
	if n <= 0 {
		n = math.MaxInt
	}

	return func(r *resolver) {
		r.limits.max = n
	}
}

type limits struct {
	max        int
	iterations int
	pureCalls  int
}

func (l limits) check(category string, used, add int) error {
	if add > l.max-used {
		return fmt.Errorf("%s expansion exceeds %d", category, l.max)
	}

	return nil
}

func (l *limits) pureCall() error {
	if err := l.check("pure call", l.pureCalls, 1); err != nil {
		return err
	}

	l.pureCalls++
	return nil
}

func (l *limits) iteration() error {
	if err := l.check("iteration", l.iterations, 1); err != nil {
		return err
	}

	l.iterations++
	return nil
}

// Keep one extra item so an early break or end can stop before the limit.
func (l limits) loopSize(n int) int {
	if remaining := l.max - l.iterations; n > remaining {
		return remaining + 1
	}

	return n
}

// Check before multiplying so a large shape cannot wrap the cell count.
func (l limits) cells(shape []int) error {
	size := 1
	for _, n := range shape {
		if n < 0 || n > l.max/size {
			return fmt.Errorf("array expansion exceeds %d", l.max)
		}

		if n == 0 {
			return nil
		}

		size *= n
	}

	return nil
}

func (r *resolver) operations(add int) error {
	return r.limits.check("operation", len(r.out.Ops)+len(r.out.Phases), add)
}

func (r *resolver) wires(add int) error {
	return r.limits.check("wire", len(r.out.Qubits)+len(r.out.Clbits), add)
}
