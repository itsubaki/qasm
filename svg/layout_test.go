package svg_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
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
				array[bit,2] a;
				{ measure q[0] -> a[1]; }
				measure q[1] -> a[0];
				array[bit,2,2] data;
				data[0:1,1] = measure q;
				data[-1][-1] = measure ancilla;
				uint[4] v;
				v[1:2][-1] = measure q[0];
				v[2] = measure q[1];
				v[2][0] = measure ancilla;
				array[bit[2],2] bits;
				bits[1] = measure q;
				bits[1][0] = measure ancilla;
				array[bit[1],2] single;
				single[0] = measure r;
			`

	want := struct {
		Labels       []string
		Measurements []ir.Measurement
	}{
		Labels: []string{"ancilla", "q[0]", "q[1]", "r[0]", "flag", "c[0]", "c[1]", "a[0]", "a[1]", "data[1]", "data[3]", "v[2]", "bits[2]", "bits[3]", "single[0]"},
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
			{
				Qubits: []ir.Qubit{1},
				Clbits: []ir.Clbit{4},
			},
			{
				Qubits: []ir.Qubit{2},
				Clbits: []ir.Clbit{3},
			},
			{
				Qubits: []ir.Qubit{1},
				Clbits: []ir.Clbit{5},
			},
			{
				Qubits: []ir.Qubit{2},
				Clbits: []ir.Clbit{6},
			},
			{
				Qubits: []ir.Qubit{0},
				Clbits: []ir.Clbit{6},
			},
			{
				Qubits: []ir.Qubit{1},
				Clbits: []ir.Clbit{7},
			},
			{
				Qubits: []ir.Qubit{2},
				Clbits: []ir.Clbit{7},
			},
			{
				Qubits: []ir.Qubit{0},
				Clbits: []ir.Clbit{7},
			},
			{
				Qubits: []ir.Qubit{1},
				Clbits: []ir.Clbit{8},
			},
			{
				Qubits: []ir.Qubit{2},
				Clbits: []ir.Clbit{9},
			},
			{
				Qubits: []ir.Qubit{0},
				Clbits: []ir.Clbit{8},
			},
			{
				Qubits: []ir.Qubit{3},
				Clbits: []ir.Clbit{10},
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
			name: "bitRowIteration",
			decl: `qubit[3] q; array[bit,2,2] rows={"01","10"};`,
			call: `for bit[2] row in rows { x q[uint[2](row)]; }`,
			qubits: [][]ir.Qubit{
				{1},
				{2},
			},
		},
		{
			name: "forwardPartialSlice",
			decl: `
				qubit[4] q;
				def columns(readonly array[int,#dim=2] x) -> uint { return sizeof(x,1); }
				def forward(readonly array[int,#dim=2] a) -> uint { return columns(a[:]); }
				array[int,2,3] v;
			`,
			call: `x q[forward(v)];`,
			qubits: [][]ir.Qubit{
				{3},
			},
		},
		{
			name: "mixedControlCounts",
			decl: `qubit[3] q; def apply(readonly array[int,1] a, readonly array[int,#dim=1] b, qubit c, qubit d, qubit t) {
					ctrl(sizeof(a)) @ ctrl(sizeof(b)) @ U(pi,0,pi) c,d,t;
				}
				array[int,1] v;`,
			call: `x q[0:1]; apply(v,v,q[0],q[1],q[2]);`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0, 1, 2},
			},
		},
		{
			name: "bitArrayRotation",
			decl: `qubit[3] q; array[bit,4] a={true,false,false,true};`,
			call: `x q[popcount(rotl(a,1))];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "bitRowCount",
			decl: `qubit[3] q; array[bit,2,2] a={{true,false},{true,true}};`,
			call: `x q[popcount(a[1])];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "wordBitWidth",
			decl: `qubit[3] q; uint[4] a=3;`,
			call: `x q[sizeof(a[1])];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "switchArraySize",
			decl: `qubit[3] q; array[int,2] a;`,
			call: `switch(2){case sizeof(a){x q[1];}}`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "switchPopcount",
			decl: `qubit[3] q; const bit[3] b="110";`,
			call: `switch(2){case popcount(b){x q[2];}}`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "switchRotation",
			decl: `qubit[3] q; const uint[3] b=1;`,
			call: `switch(2){case rotl(b,1){x q[0];}}`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "switchCast",
			decl: `qubit[3] q; const int[3] a=1;`,
			call: `switch(1){case int[3](bit[3](a)){x q[2];}}`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "capturedSizeofWidth",
			decl: `qubit[3] q; array[int,3] a; const uint n=sizeof(a); uint[n] b=1;`,
			call: `if(true){const int n=2; bit[3] c=bit[3](b); x q[popcount(c)];}`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "sizeofSlice",
			decl: `qubit[3] q; array[int,2,4] a; const uint n=sizeof(a[0,1:2]);`,
			call: `x q[n];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "sizeofArgument",
			decl: `qubit[3] q; def width(readonly array[int,#dim=2] a)->uint{return sizeof(a,1);} array[int,2,1] a;`,
			call: `x q[width(a)];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "rotateAndCount",
			decl: `qubit[3] q; const bit[4] b=rotl("1001",1);`,
			call: `x q[popcount(b)];`,
			qubits: [][]ir.Qubit{
				{2},
			},
		},
		{
			name: "rotateRight",
			decl: `qubit[3] q; uint[3] a=2;`,
			call: `x q[rotr(a,1)];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "negativeAliasIndex",
			decl: "qubit[3] q; let a = q[0:1];",
			call: "x a[-1]; x q[-3]; x q[-1];",
			qubits: [][]ir.Qubit{
				{1},
				{0},
				{2},
			},
		},
		{
			name: "negativeIndexSet",
			decl: "qubit[3] q;",
			call: "x q[{-1,0}];",
			qubits: [][]ir.Qubit{
				{2},
				{0},
			},
		},
		{
			name: "negativeBitReadWrite",
			decl: "qubit[2] q; bit[3] b=\"000\";",
			call: "b[-1]=true; x q[int(b[-1])];",
			qubits: [][]ir.Qubit{
				{1},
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
		text := `include "stdgates.inc"; ` + c.decl + c.call
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, text, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("%s: NewLayout(%q): %v", c.name, text, err)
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

func TestNewLayout_controlledGateAlias(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "unitary",
			text: `gate CU(a,b,c,d) m,n {cu(a,b,c,d) m,n;} qubit[2] q; CU(1,2,3,4) q[0],q[1];`,
			want: "CU",
		},
		{
			name: "swap",
			text: `gate CSWAP c,m,n {cswap c,m,n;} qubit[3] q; CSWAP q[0],q[1],q[2];`,
			want: "SWAP",
		},
		{
			name: "rotation",
			text: `gate CRX(t) c,b {crx(t) c,b;} qubit[2] q; CRX(pi) q[0],q[1];`,
			want: "RX",
		},
		{
			name: "phase",
			text: `gate CP(t) c,b {cp(t) c,b;} qubit[2] q; CP(pi) q[0],q[1];`,
			want: "P",
		},
		{
			name: "hadamard",
			text: `gate CH c,b {ch c,b;} qubit[2] q; CH q[0],q[1];`,
			want: "H",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.text)
		if err != nil {
			t.Errorf("%s: Compile: %v", c.name, err)
			continue
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("%s: NewLayout: %v", c.name, err)
			continue
		}

		ops := layout.Ops()
		if len(ops) != 1 {
			t.Errorf("%s: got %d operations, want 1", c.name, len(ops))
			continue
		}

		gate := ops[0].(*ir.Gate)
		controls, err := gate.Controls()
		if err != nil || gate.Name != c.want || !slices.Equal(controls, []ir.Control{{Qubit: 0}}) {
			t.Errorf("%s: gate=%s controls=%v error=%v, want %s controlled by q[0]", c.name, gate.Name, controls, err, c.want)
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
		Layers:        4,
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

func TestNewLayout_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "eightDimensionalParameter",
			text: `def f(mutable array[int,1,1,1,1,1,1,1,1] a){}`,
			want: "array rank exceeds 7",
		},
		{
			name: "castIntToAngle",
			text: `int[4] i=1; if(false){angle[4](i);}`,
			want: "cannot cast int to angle",
		},
		{
			name: "skippedAssignmentWidth",
			text: `int[8] n=1; if(false){n="111";}`,
			want: "bit to integer width mismatch",
		},
		{
			name: "sizeofNegativeDimension",
			text: `array[int,2] a; sizeof(a,-1);`,
			want: "out of range",
		},
		{
			name: "rotateDistance",
			text: `rotr("01",true);`,
			want: "integer distance",
		},
		{
			name: "unknownWireExpression",
			text: `qubit[2] q;bit b=measure q[0];reset q[int(b)];`,
			want: "expression int(b) is not a static number",
		},
		{
			name: "scalarIndex",
			text: `qubit q; int j=1; if(j[0]){reset q;}`,
			want: "cannot index j",
		},
		{
			name: "conditionalEnd",
			text: `def stop(bit b,qubit a){if(b){end;}} qubit q; bit b=measure q; stop(b,q); reset q;`,
			want: "not statically known",
		},
		{
			name: "measuredLoopIndex",
			text: `qubit[2] q; bit[2] b="00"; b[0]=measure q[0]; for bit v in b {reset q[int(v)];}`,
			want: "static number",
		},
		{
			name: "duplicateMeasurementSource",
			text: `qubit[2] q; bit[2] b; b=measure q[{0,0}];`,
			want: "duplicate qubit",
		},
		{
			name: "duplicateDiscardedMeasurement",
			text: `qubit[2] q; measure q[{0,0}];`,
			want: "duplicate qubit",
		},
		{
			name: "duplicateReset",
			text: `qubit[2] q; reset q[{0,0}];`,
			want: "duplicate qubit",
		},
		{
			name: "duplicateBarrier",
			text: `qubit q; barrier q,q;`,
			want: "duplicate qubit",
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
			want: "invalid size",
		},
		{
			name: "fractionalSize",
			text: `qubit[1.5] q;`,
			want: "expected an integer",
		},
		{
			name: "dynamicSize",
			text: `input int n; qubit[n] q;`,
			want: "constant expression",
		},
		{
			name: "indexOutOfRange",
			text: `qubit[2] q; x q[2];`,
			want: "out of range",
		},
		{
			name: "negativeSetBeforeStart",
			text: `qubit[2] q; x q[{0,-3}];`,
			want: "out of range",
		},
		{
			name: "negativeIndexBeforeStart",
			text: `qubit[2] q; x q[-3];`,
			want: "out of range",
		},
		{
			name: "indexedScalar",
			text: `qubit q; x q[0];`,
			want: "cannot index scalar qubit",
		},
		{
			name: "broadcastMismatch",
			text: `qubit[2] q; qubit[1] r; ctrl @ x q, r;`,
			want: "size mismatch",
		},
		{
			name: "duplicateOperand",
			text: `qubit[2] q; ctrl @ x q[0], q[0];`,
			want: "duplicate gate operand",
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
			want: "bit destination",
		},
		{
			name: "nonBitAssignment",
			text: `qubit q; int c; c = measure q;`,
			want: "bit destination",
		},
		{
			name: "zeroStep",
			text: `qubit[2] q; x q[0:0:1];`,
			want: "step must not be zero",
		},
		{
			name: "outOfBounds",
			text: `qubit[1] q; nop q[1];`,
			want: "register index",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`include "stdgates.inc"; ` + c.text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: NewLayout(%q): error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}

func TestNewLayout_gateParameterCount(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name: "missingCUParameters",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "CU",
					Qubits: []ir.Qubit{0, 1},
				}},
			},
			want: "CU expects 4 parameters",
		},
		{
			name: "missingMixedCaseCUParameters",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "cU",
					Qubits: []ir.Qubit{0, 1},
				}},
			},
			want: "cU expects 4 parameters",
		},
		{
			name: "missingCRXParameters",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "CRX",
					Qubits: []ir.Qubit{0, 1},
				}},
			},
			want: "CRX expects 1 parameters",
		},

		{
			name: "extraControlledTarget",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}, {Name: "c"}},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{0, 1, 2},
						Modifiers: []ir.Modifier{{
							Kind:  ir.Ctrl,
							Count: 1,
						}},
					},
				},
			},
			want: "x expects 1 operands, got 2",
		},
		{
			name: "missingRotationAngle",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "rx",
					Qubits: []ir.Qubit{0},
				}},
			},
			want: "rx expects 1 parameters",
		},
		{
			name: "extraTarget",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "x",
					Qubits: []ir.Qubit{0, 1},
				}},
			},
			want: "x expects 1 operands",
		},
		{
			name: "missingUnitaryParameters",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "cu",
					Qubits: []ir.Qubit{0, 1},
				}},
			},
			want: "cu expects 4 parameters",
		},
		{
			name: "missingPhase",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops:    []ir.Op{&ir.Gate{Name: "gphase"}},
			},
			want: "gphase expects 1 parameters",
		},
		{
			name: "extraControlledParameter",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "x",
					Params: []float64{1},
					Qubits: []ir.Qubit{0, 1},
					Modifiers: []ir.Modifier{{
						Kind:  ir.Ctrl,
						Count: 1,
					}},
				}},
			},
			want: "x expects 0 parameters",
		},
		{
			name: "nestedRotation",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "a"}, {Name: "b"}},
				Ops: []ir.Op{&ir.Gate{
					Name:   "custom",
					Qubits: []ir.Qubit{0},
					Body: []ir.Op{&ir.Gate{
						Name:   "ry",
						Qubits: []ir.Qubit{0},
					}},
				}},
			},
			want: "ry expects 1 parameters",
		},
		{
			name: "missingPrimitiveParameters",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{Kind: "qubit"},
					},
					&ir.GateCall{
						Name:     "U",
						Operands: []ir.Expr{&ir.Identifier{Name: "q"}},
					},
				},
			},
			want: "U expects 3 parameters, got 0",
		},
		{
			name: "extraCustomParameter",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{Kind: "qubit"},
					},
					&ir.GateDefinition{
						Name:   "g",
						Qubits: []string{"a"},
					},
					&ir.GateCall{
						Name:     "g",
						Params:   []ir.Expr{&ir.Literal{Value: int64(2)}},
						Operands: []ir.Expr{&ir.Identifier{Name: "q"}},
					},
				},
			},
			want: "g expects 0 parameters, got 1",
		},
	}

	for _, c := range cases {
		if _, err := svg.NewLayout(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: NewLayout: error=%v, want containing %q", c.name, err, c.want)
		}
	}
}

