package executor

// Option configures an execution.
type Option func(*executor)

// WithMaxQubits limits simulator allocation. Non-positive values leave it unlimited.
func WithMaxQubits(n int) Option {
	return func(e *executor) {
		e.state.maxQubits = n
	}
}

// WithMaxFractionalPowerQubits limits the local qubits in dense matrices for
// fractional gate powers. The default is 10. Non-positive values leave it unlimited.
func WithMaxFractionalPowerQubits(n int) Option {
	return func(e *executor) {
		e.state.maxFractionalPowerQubits = n
	}
}

// WithMaxSteps limits executed operations, loop iterations, and gate applications.
// Zero leaves execution unlimited.
func WithMaxSteps(n uint64) Option {
	return func(e *executor) {
		e.state.maxSteps = n
	}
}

// WithInputs supplies values for input declarations. Values are copied when bound.
func WithInputs(inputs map[string]any) Option {
	return func(e *executor) {
		e.state.inputs = inputs
	}
}

// WithRand sets the source used for measurement and reset. It must return [0, 1).
// Session snapshots use the default source so measuring them does not consume
// values from the session's source.
func WithRand(rand func() float64) Option {
	return func(e *executor) {
		e.state.rand = rand
	}
}
