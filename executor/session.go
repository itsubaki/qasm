package executor

import (
	"errors"
	"fmt"
	"maps"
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

	next := s.executor.clone()
	if err := next.run(circuit.Ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	s.executor = next
	return next.result(), nil
}

// Result returns the current simulator and a snapshot of global bindings.
func (s *Session) Result() *Result {
	return s.executor.result()
}

// Index groups global registers in declaration order for simulator output,
// then local allocations, then hardware qubits in physical label order.
// Resolved wires are grouped by name, in order of first appearance.
// Aliases are excluded so that overlapping wires are not printed twice.
func (r *Result) Index() [][]int {
	var index [][]int
	for _, name := range r.QubitOrder {
		index = append(index, q.Index(r.Qubits[name]...))
	}

	for _, qubits := range r.localQubits {
		index = append(index, q.Index(qubits...))
	}

	for _, label := range slices.Sorted(maps.Keys(r.HardwareQubits)) {
		index = append(index, q.Index(r.HardwareQubits[label]))
	}

	return index
}