func TestNewLayout_nilCircuit(t *testing.T) {
	want := "nil circuit"
	if _, err := svg.NewLayout(nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error=%v, want containing %q", err, want)
	}
}

func TestNewLayout_compositeGate(t *testing.T) {
	cases := []struct {
		name   string
		qubits []ir.Qubit
	}{
		{
			name:   "cx",
			qubits: []ir.Qubit{0, 1},
		},
		{
			name:   "cx",
			qubits: []ir.Qubit{0},
		},
		{
			name:   "gphase",
			qubits: []ir.Qubit{0},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Qubits: []ir.Wire{
				{Name: "a"},
				{Name: "b"},
			},
			Ops: []ir.Op{
				&ir.Gate{
					Name:   c.name,
					Qubits: c.qubits,
					Body:   []ir.Op{},
				},
			},
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("NewLayout(%s %v): %v", c.name, c.qubits, err)
			continue
		}

		if got := layout.Ops(); !reflect.DeepEqual(got, circuit.Ops) {
			t.Errorf("NewLayout(%s %v): expected unchanged composite gate, got %v", c.name, c.qubits, got)
		}
	}
}

func BenchmarkNewLayout_dynamicIndex(b *testing.B) {
	for _, size := range []int{16, 256, 1024} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			text := fmt.Sprintf(`include "stdgates.inc"; qubit[2] q; bit i;
				array[uint[3],%d] a={%s1}; i=measure q[0]; x q[int(a[int(i)]&1)];`,
				size, strings.Repeat("3,", size-1))
			circuit, err := compiler.Compile(text)
			if err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			for b.Loop() {
				if _, err := svg.NewLayout(circuit); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestNewLayout_declarationConversion(t *testing.T) {
	type want struct {
		Qubits int
		Wires  int
	}

	cases := []struct {
		name string
		decl string
		want want
	}{
		{
			name: "scalarBitAngleEncoding",
			decl: `const bit a = true; const angle[1] b = angle[1](a); const int n = int(float(b));`,
			want: want{
				Qubits: 3,
				Wires:  7,
			},
		},
		{
			name: "machineAngleSumWraps",
			decl: `const angle a = pi; const int n = int(float(a+a)) + 1;`,
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "bitConstantWidth",
			decl: `const bit[2] a = "11"; const uint[2] n = uint[2](a);`,
			want: want{
				Qubits: 3,
				Wires:  8,
			},
		},
		{
			name: "nestedBuiltins",
			decl: "const int n = mod(int(sqrt(25)), 3);",
			want: want{
				Qubits: 2,
				Wires:  4,
			},
		},
		{
			name: "staticShortCircuit",
			decl: `const int n = int(true || (1 / 0 == 0));`,
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleFromBitstring",
			decl: `const angle[4] a = angle[4]("10_00"); const int n = int(float(a));`,
			want: want{
				Qubits: 3,
				Wires:  6,
			},
		},
		{
			name: "intFromBool",
			decl: `const int n = int(bool(3));`,
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "intFromBits",
			decl: `const int n = uint[3](bit[3](3));`,
			want: want{
				Qubits: 3,
				Wires:  6,
			},
		},
		{
			name: "unsignedPlusInteger",
			decl: `const uint[4] a = 2; const int n = a + 1;`,
			want: want{
				Qubits: 3,
				Wires:  6,
			},
		},
		{
			name: "negativeExponent",
			decl: `const int n = int(2 ** (-1) * 4);`,
			want: want{
				Qubits: 2,
				Wires:  4,
			},
		},
		{
			name: "signedWidth",
			decl: "const int[2] n = 5;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "unsignedWidth",
			decl: "const uint[2] n = 5;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "signedExtension",
			decl: "const int[2] x = 3; const int n = x + 2;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "negativeWrap",
			decl: "const int[2] n = -3;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "integerFromFloat",
			decl: "const int n = int(2.9);",
			want: want{
				Qubits: 2,
				Wires:  4,
			},
		},
		{
			name: "floatPrecision",
			decl: "const float[32] x = 16777217; const int n = int(x - 16777216 + 1);",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleAdditionWraps",
			decl: "const angle[2] a = pi; const int x = int(float(a + a)); const int n = x + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleMultiplicationWraps",
			decl: "const angle[2] a = pi; const int x = int(float(a * 2)); const int n = x + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleNegationWraps",
			decl: "const angle[2] a = pi; const int x = int(float(-a)); const int n = x + 1;",
			want: want{
				Qubits: 4,
				Wires:  8,
			},
		},
		{
			name: "angleSubtractionWraps",
			decl: "const angle[2] a = pi; const int x = int(float(angle[2](0.0) - a)); const int n = x + 1;",
			want: want{
				Qubits: 4,
				Wires:  8,
			},
		},
		{
			name: "anglePrecision",
			decl: "const angle[2] x = 0.9; const int n = int(float(x * 2));",
			want: want{
				Qubits: 3,
				Wires:  6,
			},
		},
		{
			name: "unusedBool",
			decl: "bool flag = 1; const int n = 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "variableWidth",
			decl: "const int w = 2; const int[w] n = 5;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "fullWidth",
			decl: "const int[64] n = 3;",
			want: want{
				Qubits: 3,
				Wires:  6,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.decl + " qubit[n] q; bit[n] c;")
		if err != nil {
			t.Errorf("%s: Compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: Execute: %v", c.name, err)
			continue
		}

		if got := len(result.Qubits["q"]); got != c.want.Qubits {
			t.Errorf("%s: execution qubits=%d, want=%d", c.name, got, c.want.Qubits)
		}

		layout, err := svg.NewLayout(circuit)
		if err != nil {
			t.Errorf("%s: NewLayout: %v", c.name, err)
			continue
		}

		if got := len(layout.Wires); got != c.want.Wires {
			t.Errorf("%s: wires=%d, want=%d", c.name, got, c.want.Wires)
		}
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
