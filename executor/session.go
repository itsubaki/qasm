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
// followed by hardware qubits in physical label order.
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

func (e *executor) clone() *executor {
	// Preserve shared cells, array references, and lexical definition scopes.
	cells := make(map[*bool]*bool)
	bindings := make(map[*binding]*binding)
	arrays := make(map[*array]*array)
	scopes := make(map[*scope]*scope)
	cloneCell := func(old *bool) *bool {
		if cell, ok := cells[old]; ok {
			return cell
		}

		cell := new(bool)
		*cell = *old
		cells[old] = cell
		return cell
	}

	var cloneScope func(*scope) *scope
	var cloneBinding func(*binding) *binding
	var cloneValue func(any) any

	cloneScope = func(old *scope) *scope {
		if old == nil {
			return nil
		}

		if scope, ok := scopes[old]; ok {
			return scope
		}

		next := newScope(nil)
		scopes[old] = next
		next.outer = cloneScope(old.outer)
		for name, sym := range old.symbols {
			next.symbols[name] = cloneBinding(sym)
		}

		return next
	}

	cloneBinding = func(old *binding) *binding {
		if sym, ok := bindings[old]; ok {
			return sym
		}

		next := *old
		bindings[old] = &next
		next.value = cloneValue(old.value)
		return &next
	}

	cloneValue = func(old any) any {
		switch value := old.(type) {
		case register:
			next := value
			next.qubits = slices.Clone(value.qubits)
			if value.clbits != nil {
				next.clbits = make([]*bool, len(value.clbits))
				for i, cell := range value.clbits {
					next.clbits[i] = cloneCell(cell)
				}
			}

			return next
		case *array:
			if next, ok := arrays[value]; ok {
				return next
			}
			next := &array{typ: value.typ, items: make([]*binding, len(value.items))}
			arrays[value] = next
			for i, sym := range value.items {
				next.items[i] = cloneBinding(sym)
			}

			return next
		case *definition:
			next := *value
			next.env = cloneScope(value.env)
			return &next
		default:
			return old
		}
	}

	next := *e
	state := *e.state
	next.state = &state
	result := *e.state.result
	state.result = &result
	result.Q = result.Q.Clone()
	result.Qubits = make(map[string][]q.Qubit)
	result.Clbits = make(map[string][]bool)
	result.Variables = make(map[string]any)
	result.HardwareQubits = maps.Clone(result.HardwareQubits)
	result.QubitOrder = slices.Clone(result.QubitOrder)
	state.clbits = make([]*bool, len(e.state.clbits))
	state.resolvedClbits = make(map[string][]*bool)
	next.env = cloneScope(e.env)
	for i, cell := range e.state.clbits {
		state.clbits[i] = cloneCell(cell)
	}

	return &next
}
