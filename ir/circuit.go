// Package ir defines a circuit intermediate representation shared by compilers,
// optimizers, executors, and renderers. It has no dependency on the OpenQASM parser
// or a simulator. Expressions and register broadcasting are resolved before
// emitting operations; modifiers retain their original order.
package ir

import (
	"fmt"
	"math"
)

var (
	_ Op = (*Gate)(nil)
	_ Op = (*Measurement)(nil)
	_ Op = (*Reset)(nil)
	_ Op = (*Barrier)(nil)
)

// Qubit is a position in Circuit.Qubits.
type Qubit int

// Clbit is a position in Circuit.Clbits.
type Clbit int

// Wire holds optional source metadata. Its position identifies the wire;
// labels do not need to be unique, for example when source scopes reuse a name.
type Wire struct {
	Name  string
	Index *int
}

func (w Wire) Label() string {
	if w.Index != nil {
		return fmt.Sprintf("%s[%d]", w.Name, *w.Index)
	}

	return w.Name
}

// Circuit contains a concrete sequence of operations on quantum and classical
// wires. It does not interpret source expressions or execute classical control flow.
// The zero value is an empty circuit.
type Circuit struct {
	Qubits []Wire
	Clbits []Wire
	Ops    []Op
}

type Op interface {
	QubitIDs() []Qubit
}

type ModifierKind string

const (
	Ctrl    ModifierKind = "ctrl"
	NegCtrl ModifierKind = "negctrl"
	Inv     ModifierKind = "inv"
	Pow     ModifierKind = "pow"
)

// Modifier preserves source order: the first modifier is the outermost one.
// Count is positive for Ctrl/NegCtrl and zero otherwise. Power is finite for
// Pow, including zero, and zero otherwise. Implicit control counts are resolved
// to one by the compiler.
type Modifier struct {
	Kind  ModifierKind
	Count int
	Power float64
}

// Gate represents a primitive or a resolved composite gate. A nil Body denotes
// a primitive whose name and parameter signature are interpreted by the backend.
// A non-nil Body contains gates and barriers with resolved parameters; an empty
// Body is the identity. Body operands are local indices into the call's targets,
// so the same body can be reused at different call sites.
//
// Controls consume leading Qubits in modifier order. All modifiers apply to the
// whole gate, including its global phase, and retain their order in Modifiers.
// A zero-target primitive can represent a global phase.
type Gate struct {
	Name      string
	Params    []float64
	Qubits    []Qubit
	Modifiers []Modifier
	Body      []Op
}

type Control struct {
	Qubit    Qubit
	Negative bool
}

func (g *Gate) QubitIDs() []Qubit {
	return g.Qubits
}

// Controls resolves control modifiers to operands without changing Modifiers.
func (g *Gate) Controls() ([]Control, error) {
	if g == nil {
		return nil, fmt.Errorf("nil gate")
	}

	var controls []Control
	for _, mod := range g.Modifiers {
		switch mod.Kind {
		case Ctrl, NegCtrl:
			if mod.Count < 1 || mod.Count > len(g.Qubits)-len(controls) {
				return nil, fmt.Errorf("invalid %s count %d", mod.Kind, mod.Count)
			}

			if mod.Power != 0 {
				return nil, fmt.Errorf("%s modifier has a power", mod.Kind)
			}

			for range mod.Count {
				controls = append(controls, Control{
					Qubit:    g.Qubits[len(controls)],
					Negative: mod.Kind == NegCtrl,
				})
			}
		case Inv:
			if mod.Count != 0 || mod.Power != 0 {
				return nil, fmt.Errorf("inv modifier has a count or power")
			}
		case Pow:
			if mod.Count != 0 || math.IsNaN(mod.Power) || math.IsInf(mod.Power, 0) {
				return nil, fmt.Errorf("invalid pow modifier")
			}
		default:
			return nil, fmt.Errorf("unknown modifier %q", mod.Kind)
		}
	}

	return controls, nil
}

// Targets returns the operands remaining after the controls. Like QubitIDs,
// it returns a view of the gate's operands.
func (g *Gate) Targets() ([]Qubit, error) {
	controls, err := g.Controls()
	if err != nil {
		return nil, err
	}

	return g.Qubits[len(controls):], nil
}

type Measurement struct {
	Qubits []Qubit
	// Clbits may be empty to discard the result. Otherwise each qubit is
	// measured into the classical wire at the same position.
	Clbits []Clbit
}

func (m *Measurement) QubitIDs() []Qubit {
	return m.Qubits
}

type Reset struct {
	Qubits []Qubit
}

func (r *Reset) QubitIDs() []Qubit {
	return r.Qubits
}

// Barrier with no Qubits applies to all quantum wires in the enclosing circuit
// or composite gate body.
type Barrier struct {
	Qubits []Qubit
}

func (b *Barrier) QubitIDs() []Qubit {
	return b.Qubits
}
