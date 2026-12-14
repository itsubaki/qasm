package svg_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/svg"
)

func ExampleNewLayout() {
	circuit, err := compiler.Compile(`include "stdgates.inc"; qubit[2] q; bit c; h q[0]; measure q[1] -> c;`)
	if err != nil {
		panic(err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		panic(err)
	}

	for _, wire := range layout.Wires {
		fmt.Println(wire.Label())
	}

	// Output:
	// q[0]
	// q[1]
	// c
}

func TestNewLayout_wires(t *testing.T) {
	cases := []struct {
		text         string
		want         []string
		measurements []ir.Measurement
	}{
		{
			text: `
				include "stdgates.inc";
				bit flag;
				const int n = 1 + 1;
				qubit ancilla;
				qubit[n] q;
				bit[n] c;
				qubit[1] r;
				h q[0];
				measure ancilla -> flag;
				measure q -> c;
			`,
			want: []string{"ancilla", "q[0]", "q[1]", "r[0]", "flag", "c[0]", "c[1]"},
			measurements: []ir.Measurement{
				{
					Qubits: []ir.Qubit{0},
					Clbits: []ir.Clbit{0},
				},
				{
					Qubits: []ir.Qubit{1},
					Clbits: []ir.Clbit{1},
				},
				{
					Qubits: []ir.Qubit{2},
					Clbits: []ir.Clbit{2},
				},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("Compile(%q): %v", c.text, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("NewLayout(%q): %v", c.text, err)
			continue
		}

		var labels []string
		for _, wire := range layout.Wires {
			labels = append(labels, wire.Label())
		}

		if !slices.Equal(labels, c.want) {
			t.Errorf("wires=%v, want=%v", labels, c.want)
			continue
		}

		ops := layout.Ops()
		if len(ops) != len(c.measurements)+1 || len(layout.Layers) != len(c.measurements)+1 {
			t.Errorf("unexpected measurement operations or layers: %+v", layout.Layers)
			continue
		}

		for i, want := range c.measurements {
			measurement, ok := ops[i+1].(*ir.Measurement)
			if !ok {
				t.Errorf("operation[%d]=%T, want=*ir.Measurement", i+1, ops[i+1])
				continue
			}

			if !reflect.DeepEqual(*measurement, want) {
				t.Errorf("measurement[%d]=%+v, want=%+v", i, measurement, want)
			}

			if !layout.Layers[i+1].Wires[4+int(want.Clbits[0])] {
				t.Errorf("measurement[%d] missing classical wire", i)
			}
		}
	}
}

func TestNewLayout_broadcast(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
		{
			name: "registers",
			decl: "qubit[2] c; qubit[2] target;",
			call: "ctrl @ x c, target;",
			qubits: [][]ir.Qubit{
				{0, 2},
				{1, 3},
			},
		},
		{
			name: "scalar target",
			decl: "qubit[2] c; qubit target;",
			call: "ctrl @ x c, target;",
			qubits: [][]ir.Qubit{
				{0, 2},
				{1, 2},
			},
		},
		{
			name: "scalar control",
			decl: "qubit c; qubit[2] target;",
			call: "negctrl @ x c, target;",
			qubits: [][]ir.Qubit{
				{0, 1},
				{0, 2},
			},
		},
		{
			name: "alias and slice",
			decl: "qubit[4] q; let a = q[0:1];",
			call: "ctrl @ x a, q[{2,3}];",
			qubits: [][]ir.Qubit{
				{0, 2},
				{1, 3},
			},
		},
		{
			name: "constant indices",
			decl: "const int n = 2; qubit[n+1] q;",
			call: "ctrl(n) @ x q[0], q[n-1], q[n];",
			qubits: [][]ir.Qubit{
				{0, 1, 2},
			},
		},
		{
			name: "descending slice",
			decl: "qubit[3] q;",
			call: "h q[2:-1:0];",
			qubits: [][]ir.Qubit{
				{2},
				{1},
				{0},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.decl + c.call)
		if err != nil {
			t.Errorf("Compile(%q): %v", `include "stdgates.inc"; `+c.decl+c.call, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("NewLayout(%q): %v", `include "stdgates.inc"; `+c.decl+c.call, err)
			continue
		}

		ops := layout.Ops()
		if len(ops) != len(c.qubits) {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(ops), len(c.qubits))
			continue
		}

		for i, op := range ops {
			if !slices.Equal(op.QubitIDs(), c.qubits[i]) {
				t.Errorf("%s: operation[%d] qubits=%v, want=%v", c.name, i, op.QubitIDs(), c.qubits[i])
			}
		}
	}
}

func TestNewLayout_layers(t *testing.T) {
	cases := []struct {
		text         string
		want         []int
		controlWires []int
	}{
		{
			text: `
				include "stdgates.inc";
				qubit[3] q; bit[2] c;
				h q[0]; h q[1];
				ctrl @ negctrl @ x q[0], q[1], q[2];
				h q[0]; h q[1];
				barrier q;
				measure q[0]; measure q[1];
				h q[2];
				measure q[0] -> c[0]; measure q[1] -> c[1];
			`,
			want:         []int{2, 1, 2, 1, 2, 1, 1, 1},
			controlWires: []int{0, 1, 2},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("Compile(%q): %v", c.text, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("NewLayout(%q): %v", c.text, err)
			continue
		}

		var counts []int
		for _, layer := range layout.Layers {
			counts = append(counts, len(layer.Ops))
		}

		if !slices.Equal(counts, c.want) {
			t.Errorf("layer operation counts=%v, want=%v", counts, c.want)
			continue
		}

		for _, wire := range c.controlWires {
			if !layout.Layers[1].Wires[wire] {
				t.Errorf("controlled layer is missing wire %d", wire)
			}
		}
	}
}

func TestNewLayout_gphase(t *testing.T) {
	cases := []struct {
		text     string
		names    []string
		controls []ir.Control
	}{
		{
			text:  `ctrl @ gphase(pi/2) q[0];`,
			names: []string{"P"},
		},
		{
			text:  `ctrl(2) @ gphase(pi/2) q[0], q[1];`,
			names: []string{"P"},
			controls: []ir.Control{
				{
					Qubit: 0,
				},
			},
		},
		{
			text:  `negctrl @ gphase(pi/2) q[1];`,
			names: []string{"X", "P", "X"},
		},
		{
			text:  `negctrl @ ctrl @ gphase(pi/2) q[0], q[1];`,
			names: []string{"P"},
			controls: []ir.Control{
				{
					Qubit:    0,
					Negative: true,
				},
			},
		},
		{
			text:  `ctrl @ negctrl @ gphase(pi/2) q[0], q[1];`,
			names: []string{"X", "P", "X"},
			controls: []ir.Control{
				{
					Qubit: 0,
				},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`qubit[2] q; gphase(pi/4); ` + c.text)
		if err != nil {
			t.Errorf("Compile(%q): %v", `qubit[2] q; gphase(pi/4); `+c.text, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("NewLayout(%q): %v", `qubit[2] q; gphase(pi/4); `+c.text, err)
			continue
		}
		if !slices.Equal(layout.GlobalPhases, []string{"gphase(pi/4)"}) {
			t.Errorf("%s: phases=%v", c.text, layout.GlobalPhases)
			continue
		}

		var names []string
		for _, op := range layout.Ops() {
			gate := op.(*ir.Gate)
			names = append(names, gate.Name)
			if gate.Name != "P" {
				continue
			}

			if controls, err := gate.Controls(); err != nil || !reflect.DeepEqual(controls, c.controls) {
				t.Errorf("%s: controls=%v, want=%v, error=%v", c.text, controls, c.controls, err)
			}
		}

		if !slices.Equal(names, c.names) {
			t.Errorf("%s: gates=%v, want=%v", c.text, names, c.names)
		}
	}
}

func TestNewLayout_resolved(t *testing.T) {
	cases := []struct {
		circuit           *ir.Circuit
		wantLayers        int
		wantClassicalWire int
		wantPhases        []string
	}{
		{
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
					{
						Name: "r",
					},
				},
				Clbits: []ir.Wire{
					{
						Name: "c",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "gphase",
						Params: []float64{0.5},
					},
					&ir.Gate{
						Name:   "X",
						Qubits: []ir.Qubit{0, 1},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.NegCtrl,
								Count: 1,
							},
						},
					},
					&ir.Barrier{},
					&ir.Reset{
						Qubits: []ir.Qubit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{1},
						Clbits: []ir.Clbit{0},
					},
				},
			},
			wantLayers:        3,
			wantClassicalWire: 2,
			wantPhases:        []string{"gphase(0.5)"},
		},
	}

	for _, c := range cases {
		layout, err := svg.NewLayout(c.circuit)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if len(layout.Layers) != c.wantLayers {
			t.Errorf("layers=%d, want=%d", len(layout.Layers), c.wantLayers)
			continue
		}

		if !layout.Layers[c.wantLayers-1].Wires[c.wantClassicalWire] {
			t.Errorf("missing classical wire %d", c.wantClassicalWire)
		}

		if !slices.Equal(layout.GlobalPhases, c.wantPhases) {
			t.Errorf("phases=%v, want=%v", layout.GlobalPhases, c.wantPhases)
		}

		if len(c.circuit.Ops[2].(*ir.Barrier).Qubits) != 0 || len(c.circuit.Ops) != 5 {
			t.Error("layout changed the input circuit")
		}
	}
}

func TestNewLayout_scopeAndEnd(t *testing.T) {
	cases := []struct {
		text string
		want [][]ir.Qubit
	}{
		{
			text: `include "stdgates.inc"; qubit q; { qubit q; x q; } h q; end; x q;`,
			want: [][]ir.Qubit{
				{1},
				{0},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("unexpected compile error: %v", err)
			continue
		}

		original, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("unexpected compile error: %v", err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("unexpected layout error: %v", err)
			continue
		}

		ops := layout.Ops()
		if len(ops) != len(c.want) {
			t.Errorf("operations=%d, want=%d", len(ops), len(c.want))
			continue
		}

		for i, op := range ops {
			if !slices.Equal(op.QubitIDs(), c.want[i]) {
				t.Errorf("operation[%d] qubits=%v, want=%v", i, op.QubitIDs(), c.want[i])
			}
		}

		if !ir.Equal(circuit, original) {
			t.Error("layout changed the input circuit")
		}
	}
}

func TestNewLayout_invalid(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `qubit[0] q;`,
			want: "register size",
		},
		{
			text: `qubit[-1] q;`,
			want: "register size",
		},
		{
			text: `qubit[1.5] q;`,
			want: "static integer",
		},
		{
			text: `input int n; qubit[n] q;`,
			want: "static number",
		},
		{
			text: `qubit[2] q; x q[2];`,
			want: "out of range",
		},
		{
			text: `qubit[2] q; x q[-1];`,
			want: "out of range",
		},
		{
			text: `qubit q; x q[0];`,
			want: "register index",
		},
		{
			text: `qubit[2] q; qubit[1] r; ctrl @ x q, r;`,
			want: "size mismatch",
		},
		{
			text: `qubit[2] q; ctrl @ x q[0], q[0];`,
			want: "duplicate qubit",
		},
		{
			text: `const int n = 0; qubit[2] q; ctrl(n) @ x q[0], q[1];`,
			want: "control count",
		},
		{
			text: `const int n = 1; qubit[3] q; ctrl(n) @ x q[0], q[1], q[2];`,
			want: "expects 2 operands",
		},
		{
			text: `const int n = 3; qubit[2] q; ctrl(n) @ x q[0], q[1];`,
			want: "control count",
		},
		{
			text: `qubit[2] q; bit c; c = measure q;`,
			want: "measurement size mismatch",
		},
		{
			text: `qubit[2] q; bit c = measure q;`,
			want: "measurement size mismatch",
		},
		{
			text: `qubit q; int c = measure q;`,
			want: "measurement target",
		},
		{
			text: `qubit q; int c; c = measure q;`,
			want: "undefined register",
		},
		{
			text: `qubit[2] q; x q[0:0:1];`,
			want: "register range",
		},
		{
			text: `qubit q; if (true) { x q; }`,
			want: "unsupported SVG operation",
		},
		{
			text: `qubit q; while (true) { x q; }`,
			want: "unsupported SVG operation",
		},
		{
			text: `int n = 1; n = 2; qubit[n] q;`,
			want: "classical assignments",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.text)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error=%v, want containing %q", c.text, err, c.want)
		}
	}
}

