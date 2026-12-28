package executor

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/ir"
)

// Session executes successive structured circuits in one global scope. Quantum
// state, definitions, and classical bindings survive between calls. Use Execute
// for a standalone structured or resolved circuit.
type Session struct {
	executor *executor
}

// NewSession starts an empty execution session. Limits apply to the whole
// session. Construct a new session to reset it.
func NewSession(options ...Option) *Session {
	return &Session{
		executor: newExecutor(options...),
	}
}

// Execute applies a source fragment without replaying earlier operations.
// Failed fragments leave simulator state and bindings unchanged; calls to an
// external random source cannot be undone. Returned snapshots belong to this
// execution and are detached from subsequent calls.
func (s *Session) Execute(circuit *ir.Circuit) (*Result, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	if len(circuit.Qubits) != 0 || len(circuit.Clbits) != 0 {
		return nil, fmt.Errorf("sessions require structured circuits")
	}

	// Definitions and type expressions can outlive the caller's fragment.
	fragment, err := ir.Clone(circuit)
	if err != nil {
		return nil, err
	}

	next := s.executor.clone()
	if err := next.execute(fragment.Ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	s.executor = next
	return s.Result(), nil
}

// Result returns a detached snapshot of the simulator and global bindings.
func (s *Session) Result() *Result {
	result := cloneResult(s.executor.state.result)
	// Q.Clone copies the random callback. Measuring a public snapshot must
	// not advance the session's source, even when WithRand is stateful.
	result.Q.SetRand(rand.Float64)
	return s.executor.result(result)
}

// Index groups global registers in declaration order for simulator output,
// followed by hardware qubits in physical label order.
// Resolved wires are grouped by name, in order of first appearance.
// Aliases are excluded so that overlapping wires are not printed twice.
func (r *Result) Index() [][]int {
	var index [][]int
	for _, name := range r.QubitOrder {
		index = append(index, q.Index(r.Qubits[name]...))
	}

	for _, label := range slices.Sorted(maps.Keys(r.HardwareQubits)) {
		index = append(index, q.Index(r.HardwareQubits[label]))
	}

	return index
}
