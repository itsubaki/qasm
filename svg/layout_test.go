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

func TestNewLayout(t *testing.T) {
	type want struct {
		Labels       []string
		Measurements []ir.Measurement
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "classicalAndQuantumWires",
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
			want: want{
				Labels: []string{"ancilla", "q[0]", "q[1]", "r[0]", "flag", "c[0]", "c[1]"},
				Measurements: []ir.Measurement{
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
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("%s: NewLayout(%q): %v", c.name, c.text, err)
			continue
		}

		var labels []string
		for _, wire := range layout.Wires {
			labels = append(labels, wire.Label())
		}

		if !slices.Equal(labels, c.want.Labels) {
			t.Errorf("%s: wires=%v, want=%v", c.name, labels, c.want.Labels)
			continue
		}

		ops := layout.Ops()
		if len(ops) != len(c.want.Measurements)+1 || len(layout.Layers) != len(c.want.Measurements)+1 {
			t.Errorf("%s: unexpected measurement operations or layers: %+v", c.name, layout.Layers)
			continue
		}

		for i, expected := range c.want.Measurements {
			measurement, ok := ops[i+1].(*ir.Measurement)
			if !ok {
				t.Errorf("%s: operation[%d]=%T, want=*ir.Measurement", c.name, i+1, ops[i+1])
				continue
			}

			if !reflect.DeepEqual(*measurement, expected) {
				t.Errorf("%s: measurement[%d]=%+v, want=%+v", c.name, i, measurement, expected)
			}

			if !layout.Layers[i+1].Wires[4+int(expected.Clbits[0])] {
				t.Errorf("%s: measurement[%d] missing classical wire", c.name, i)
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
	type want struct {
		OpsPerLayer  []int
		ControlWires []int
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "parallelGatesAndMeasurements",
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
			want: want{
				OpsPerLayer:  []int{2, 1, 2, 1, 2, 1, 1, 1},
				ControlWires: []int{0, 1, 2},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("%s: NewLayout(%q): %v", c.name, c.text, err)
			continue
		}

		var counts []int
		for _, layer := range layout.Layers {
			counts = append(counts, len(layer.Ops))
		}

		if !slices.Equal(counts, c.want.OpsPerLayer) {
			t.Errorf("%s: layer operation counts=%v, want=%v", c.name, counts, c.want.OpsPerLayer)
			continue
		}

		for _, wire := range c.want.ControlWires {
			if !layout.Layers[1].Wires[wire] {
				t.Errorf("%s: controlled layer is missing wire %d", c.name, wire)
			}
		}
	}
}

func TestNewLayout_gphase(t *testing.T) {
	type want struct {
		Names    []string
		Controls []ir.Control
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "controlled",
			text: `ctrl @ gphase(pi/2) q[0];`,
			want: want{
				Names: []string{"P"},
			},
		},
		{
			name: "doubleControl",
			text: `ctrl(2) @ gphase(pi/2) q[0], q[1];`,
			want: want{
				Names: []string{"P"},
				Controls: []ir.Control{
					{
						Qubit: 0,
					},
				},
			},
		},
		{
			name: "negativeControl",
			text: `negctrl @ gphase(pi/2) q[1];`,
			want: want{
				Names: []string{"X", "P", "X"},
			},
		},
		{
			name: "negativeThenPositive",
			text: `negctrl @ ctrl @ gphase(pi/2) q[0], q[1];`,
			want: want{
				Names: []string{"P"},
				Controls: []ir.Control{
					{
						Qubit:    0,
						Negative: true,
					},
				},
			},
		},
		{
			name: "positiveThenNegative",
			text: `ctrl @ negctrl @ gphase(pi/2) q[0], q[1];`,
			want: want{
				Names: []string{"X", "P", "X"},
				Controls: []ir.Control{
					{
						Qubit: 0,
					},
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

			if controls, err := gate.Controls(); err != nil || !reflect.DeepEqual(controls, c.want.Controls) {
				t.Errorf("%s: controls=%v, want=%v, error=%v", c.text, controls, c.want.Controls, err)
			}
		}

		if !slices.Equal(names, c.want.Names) {
			t.Errorf("%s: gates=%v, want=%v", c.text, names, c.want.Names)
		}
	}
}

func TestNewLayout_resolved(t *testing.T) {
	type want struct {
		Layers        int
		ClassicalWire int
		Phases        []string
	}

	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    want
	}{
		{
			name: "resolvedCircuit",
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
			want: want{
				Layers:        3,
				ClassicalWire: 2,
				Phases:        []string{"gphase(0.5)"},
			},
		},
	}

	for _, c := range cases {
		layout, err := svg.NewLayout(c.circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if len(layout.Layers) != c.want.Layers {
			t.Errorf("%s: layers=%d, want=%d", c.name, len(layout.Layers), c.want.Layers)
			continue
		}

		if !layout.Layers[c.want.Layers-1].Wires[c.want.ClassicalWire] {
			t.Errorf("%s: missing classical wire %d", c.name, c.want.ClassicalWire)
		}

		if !slices.Equal(layout.GlobalPhases, c.want.Phases) {
			t.Errorf("%s: phases=%v, want=%v", c.name, layout.GlobalPhases, c.want.Phases)
		}

		if len(c.circuit.Ops[2].(*ir.Barrier).Qubits) != 0 || len(c.circuit.Ops) != 5 {
			t.Errorf("%s: layout changed the input circuit", c.name)
		}
	}
}

func TestNewLayout_scopeAndEnd(t *testing.T) {
	cases := []struct {
		name string
		text string
		want [][]ir.Qubit
	}{
		{
			name: "shadowedQubitAndEnd",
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
			t.Errorf("%s: unexpected compile error: %v", c.name, err)
			continue
		}

		original, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: unexpected compile error: %v", c.name, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("%s: unexpected layout error: %v", c.name, err)
			continue
		}

		ops := layout.Ops()
		if len(ops) != len(c.want) {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(ops), len(c.want))
			continue
		}

		for i, op := range ops {
			if !slices.Equal(op.QubitIDs(), c.want[i]) {
				t.Errorf("%s: operation[%d] qubits=%v, want=%v", c.name, i, op.QubitIDs(), c.want[i])
			}
		}

		if !ir.Equal(circuit, original) {
			t.Errorf("%s: layout changed the input circuit", c.name)
		}
	}
}

func TestNewLayout_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "zeroSize",
			text: `qubit[0] q;`,
			want: "register size",
		},
		{
			name: "negativeSize",
			text: `qubit[-1] q;`,
			want: "register size",
		},
		{
			name: "fractionalSize",
			text: `qubit[1.5] q;`,
			want: "static integer",
		},
		{
			name: "dynamicSize",
			text: `input int n; qubit[n] q;`,
			want: "static number",
		},
		{
			name: "indexOutOfRange",
			text: `qubit[2] q; x q[2];`,
			want: "out of range",
		},
		{
			name: "negativeIndex",
			text: `qubit[2] q; x q[-1];`,
			want: "out of range",
		},
		{
			name: "indexedScalar",
			text: `qubit q; x q[0];`,
			want: "register index",
		},
		{
			name: "broadcastMismatch",
			text: `qubit[2] q; qubit[1] r; ctrl @ x q, r;`,
			want: "size mismatch",
		},
		{
			name: "duplicateOperand",
			text: `qubit[2] q; ctrl @ x q[0], q[0];`,
			want: "duplicate qubit",
		},
		{
			name: "zeroControls",
			text: `const int n = 0; qubit[2] q; ctrl(n) @ x q[0], q[1];`,
			want: "control count",
		},
		{
			name: "extraOperand",
			text: `const int n = 1; qubit[3] q; ctrl(n) @ x q[0], q[1], q[2];`,
			want: "expects 2 operands",
		},
		{
			name: "excessiveControls",
			text: `const int n = 3; qubit[2] q; ctrl(n) @ x q[0], q[1];`,
			want: "control count",
		},
		{
			name: "assignmentWidth",
			text: `qubit[2] q; bit c; c = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "declarationWidth",
			text: `qubit[2] q; bit c = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "nonBitMeasurement",
			text: `qubit q; int c = measure q;`,
			want: "measurement target",
		},
		{
			name: "nonBitAssignment",
			text: `qubit q; int c; c = measure q;`,
			want: "undefined register",
		},
		{
			name: "zeroStep",
			text: `qubit[2] q; x q[0:0:1];`,
			want: "register range",
		},
		{
			name: "conditional",
			text: `qubit q; if (true) { x q; }`,
			want: "unsupported SVG operation",
		},
		{
			name: "whileLoop",
			text: `qubit q; while (true) { x q; }`,
			want: "unsupported SVG operation",
		},
		{
			name: "classicalAssignment",
			text: `int n = 1; n = 2; qubit[n] q;`,
			want: "classical assignments",
		},
		{
			name: "outOfBounds",
			text: `qubit q; nop q[1];`,
			want: "register index",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.text)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %s: error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}

func TestNewLayout_invalidCircuit(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name:    "nilCircuit",
			circuit: nil,
			want:    "nil circuit",
		},
	}

	for _, c := range cases {
		if _, err := svg.NewLayout(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error=%v, want containing %q", c.name, err, c.want)
		}
	}
}

func TestNewLayout_nopAndUnaryPlus(t *testing.T) {
	type want struct {
		Wires int
		Ops   int
	}

	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		want    want
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			want: want{
				Wires: 3,
				Ops:   1,
			},
		},
		{
			name: "resolved",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return lowering.Lower(circuit)
			},
			want: want{
				Wires: 3,
				Ops:   1,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
        qubit[+2] q;
        nop; nop q, q[0], $8, $8;
        U(+pi, 0, 0) q[+1];
    `)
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

		if len(layout.Wires) != c.want.Wires {
			t.Errorf("%s: wires=%d, want=%d", c.name, len(layout.Wires), c.want.Wires)
		}

		if len(layout.Ops()) != c.want.Ops {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(layout.Ops()), c.want.Ops)
		}

		if _, err := svg.Render(layout, svg.DefaultConfig); err != nil {
			t.Errorf("%s: render: %v", c.name, err)
		}
	}
}
