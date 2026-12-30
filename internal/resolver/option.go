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
		r.maxExpansion = n
	}
}

func (r *resolver) expansionError() error {
	return fmt.Errorf("static circuit expansion exceeds %d", r.maxExpansion)
}
