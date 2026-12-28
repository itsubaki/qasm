package svg

import (
	"fmt"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/ir"
)

type gateDisplay struct {
	standardTarget bool
	phaseTarget    bool
	params         string
	swap           bool
}

type Layout struct {
	Wires        []ir.Wire `json:"wires"`
	Layers       []Layer   `json:"layers"`
	GlobalPhases []string  `json:"globalPhases,omitempty"`
	numQubits    int
	names        map[string]bool
	keepCase     map[string]bool
	display      map[*ir.Gate]gateDisplay
}

func (l *Layout) wireIDs(op ir.Op) []int {
	var wires []int
	for _, id := range op.QubitIDs() {
		wires = append(wires, int(id))
	}

	if m, ok := op.(*ir.Measurement); ok {
		for _, id := range m.Clbits {
			wires = append(wires, l.numQubits+int(id))
		}
	}

	return wires
}

func (l *Layout) NewLayer(ops []ir.Op, separated ...bool) {
	layer := Layer{
		Wires:  make(map[int]bool),
		layout: l,
	}

	if len(separated) > 0 {
		layer.separated = separated[0]
	}

	for _, op := range ops {
		layer.Add(op)
	}

	l.Layers = append(l.Layers, layer)
}

func (l *Layout) Ops() []ir.Op {
	var ops []ir.Op
	for _, layer := range l.Layers {
		ops = append(ops, layer.Ops...)
	}

	return ops
}

func (l *Layout) gateLabel(g *ir.Gate) string {
	display := l.display[g]
	name := g.Name

	// Reserve P and X for the expansion of controlled gphase. If both
	// spellings are taken, identify the generated operation explicitly.
	if display.phaseTarget && l.names[name] {
		if lower := strings.ToLower(name); l.names[lower] {
			name += " [gphase]"
		} else {
			name = lower
		}
	} else if display.standardTarget && (l.names[name] || l.keepCase[name]) {
		name = strings.ToLower(name)
	}
	switch name {
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "rx", "ry", "rz",
		"p", "phase", "swap", "id", "u1", "u2", "u3":
		if upper := strings.ToUpper(name); !l.names[upper] && !l.keepCase[upper] {
			name = upper
		}
	}

	name = gateName(g, name)
	if params := display.params; params != "" {
		return name + "(" + params + ")"
	}

	if len(g.Params) == 0 {
		return name
	}

	params := make([]string, len(g.Params))
	for i, v := range g.Params {
		params[i] = fmt.Sprint(v)
	}

	return name + "(" + strings.Join(params, ",") + ")"
}

type Layer struct {
	Wires     map[int]bool `json:"wires"`
	Ops       []ir.Op      `json:"ops"`
	layout    *Layout
	separated bool
}

func (l *Layer) Add(op ir.Op) {
	for _, w := range l.layout.wireIDs(op) {
		l.Wires[w] = true
	}

	l.Ops = append(l.Ops, op)
}

func (l *Layer) Conflicts(cur ir.Op) bool {
	if l.separated {
		return true
	}

	for _, w := range l.layout.wireIDs(cur) {
		if l.Wires[w] {
			return true
		}
	}

	// Measurements must be in a separate layer from non-measurements.
	_, measurement := cur.(*ir.Measurement)
	for _, op := range l.Ops {
		if _, ok := op.(*ir.Measurement); ok != measurement {
			return true
		}
	}

	return false
}

// NewLayout allocates wires and layers a structured or resolved circuit IR.
// Register sizes, indices, and control counts must be statically known.
// Classical updates and runtime control flow are unsupported. Subroutine
// calls are drawn as boxes without evaluating their bodies.
func NewLayout(circuit *ir.Circuit) (*Layout, error) {
	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	r := newResolver(circuit)
	if err := r.resolve(circuit.Ops); err != nil {
		return nil, err
	}

	layout := &Layout{
		Wires:        slices.Concat(r.qubits, r.clbits),
		Layers:       []Layer{},
		GlobalPhases: r.phases,
		numQubits:    len(r.qubits),
		display:      r.display,
		names:        r.names,
		keepCase:     r.keepCase,
	}

	for _, cur := range r.ops {
		var separated bool
		switch op := cur.(type) {
		case *ir.Gate:
			controls, err := op.Controls()
			if err != nil {
				return nil, err
			}

			if len(op.Qubits) == len(controls) {
				return nil, fmt.Errorf("gate %q has no target", op.Name)
			}

			// Each multi-wire gate needs its own vertical connector.
			separated = len(op.Qubits) > 1
		case *subroutine, *ir.Barrier:
			separated = true
		case *ir.Measurement:
			separated = len(op.Clbits) > 0
		}

		if separated {
			layout.NewLayer([]ir.Op{cur}, true)
			continue
		}

		last := len(layout.Layers) - 1
		if last < 0 || layout.Layers[last].Conflicts(cur) {
			layout.NewLayer([]ir.Op{cur})
			continue
		}

		layout.Layers[last].Add(cur)
	}

	return layout, nil
}

// subroutine is a display box for a structured function call. It does not
// execute or inline the function body.
type subroutine struct {
	Name   string
	Qubits []ir.Qubit
}

func (s *subroutine) QubitIDs() []ir.Qubit {
	return s.Qubits
}