func TestNewLayout_invalidCircuit(t *testing.T) {
	cases := []struct {
		circuit *ir.Circuit
		want    string
	}{
		{
			circuit: nil,
			want:    "nil circuit",
		},
	}

	for _, c := range cases {
		if _, err := svg.NewLayout(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("error=%v, want containing %q", err, c.want)
		}
	}
}

func TestNewLayout_nopAndUnaryPlus(t *testing.T) {
	const text = `
        qubit[+2] q;
        nop; nop q, q[0], $8, $8;
        U(+pi, 0, 0) q[+1];
    `
	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		wires   int
		want    int
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			wires: 3,
			want:  1,
		},
		{
			name: "resolved",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return lowering.Lower(circuit)
			},
			wires: 3,
			want:  1,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		input, err := c.prepare(circuit)
		if err != nil {
			t.Errorf("%s: prepare: %v", c.name, err)
			continue
		}

		layout, err := svg.NewLayout(input)
		if err != nil {
			t.Errorf("%s: layout: %v", c.name, err)
			continue
		}

		if len(layout.Wires) != c.wires {
			t.Errorf("%s: wires=%d, want=%d", c.name, len(layout.Wires), c.wires)
		}

		if len(layout.Ops()) != c.want {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(layout.Ops()), c.want)
		}

		if _, err := svg.Render(layout, svg.DefaultConfig); err != nil {
			t.Errorf("%s: render: %v", c.name, err)
		}
	}
}

func TestNewLayout_invalidNopIndex(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "outOfBounds",
			text: `qubit q; nop q[1];`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := svg.NewLayout(circuit); err == nil {
			t.Errorf("%s: expected invalid index", c.name)
		}
	}
}
