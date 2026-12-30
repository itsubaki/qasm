package svg

import (
	"fmt"
	"slices"
	"strings"

	"github.com/itsubaki/qasm/internal/resolver"
	"github.com/itsubaki/qasm/ir"
)

type Layout struct {
	Wires        []ir.Wire `json:"wires"`
	Layers       []Layer   `json:"layers"`
	GlobalPhases []string  `json:"globalPhases,omitempty"`
	numQubits    int
	names        map[string]bool
	keepCase     map[string]bool
	display      map[*ir.Gate]resolver.GateDisplay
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

	if display.PhaseTarget && l.names[name] {
		if lower := strings.ToLower(name); l.names[lower] {
			name += " [gphase]"
		} else {
			name = lower
		}
	} else if display.StandardTarget && (l.names[name] || l.keepCase[name]) {
		name = strings.ToLower(name)
	}

	switch name {
	case "x", "y", "z", "h", "s", "sdg", "t", "tdg", "sx", "rx", "ry", "rz",
		"p", "phase", "swap", "id", "u1", "u2", "u3":
		if upper := strings.ToUpper(name); !l.names[upper] && !l.keepCase[upper] {
			name = upper
		}
	}

	name = modifiedName(g, name)
	if len(display.Params) > 0 {
		params := bindings(display.Values).expressionList(display.Params)
		return name + "(" + params + ")"
	}

	return name + numericParams(g)
}

func numericParams(g *ir.Gate) string {
	if len(g.Params) == 0 {
		return ""
	}

	params := make([]string, len(g.Params))
	for i, v := range g.Params {
		params[i] = fmt.Sprint(v)
	}

	return "(" + strings.Join(params, ",") + ")"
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
// Static branches and bounded for loops are expanded. Subroutine
// calls are drawn as boxes without evaluating their bodies.
func NewLayout(circuit *ir.Circuit, options ...Option) (*Layout, error) {
	r, err := resolver.Resolve(circuit, options...)
	if err != nil {
		return nil, err
	}

	layout := &Layout{
		Wires:  slices.Concat(r.Qubits, r.Clbits),
		Layers: []Layer{},

		numQubits: len(r.Qubits),
		display:   r.Display,
		names:     r.Names,
		keepCase:  r.KeepCase,
	}

	for _, phase := range r.Phases {
		layout.GlobalPhases = append(layout.GlobalPhases, phaseLabel(phase))
	}

	for _, cur := range r.Ops {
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

			separated = len(op.Qubits) > 1
		case *resolver.Subroutine:
			cur = &resolver.Subroutine{
				Name:   subroutineLabel(op),
				Qubits: op.Qubits,
			}
			separated = true
		case *ir.Barrier:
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
