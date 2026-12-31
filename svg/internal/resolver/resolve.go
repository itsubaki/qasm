// Package resolver expands structured circuits into a static sequence of
// operations with concrete wire IDs. It never samples a measurement.
package resolver

import (
	"errors"
	"slices"

	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/ir"
)

// Result retains symbolic gate labels and opaque calls alongside the wire
// operations. It is a circuit diagram plan, not an executable circuit.
type Result struct {
	Qubits, Clbits  []ir.Wire
	Ops             []ir.Op
	Phases          []Phase
	Names, KeepCase map[string]bool
	Display         map[*ir.Gate]GateDisplay
}

type Phase struct {
	Gate   *ir.Gate
	Source *ir.GateCall
	Values exprtext.Values
}

type GateDisplay struct {
	StandardTarget bool
	PhaseTarget    bool
	Params         []ir.Expr
	Values         exprtext.Values
	Swap           bool
}

// Subroutine is a display box for a structured function call. It does not
// execute or inline the function body.
type Subroutine struct {
	Name   string
	Params []ir.Expr       `json:"-"`
	Values exprtext.Values `json:"-"`
	Qubits []ir.Qubit
}

func (s *Subroutine) QubitIDs() []ir.Qubit {
	return s.Qubits
}

// Resolve validates the input and expands the statically determined path.
func Resolve(circuit *ir.Circuit, options ...Option) (*Result, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	r := newResolver()
	for _, option := range options {
		option(r)
	}

	if err := r.limits.check("wire", len(circuit.Qubits), len(circuit.Clbits)); err != nil {
		return nil, err
	}

	r.out.Qubits = slices.Clone(circuit.Qubits)
	r.out.Clbits = slices.Clone(circuit.Clbits)

	scope := staticScope{
		resolver: r,
		symbols:  make(map[string]semantic.Symbol),
	}

	if err := semantic.Check(scope, circuit.Ops); err != nil {
		return nil, err
	}

	if err := r.resolve(circuit.Ops); err != nil && !errors.Is(err, errEnd) {
		return nil, err
	}

	out := r.out
	return &out, nil
}
