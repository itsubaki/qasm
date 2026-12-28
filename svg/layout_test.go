package svg_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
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
	text := `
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
			`

	want := struct {
		Labels       []string
		Measurements []ir.Measurement
	}{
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
	}

	circuit, err := compiler.Compile(text)
	if err != nil {
		t.Fatalf("Compile(%q): %v", text, err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		t.Fatalf("NewLayout(%q): %v", text, err)
	}

	var labels []string
	for _, wire := range layout.Wires {
		labels = append(labels, wire.Label())
	}

	if !slices.Equal(labels, want.Labels) {
		t.Fatalf("wires=%v, want=%v", labels, want.Labels)
	}

	ops := layout.Ops()
	if len(ops) != len(want.Measurements)+1 || len(layout.Layers) != len(want.Measurements)+1 {
		t.Fatalf("unexpected measurement operations or layers: %+v", layout.Layers)
	}

	for i, expected := range want.Measurements {
		measurement, ok := ops[i+1].(*ir.Measurement)
		if !ok {
			t.Errorf("operation[%d]=%T, want=*ir.Measurement", i+1, ops[i+1])
			continue
		}

		if !reflect.DeepEqual(*measurement, expected) {
			t.Errorf("measurement[%d]=%+v, want=%+v", i, measurement, expected)
		}

		if !layout.Layers[i+1].Wires[4+int(expected.Clbits[0])] {
			t.Errorf("measurement[%d] missing classical wire", i)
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
			name: "arrayParameterWidthAndLength",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit[2] b, readonly array[int[dim(b[1])],dim(b[0])] a) {}
				qubit[2] q;`,
			call: `array[int[2],2] a; f(q,a);`,
			qubits: [][]ir.Qubit{
				{1},
				{0},
				{0, 1},
			},
		},
		{
			name: "arrayParameterRank",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b, readonly array[int,#dim=dim(b)] a) {}
				qubit[2] q;`,
			call: `array[int,1,1] a; f(q[1],a);`,
			qubits: [][]ir.Qubit{
				{1},
				{1},
			},
		},
		{
			name: "discardedReturnWidth",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b) -> int[dim(b)] { return 0; }
				qubit[2] q;`,
			call: `f(q[1]);`,
			qubits: [][]ir.Qubit{
				{1},
				{1},
			},
		},
		{
			name: "usedReturnWidth",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b) -> int[dim(b)] { return 0; }
				qubit[2] q;`,
			call: `int n = f(q[1]);`,
			qubits: [][]ir.Qubit{
				{1},
				{1},
			},
		},
		{
			name: "scalarParameterWidth",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b, int[dim(b)] n) {}
				qubit[2] q;`,
			call: `f(q[1],dim(q[0]));`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{1},
			},
		},
		{
			name: "qubitParameterSize",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b, qubit[dim(b)] a) {}
				qubit[2] q;`,
			call: `qubit aux; f(aux,q);`,
			qubits: [][]ir.Qubit{
				{2},
				{2, 0, 1},
			},
		},
		{
			name: "inferredArrayLength",
			decl: `def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit[2] q;`,
			call: `array[int,f(q[0])] a={1}; x q[a[0]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "runtimeIntegerArithmetic",
			decl: `int[2] v; const int[3] k=1; qubit q;`,
			call: `bit[3] b=bit[3](k+v); rx(k/(v+v)) q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "matchingArraySlice",
			decl: `def f(readonly array[int[2],2] a, qubit b) {} array[int[2],3] a; qubit q;`,
			call: `f(a[0:1],q);`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "arrayIndex",
			decl: `array[int,2] a={0,1}; qubit[2] q;`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "negativeArrayIndex",
			decl: `array[int,3] a={2,0,1}; qubit[3] q;`,
			call: `x q[a[-3]];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "arrayElementConversion",
			decl: `array[uint[2],2] a={0,5}; qubit[2] q;`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "arrayIndices",
			decl: `array[int,2,2] a={{0,1},{2,3}}; qubit[4] q;`,
			call: `x q[a[-1,0]]; x q[a[0][1]];`,
			qubits: [][]ir.Qubit{
				{2},
				{1},
			},
		},
		{
			name: "arraySliceCopy",
			decl: `array[int,2,2] a={{0,1},{2,3}}; array[int,2] b=a[1:-1:0,1]; qubit[4] q;`,
			call: `x q[b[0]]; x q[b[1]];`,
			qubits: [][]ir.Qubit{
				{3},
				{1},
			},
		},
		{
			name: "bitArrayIndex",
			decl: `array[bit[2],2] a={"01","10"}; qubit[3] q;`,
			call: `x q[int(a[1])];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "arraySize",
			decl: `array[int,2] a={1,2}; qubit[a[1]] q;`,
			call: `x q;`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "runtimeArrayIndex",
			decl: `def f(qubit a) -> int { U(pi,0,pi) a; return 1; } array[int,2] a={0,1}; qubit[2] q;`,
			call: `rx(a[f(q[1])]) q[0];`,
			qubits: [][]ir.Qubit{
				{1},
				{0},
			},
		},
		{
			name: "readonlyArray",
			decl: `def f(readonly array[int,2] a, qubit b) { U(a[0],0,0) b; } array[int,2] a={1,0}; qubit[2] q;`,
			call: `f(a,q[0]); x q[a[0]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "scalarBitIndex",
			decl: `bit b; qubit q;`,
			call: `rx(b[0]) q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "defaultArrayElement",
			decl: `array[int,2] a; qubit[2] q;`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "scalarBitArrayElement",
			decl: `array[bit,2] a={true,false}; qubit[2] q;`,
			call: `x q[int(a[0][0])];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "arrayCopyBeforeMutableSlice",
			decl: `def f(mutable array[int,1] v, qubit b) { v[0]=0; } array[int,2] a={1,0}; array[int,2] copy=a; qubit[2] q;`,
			call: `f(a[0:0],q[0]); x q[copy[0]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "staticAndDynamicElements",
			decl: `qubit[2] q; bit c=measure q[0]; array[int,2] a={int(c),1};`,
			call: `x q[a[1]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "arrayIndexQuantumCallOnce",
			decl: `def idx(qubit a) -> int { U(pi,0,pi) a; return 1; } array[int,2,2] a={{0,1},{1,0}}; qubit[2] q;`,
			call: `array[int,2] col=a[0:1,idx(q[0])]; rx(col[0]) q[1];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
			},
		},
		{
			name: "arrayTypeAndInitializerOrder",
			decl: "def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit[3] q;",
			call: "array[int[f(q[1])],f(q[0])] a = {f(q[2])};",
			qubits: [][]ir.Qubit{
				{1},
				{0},
				{2},
			},
		},
		{
			name: "dynamicBitArrayElementWidth",
			decl: "def f(qubit a) -> int { U(pi,0,pi) a; return 2; } qubit q;",
			call: "array[bit[f(q)],1] a; bit[2] b = a[0]; bit[2] c = b & a[0];",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "arrayDimensionBeforeMeasurement",
			decl: "def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit q;",
			call: "array[int,f(q)] a; bit c = measure q;",
			qubits: [][]ir.Qubit{
				{0},
				{0},
			},
		},
		{
			name: "standaloneBuiltin",
			decl: "def f(qubit a) -> float { U(pi,0,pi) a; return 1; } qubit q;",
			call: "sin(f(q)); cos(0);",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "measuredBitsToFloat",
			decl: "qubit[2] q; bit[2] b=measure q;",
			call: "U(float[64](b),0,0) q[0];",
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0},
			},
		},
		{
			name: "bitVectorToFloat",
			decl: "bit[4] b; float[32] theta=b; qubit q;",
			call: "rx(theta) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "singleBitConversions",
			decl: "bit[2] b; bit[1] a = b[0]; bit c = a; bit[1] d = c; qubit q;",
			call: "rx(d) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "runtimeShiftCount",
			decl: "bit[2] b; uint[2] n = uint[2](b); bit[2] v = b << n; qubit q;",
			call: "rx(v) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "arrayElementParameter",
			decl: "array[int,2] a = {0,1}; qubit q;",
			call: "rx(a[1]) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "measurementShadowsQubit",
			decl: "qubit q;",
			call: "{ bit q = measure q; }",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "measurementShadowsIndex",
			decl: "qubit[2] q; int i = 1;",
			call: "{ bit i = measure q[i]; }",
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "builtinIndex",
			decl: "qubit[2] q;",
			call: "x q[int(sqrt(1))];",
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "builtinEvaluatesBothQuantumArguments",
			decl: "def flip(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit[3] q;",
			call: "U(mod(flip(q[0]),flip(q[1])),0,0) q[2];",
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{2},
			},
		},
		{
			name: "quantumCallInParameter",
			decl: "def flip(qubit a) -> float { U(pi,0,pi) a; return 0; } qubit aux; qubit[2] q;",
			call: "U(sin(flip(aux)),0,0) q;",
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{2},
			},
		},
		{
			name: "negativeRange",
			decl: "qubit[4] q; let last = q[-2:-1];",
			call: "ctrl @ x q[0:1], last;",
			qubits: [][]ir.Qubit{
				{0, 2},
				{1, 3},
			},
		},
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
	text := `
				include "stdgates.inc";
				qubit[3] q; bit[2] c;
				h q[0]; h q[1];
				ctrl @ negctrl @ x q[0], q[1], q[2];
				h q[0]; h q[1];
				barrier q;
				measure q[0]; measure q[1];
				h q[2];
				measure q[0] -> c[0]; measure q[1] -> c[1];
			`

	want := struct {
		OpsPerLayer  []int
		ControlWires []int
	}{
		OpsPerLayer:  []int{2, 1, 2, 1, 2, 1, 1, 1},
		ControlWires: []int{0, 1, 2},
	}

	circuit, err := compiler.Compile(text)
	if err != nil {
		t.Fatalf("Compile(%q): %v", text, err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		t.Fatalf("NewLayout(%q): %v", text, err)
	}

	var counts []int
	for _, layer := range layout.Layers {
		counts = append(counts, len(layer.Ops))
	}

	if !slices.Equal(counts, want.OpsPerLayer) {
		t.Fatalf("layer operation counts=%v, want=%v", counts, want.OpsPerLayer)
	}

	for _, wire := range want.ControlWires {
		if !layout.Layers[1].Wires[wire] {
			t.Errorf("controlled layer is missing wire %d", wire)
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
	circuit := &ir.Circuit{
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
	}
	want := struct {
		Layers        int
		ClassicalWire int
		Phases        []string
	}{
		Layers:        3,
		ClassicalWire: 2,
		Phases:        []string{"gphase(0.5)"},
	}

	original, err := ir.Clone(circuit)
	if err != nil {
		t.Fatalf("ir.Clone: %v", err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}

	if len(layout.Layers) != want.Layers {
		t.Fatalf("layers=%d, want=%d", len(layout.Layers), want.Layers)
	}

	if !layout.Layers[want.Layers-1].Wires[want.ClassicalWire] {
		t.Errorf("missing classical wire %d", want.ClassicalWire)
	}

	if !slices.Equal(layout.GlobalPhases, want.Phases) {
		t.Errorf("phases=%v, want=%v", layout.GlobalPhases, want.Phases)
	}

	if !ir.Equal(circuit, original) {
		t.Error("layout changed the input circuit")
	}
}

func TestNewLayout_scopeAndEnd(t *testing.T) {
	text := `include "stdgates.inc"; qubit q; qubit r; { let q = r; x q; } h q; end; x q;`
	want := [][]ir.Qubit{{1}, {0}}

	circuit, err := compiler.Compile(text)
	if err != nil {
		t.Fatalf("unexpected compile error: %v", err)
	}

	original, err := ir.Clone(circuit)
	if err != nil {
		t.Fatalf("ir.Clone: %v", err)
	}

	layout, err := svg.NewLayout(circuit)
	if err != nil {
		t.Fatalf("unexpected layout error: %v", err)
	}

	ops := layout.Ops()
	if len(ops) != len(want) {
		t.Fatalf("operations=%d, want=%d", len(ops), len(want))
	}

	for i, op := range ops {
		if !slices.Equal(op.QubitIDs(), want[i]) {
			t.Errorf("operation[%d] qubits=%v, want=%v", i, op.QubitIDs(), want[i])
		}
	}

	if !ir.Equal(circuit, original) {
		t.Error("layout changed the input circuit")
	}
}

func TestNewLayout_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "arrayParameterSliceLength",
			text: `def f(readonly array[int,2] a, qubit b) {} array[int,3] a; qubit q; f(a[0:0],q);`,
			want: "array dimension mismatch",
		},
		{
			name: "arrayParameterDimensions",
			text: `def f(mutable array[int,2] a, qubit b) {} array[int,2,1] a; qubit q; f(a,q);`,
			want: "array rank mismatch",
		},
		{
			name: "arrayParameterExplicitRank",
			text: `def f(readonly array[int,#dim=2] a, qubit b) {} array[int,2] a; qubit q; f(a,q);`,
			want: "array rank mismatch",
		},
		{
			name: "arrayParameterElementType",
			text: `def f(readonly array[int,2] a, qubit b) {} array[float,2] a; qubit q; f(a,q);`,
			want: "array element type mismatch",
		},
		{
			name: "arrayParameterElementWidth",
			text: `def f(mutable array[int[4],2] a, qubit b) {} array[int[2],2] a; qubit q; f(a,q);`,
			want: "array element type mismatch",
		},
		{
			name: "defaultArrayCopyWidth",
			text: `array[uint[2],2] a; array[bit[3],2] b=a;`,
			want: "width mismatch",
		},
		{
			name: "indexComplementedScalar",
			text: `bit b; qubit q; rx((~b)[0]) q;`,
			want: "cannot index",
		},
		{
			name: "indexCastScalar",
			text: `bit b; qubit q; rx(bit(b)[0]) q;`,
			want: "cannot index",
		},
		{
			name: "floatingPointArrayIndex",
			text: `bit[2] b; array[int,2] n={1,0}; qubit q; rx(n[uint(b)+0.5]) q;`,
			want: "expected an integer",
		},
		{
			name: "floatingPointShiftCount",
			text: `bit[2] b; bit[2] v=b << (0.5+uint(b));`,
			want: "shift count",
		},
		{
			name: "integerSumWidth",
			text: `bit[2] b; int[2] v=int[2](b); bit[4] result=bit[4](v+v);`,
			want: "width mismatch",
		},
		{
			name: "integerSumWithConstantWidth",
			text: `int[2] v; const int[3] k=1; bit[2] result=bit[2](k+v);`,
			want: "width mismatch",
		},
		{
			name: "aliasShadowsInteger",
			text: `int n=1; qubit[2] q; { let n=q[0]; x q[n]; }`,
			want: "got qubit",
		},
		{
			name: "inferredArrayBound",
			text: `def f(qubit a) -> int { return 1; } qubit q; array[int,f(q)] a={1}; rx(a[1]) q;`,
			want: "out of range",
		},
		{
			name: "emptyArrayRuntimeIndex",
			text: `qubit q; bit b=measure q; array[int,0] a; rx(a[int(b)]) q;`,
			want: "out of range",
		},
		{
			name: "floatComplement",
			text: `float u; qubit q; rx(~u) q;`,
			want: "unexpected",
		},
		{
			name: "vectorLogicalNot",
			text: `bit[2] b; qubit q; rx(!b) q;`,
			want: "unexpected",
		},
		{
			name: "scalarBitSum",
			text: `bit u; bit v; qubit q; rx(u+v) q;`,
			want: "unexpected",
		},
		{
			name: "floatShift",
			text: `float u; qubit q; rx(u << 1) q;`,
			want: "unexpected",
		},
		{
			name: "arraySum",
			text: `array[int,2] a; qubit q; rx(a+1) q;`,
			want: "array",
		},
		{
			name: "floatToBitVector",
			text: `float u; bit[2] v=bit[2](u);`,
			want: "expected an integer",
		},
		{
			name: "angleToScalarBit",
			text: `angle[2] a; bit b=bit(a);`,
			want: "explicit width",
		},
		{
			name: "runtimeDivisionByZero",
			text: `float n; qubit q; rx(n/0) q;`,
			want: "division by zero",
		},
		{
			name: "runtimeModuloByZero",
			text: `int n; qubit q; rx(n%(2-2)) q;`,
			want: "division by zero",
		},
		{
			name: "runtimeBuiltinModZero",
			text: `float n; qubit q; rx(mod(n,0)) q;`,
			want: "division by zero",
		},
		{
			name: "raggedInferredDimension",
			text: `def f(qubit a) -> int { return 1; } qubit q; array[int,2,f(q)] a={{1},{1,2}};`,
			want: "array size mismatch",
		},
		{
			name: "sizedShiftCount",
			text: `int n; int[3] count; bit[3] result=bit[3](n << count);`,
			want: "width mismatch",
		},
		{
			name: "scalarIntegerIndex",
			text: `int i=1; qubit q; rx(i[4]) q;`,
			want: "cannot index",
		},
		{
			name: "runtimeScalarIndex",
			text: `input int i; qubit q; rx(i[0]) q;`,
			want: "cannot index",
		},
		{
			name: "scalarBitOutOfRange",
			text: `bit b; qubit q; rx(b[1]) q;`,
			want: "out of range",
		},
		{
			name: "arrayBitIndex",
			text: `bit b; array[int,2] a; qubit q; rx(a[b]) q;`,
			want: "expected an integer",
		},
		{
			name: "arrayFloatIndex",
			text: `float n; array[int,2] a; qubit q; rx(a[n]) q;`,
			want: "expected an integer",
		},
		{
			name: "arrayIndexOutOfRange",
			text: `array[int,2] a={0,1}; qubit q; rx(a[2]) q;`,
			want: "out of range",
		},
		{
			name: "arrayNegativeOutOfRange",
			text: `array[int,2] a; qubit q; rx(a[-3]) q;`,
			want: "out of range",
		},
		{
			name: "arrayRangeOutOfRange",
			text: `array[int,2] a; array[int,2] b=a[0:2];`,
			want: "out of range",
		},
		{
			name: "arrayTooManyIndices",
			text: `array[int,2] a; qubit q; rx(a[0,0]) q;`,
			want: "too many array indices",
		},
		{
			name: "arraySetIndex",
			text: `array[int,2] a; array[int,2] b=a[{0,1}];`,
			want: "set indexing",
		},
		{
			name: "shortArray",
			text: `array[int,2] a={1};`,
			want: "array size mismatch",
		},
		{
			name: "longArray",
			text: `array[int,1] a={1,2};`,
			want: "array size mismatch",
		},
		{
			name: "raggedArray",
			text: `array[int,2,2] a={{1,2},{3}};`,
			want: "array size mismatch",
		},
		{
			name: "arrayMissingAxis",
			text: `array[int,2,2] a={1,2};`,
			want: "expected array",
		},
		{
			name: "arrayExtraAxis",
			text: `array[int,2] a={{1},{2}};`,
			want: "expected scalar",
		},
		{
			name: "arrayCopyMismatch",
			text: `array[int,2] a; array[int,3] b=a;`,
			want: "array size mismatch",
		},
		{
			name: "negativeArrayDimension",
			text: `array[int,-1] a;`,
			want: "invalid size",
		},
		{
			name: "mutableArrayIndex",
			text: `def f(mutable array[int,2] a, qubit b) { a[0]=1; } array[int,2] a={0,1}; qubit[2] q; f(a,q[1]); x q[a[0]];`,
			want: "static number",
		},
		{
			name: "mutableSliceIndex",
			text: `def f(mutable array[int,1] v, qubit b) { v[0]=1; } array[int,2] a={0,1}; qubit[2] q; f(a[0:0],q[1]); x q[a[0]];`,
			want: "static number",
		},
		{
			name: "scalarBoolIndex",
			text: `bool flag=true; qubit q; rx(flag[0]) q;`,
			want: "cannot index",
		},
		{
			name: "sliceCopyMismatch",
			text: `array[int,3] a={0,1,2}; array[int,3] b=a[0:1];`,
			want: "array size mismatch",
		},
		{
			name: "arrayExtraIndex",
			text: `array[int,2] a={0,1}; qubit q; rx(a[0][0]) q;`,
			want: "cannot index",
		},
		{
			name: "arrayRowAsScalar",
			text: `array[int,2,2] a; int n=a[1];`,
			want: "expected scalar",
		},
		{
			name: "uninitializedFloat",
			text: `float[16] theta;`,
			want: "unsupported float width 16",
		},
		{
			name: "uninitializedInteger",
			text: `int[65] n;`,
			want: "unsupported integer width 65",
		},
		{
			name: "uninitializedAngle",
			text: `angle[65] a;`,
			want: "unsupported angle width 65",
		},
		{
			name: "dynamicFloatWidth",
			text: `bit[2] b; float[16] theta = float[16](b[0]);`,
			want: "unsupported float width 16",
		},
		{
			name: "bitVectorToScalar",
			text: `bit[2] b; bit flag = b;`,
			want: "expected scalar bit",
		},
		{
			name: "scalarToBitVector",
			text: `bit b; bit[2] v = b;`,
			want: "width 1",
		},
		{
			name: "measuredBitToVector",
			text: `qubit q; bit b=measure q; bit[3] v=bit[3](b);`,
			want: "width 1",
		},
		{
			name: "bitVectorAndIndexedBit",
			text: `bit[4] b; bit[4] c = b & b[0];`,
			want: "bit vector",
		},
		{
			name: "scalarOrBitVector",
			text: `bit flag; bit[4] b; bit[4] c = flag | b;`,
			want: "bit vector",
		},
		{
			name: "bitVectorXorArithmetic",
			text: `bit[4] b; bit[4] c = b ^ (uint(b)+1);`,
			want: "bit vector",
		},
		{
			name: "shiftByVector",
			text: `bit[2] b; bit[2] v = b << b;`,
			want: "shift count",
		},
		{
			name: "shiftByIndexedBit",
			text: `bit[2] b; bit[2] v = b >> b[0];`,
			want: "shift count",
		},
		{
			name: "qubitParameter",
			text: `qubit q; U(q,0,0) q;`,
			want: "expected a number",
		},
		{
			name: "indexedQubitParameter",
			text: `qubit[2] q; U(q[1],0,0) q[0];`,
			want: "expected a number",
		},
		{
			name: "hardwareParameter",
			text: `qubit q; U($0,0,0) q;`,
			want: "expected a number",
		},
		{
			name: "arrayParameter",
			text: `qubit q; array[int,2] a; rx(a) q;`,
			want: "expected a number",
		},
		{
			name: "arraySliceParameter",
			text: `qubit q; array[int,2] a; rx(a[0:1]) q;`,
			want: "expected a number",
		},
		{
			name: "arrayRowParameter",
			text: `array[int,2,2] a; gphase(a[0]);`,
			want: "expected a number",
		},
		{
			name: "nonFiniteParameter",
			text: `qubit q; rx(1e308*2) q;`,
			want: "non-finite number",
		},
		{
			name: "invalidArrayElementWidth",
			text: `array[float[16],2] a;`,
			want: "unsupported float width 16",
		},
		{
			name: "bitVectorAndNegatedBit",
			text: `bit[2] b; bit[2] c = b & !b[0];`,
			want: "bit vector",
		},
		{
			name: "shiftByComparison",
			text: `bit[2] b; bit[2] c = b << (b[0] == true);`,
			want: "shift count",
		},
		{
			name: "shiftByBuiltinFloat",
			text: `bit[2] b; bit[2] c = b >> sqrt(b);`,
			want: "shift count",
		},
		{
			name: "arrayInBuiltinParameter",
			text: `qubit q; array[float,2] a; U(sin(a),0,0) q;`,
			want: "expected a number",
		},
		{
			name: "duplicateInGateParam",
			text: `def f(qubit a, qubit b) -> float { return 0; } qubit q; U(f(q,q),0,0) q;`,
			want: "duplicate qubit",
		},
		{
			name: "duplicateInPhase",
			text: `def f(qubit a, qubit b) -> float { return 0; } qubit q; gphase(f(q,q));`,
			want: "duplicate qubit",
		},
		{
			name: "nestedCallInGateParam",
			text: `def f(qubit[2] a) -> float { return 0; } qubit q; rx(sin(f(q))) q;`,
			want: "qubit array size mismatch",
		},
		{
			name: "castAfterComplement",
			text: `bit[4] b = "1100"; uint[8] n = uint[8](~b);`,
			want: "width mismatch",
		},
		{
			name: "castAfterShift",
			text: `qubit[4] q; bit[4] b = measure q; uint[8] n = uint[8](b << 1);`,
			want: "width mismatch",
		},
		{
			name: "castAfterBitwiseAnd",
			text: `bit[4] b; int[8] n = int[8]("0101" & b);`,
			want: "width mismatch",
		},
		{
			name: "bitVectorAndInteger",
			text: "bit[2] b; bit[2] v = b & 1;",
			want: "bit vector",
		},
		{
			name: "integerOrMeasuredVector",
			text: "qubit[2] q; bit[2] b = measure q; bit[2] v = 1 | b;",
			want: "bit vector",
		},
		{
			name: "bitVectorXorRuntimeInteger",
			text: "bit[2] b; input int n; bit[2] v = b ^ n;",
			want: "bit vector",
		},
		{
			name: "negativeLeftShift",
			text: "bit[2] b; bit[2] v = b << -1;",
			want: "negative shift count",
		},
		{
			name: "negativeRightShift",
			text: "qubit[2] q; bit[2] b = measure q; const int[8] n = -2; bit[2] v = b >> n;",
			want: "negative shift count",
		},
		{
			name: "invalidBuiltinArgument",
			text: "pow(sqrt(-1)) @ x $0;",
			want: "non-finite",
		},
		{
			name: "bitwiseWidthMismatch",
			text: `bit[4] a; bit[2] b; bit[4] c = a | b;`,
			want: "different sizes",
		},
		{
			name: "qubitArgumentWidth",
			text: `def f(qubit[2] a) {} qubit[3] q; f(q);`,
			want: "qubit array size mismatch",
		},
		{
			name: "scalarArgumentAsRegister",
			text: `def f(qubit[1] a) {} qubit q; f(q);`,
			want: "qubit array size mismatch",
		},
		{
			name: "registerArgumentAsScalar",
			text: `def f(qubit a) {} qubit[1] q; f(q);`,
			want: "expected scalar qubit",
		},
		{
			name: "initializerQubitWidth",
			text: `def f(qubit[2] a) -> int { return 1; } qubit[3] q; int n = f(q);`,
			want: "qubit array size mismatch",
		},
		{
			name: "initializerDuplicate",
			text: `def f(qubit a, qubit b) -> int { return 1; } qubit q; int n = 1 + f(q, q);`,
			want: "duplicate qubit",
		},
		{
			name: "bitInitializerDuplicate",
			text: `def f(qubit a, qubit b) -> bit { return true; } qubit q; bit b = f(q, q);`,
			want: "duplicate qubit",
		},
		{
			name: "castFunctionResult",
			text: `def f(qubit a) -> uint[8] { return 1; } qubit q; bit[4] b = bit[4](f(q));`,
			want: "width mismatch",
		},
		{
			name: "parameterSizedRegisterMismatch",
			text: `def f(int n, qubit[n] a) {} qubit[2] q; f(3, q);`,
			want: "qubit array size mismatch",
		},
		{
			name: "castUninitializedInteger",
			text: `uint[8] a; bit[4] b = bit[4](a);`,
			want: "width mismatch",
		},
		{
			name: "castInputInteger",
			text: `input uint[8] a; bit[4] b = bit[4](a);`,
			want: "width mismatch",
		},
		{
			name: "castMeasuredRegister",
			text: `qubit[2] q; bit[2] a = measure q; uint[4] n = uint[4](a);`,
			want: "width mismatch",
		},
		{
			name: "castBitsToInteger",
			text: `bit[4] b = "1100"; uint[8] n = uint[8](b);`,
			want: "width mismatch",
		},
		{
			name: "castIntegerToBits",
			text: `uint[8] a = 3; bit[4] b = bit[4](a);`,
			want: "width mismatch",
		},
		{
			name: "castInInitializer",
			text: `int n = int[8]("1100");`,
			want: "width mismatch",
		},
		{
			name: "duplicateMeasurementTarget",
			text: `qubit[2] q; bit[2] b; b[{0,0}] = measure q;`,
			want: "duplicate measurement target",
		},
		{
			name: "overlappingConcat",
			text: `qubit[2] q; let a = q ++ q[0];`,
			want: "duplicate qubit",
		},
		{
			name: "emptyBitRange",
			text: `bit[2] b; qubit q; measure q -> b[1:0];`,
			want: "empty index set",
		},
		{
			name: "overlappingQubitArguments",
			text: `def f(qubit[2] a, qubit b) { nop a, b; } qubit[2] q; let last = q[1]; f(q, last);`,
			want: "duplicate qubit",
		},
		{
			name: "measureScalarIntoRegister",
			text: `qubit q; bit[1] b = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "measureRegisterIntoScalar",
			text: `qubit[1] q; bit b; b = measure q;`,
			want: "measurement size mismatch",
		},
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
		{
			name: "zeroInt",
			text: "const int[0] n = 5; qubit q;",
			want: "unsupported integer width 0",
		},
		{
			name: "oversizedUint",
			text: "const uint[65] n = 5; qubit q;",
			want: "unsupported integer width 65",
		},
		{
			name: "float16",
			text: "const float[16] n = 5; qubit q;",
			want: "unsupported float width 16",
		},
		{
			name: "oversizedAngle",
			text: "const angle[65] n = 5; qubit q;",
			want: "unsupported angle width 65",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %s: error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}

func TestNewLayout_nilCircuit(t *testing.T) {
	want := "nil circuit"
	if _, err := svg.NewLayout(nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error=%v, want containing %q", err, want)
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
