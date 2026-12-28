package svg_test

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg"
)

func ExampleRender() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		def oracle(qubit[3] q) {}
		qubit[3] q; bit c;
		h q[0]; ctrl @ x q[0], q[1];
		barrier q; barrier q[0], q[2];
		oracle(q);
		measure q[0] -> c;
	`)
	if err != nil {
		panic(err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		panic(err)
	}

	diagram, err := svg.Render(layout, svg.DefaultConfig)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s ... %s", diagram[:4], diagram[len(diagram)-6:])

	// Output:
	// <svg ... </svg>
}

func TestRender_parameterLabels(t *testing.T) {
	circuit := &ir.Circuit{
		Qubits: []ir.Wire{
			{Name: "a"},
			{Name: "b"},
		},
		Ops: []ir.Op{
			&ir.Gate{
				Name:   "rx",
				Params: []float64{0.123456789},
				Qubits: []ir.Qubit{0},
			},
			&ir.Gate{
				Name:   "CX",
				Qubits: []ir.Qubit{0, 1},
			},
		},
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}

	diagram, err := svg.Render(layout, svg.DefaultConfig)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	for _, label := range []string{">RX(0.123456789)</text>", ">X</text>", "<circle"} {
		if !strings.Contains(diagram, label) {
			t.Errorf("Render: missing %q", label)
		}
	}

	var root struct {
		Rects []struct {
			X     int `xml:"x,attr"`
			Width int `xml:"width,attr"`
		} `xml:"rect"`
	}
	if err := xml.Unmarshal([]byte(diagram), &root); err != nil {
		t.Fatalf("Render: invalid XML: %v", err)
	}
	if len(root.Rects) != 3 {
		t.Fatalf("Render: got %d rectangles, want a background and two gates", len(root.Rects))
	}

	rotation, target := root.Rects[1], root.Rects[2]
	if rotation.Width <= svg.DefaultConfig.OpWidth || rotation.X+rotation.Width >= target.X {
		t.Errorf("Render: expected a wider rotation box with a gap before X, got %+v and %+v", rotation, target)
	}

	if got := circuit.Ops[1].(*ir.Gate); got.Name != "CX" || len(got.Modifiers) != 0 {
		t.Errorf("Render changed the original CX gate: %+v", got)
	}
}
