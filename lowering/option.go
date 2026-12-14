package lowering

// Option configures static lowering.
type Option func(*lowerer)

// WithMaxSteps limits expansion work, including each wire ID copied by
// concatenation or barrier resolution. The default is 100,000; zero is unlimited.
func WithMaxSteps(n uint64) Option {
	return func(l *lowerer) { l.budget.max = n }
}

// WithInputs supplies scalar values for input declarations.
func WithInputs(inputs map[string]any) Option {
	return func(l *lowerer) { l.inputs = inputs }
}
