package svg

import "github.com/itsubaki/qasm/svg/internal/resolver"

// DefaultMaxExpansion is the default limit for each expansion category.
const DefaultMaxExpansion = resolver.DefaultMaxExpansion

// Option configures static circuit expansion for NewLayout and SVG.
type Option = resolver.Option

// WithMaxExpansion limits loop iterations, operations including global phases,
// wires, pure function calls and cells in one array snapshot or reshape.
// Each category has its own count. Non-positive values disable the limits.
func WithMaxExpansion(n int) Option {
	return resolver.WithMaxExpansion(n)
}
