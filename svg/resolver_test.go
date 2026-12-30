package svg_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg"
)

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
			decl: `const bit a = true; const angle[1] b = angle[1](a); const int n = float(b);`,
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
			decl: `const angle[4] a = angle[4]("10_00"); const int n = float(a);`,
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
			decl: `const int n = int(bit[3](3));`,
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
			decl: `const int n = 2 ** (-1) * 4;`,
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
			decl: "const int n = 2.9;",
			want: want{
				Qubits: 2,
				Wires:  4,
			},
		},
		{
			name: "floatPrecision",
			decl: "const float[32] x = 16777217; const int n = x - 16777216 + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleAdditionWraps",
			decl: "const angle[2] a = pi; const int x = float(a + a); const int n = x + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleMultiplicationWraps",
			decl: "const angle[2] a = pi; const int x = float(a * 2); const int n = x + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleNegationWraps",
			decl: "const angle[2] a = pi; const int x = float(-a); const int n = x + 1;",
			want: want{
				Qubits: 4,
				Wires:  8,
			},
		},
		{
			name: "angleSubtractionWraps",
			decl: "const angle[2] a = pi; const int x = float(angle[2](0) - a); const int n = x + 1;",
			want: want{
				Qubits: 4,
				Wires:  8,
			},
		},
		{
			name: "anglePrecision",
			decl: "const angle[2] x = 0.9; const int n = float(x * 2);",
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

func TestNewLayout_resolution(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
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
			name: "singleBitRegisterIndex",
			decl: `bit[1] b; qubit q;`,
			call: `rx(int(b[0])) q;`,
			qubits: [][]ir.Qubit{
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
			call: "U(float[64](uint(b)),0,0) q[0];",
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0},
			},
		},
		{
			name: "bitVectorToFloat",
			decl: "bit[4] b; float[32] theta=uint(b); qubit q;",
			call: "rx(theta) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "singleBitConversions",
			decl: "bit[2] b; bit[1] a = b[0]; bit c = a; bit[1] d = c; qubit q;",
			call: "rx(uint(d)) q;",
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

func TestNewLayout_invalidResolution(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "recursiveParameterSize",
			text: `def f(qubit a,qubit[f(a,a)] b)->int{return 1;} qubit[2] q; f(q[0],q[1:1]);`,
			want: "recursion limit",
		},
		{
			name: "discardedReturnWidth",
			text: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b) -> int[dim(b)] { return 0; }
				qubit[2] q; f(q[1]);`,
			want: "constant expression",
		},
		{
			name: "usedReturnWidth",
			text: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b) -> int[dim(b)] { return 0; }
				qubit[2] q; int n = f(q[1]);`,
			want: "constant expression",
		},
		{
			name: "scalarParameterWidth",
			text: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b, int[dim(b)] n) {}
				qubit[2] q; f(q[1],dim(q[0]));`,
			want: "constant expression",
		},
		{
			name: "variableQubitSize",
			text: `int n=2; qubit[n] q;`,
			want: "constant expression",
		},
		{
			name: "variableBitSize",
			text: `int n=2; bit[n] b;`,
			want: "constant expression",
		},
		{
			name: "variableElementWidth",
			text: `int n=2; array[int[n],2] a;`,
			want: "constant expression",
		},
		{
			name: "variableCastWidth",
			text: `int n=2; uint v=uint[n](1);`,
			want: "constant expression",
		},
		{
			name: "variableParameterWidth",
			text: `def f(int n,int[n] a,qubit b){}`,
			want: "constant expression",
		},
		{
			name: "shortCircuitControl",
			text: `bool b; qubit[2] q; ctrl(int(true || b)) @ x q[0],q[1];`,
			want: "constant expression",
		},
		{
			name: "indirectControl",
			text: `int n=1; const int k=n; qubit[2] q; ctrl(k) @ x q[0],q[1];`,
			want: "constant expression",
		},
		{
			name: "staticBitVectorToFloat",
			text: `qubit q; rx(float("11")) q;`,
			want: "cannot convert bit",
		},
		{
			name: "runtimeScalarBitAngleWidth",
			text: `bit b; angle[2] a = angle[2](b);`,
			want: "width mismatch",
		},
		{
			name: "machineAngleSumToInteger",
			text: `angle a = pi; int n = int(a+a);`,
			want: "cannot convert angle",
		},
		{
			name: "aliasShadowsInteger",
			text: `int n=1; qubit[2] q; { let n=q[0]; x q[n]; }`,
			want: "got qubit",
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
			name: "singleBitRegisterOutOfRange",
			text: `bit[1] b; qubit q; rx(int(b[1])) q;`,
			want: "out of range",
		},
		{
			name: "scalarBoolIndex",
			text: `bool flag=true; qubit q; rx(flag[0]) q;`,
			want: "cannot index",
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
			name: "nonFiniteParameter",
			text: `qubit q; rx(1e308*2) q;`,
			want: "non-finite number",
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
			name: "invalidBuiltinArgument",
			text: "pow(sqrt(-1)) @ x $0;",
			want: "non-finite",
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
			name: "measuredCondition",
			text: `qubit q; bit b=measure q; if (b) { x q; }`,
			want: "not statically known",
		},
		{
			name: "runtimeSwitch",
			text: `input int k; qubit q; switch(k){case 1 { x q; }}`,
			want: "not statically known",
		},
		{
			name: "runtimeRange",
			text: `input int n; qubit q; for int i in [0:n] { x q; }`,
			want: "static number",
		},
		{
			name: "nestedExpansionLimit",
			text: `for int i in [1:101] { for int j in [1:100] {} }`,
			want: "expansion exceeds",
		},
		{
			name: "repeatedAssignmentTarget",
			text: `bit[2] a; a[{0,0}]="01";`,
			want: "duplicate assignment target",
		},
		{
			name: "measuredIndexAfterAssignment",
			text: `qubit[2] q; bit b=measure q[0]; int i=0; i+=int(b); x q[i];`,
			want: "static number",
		},
		{
			name: "whileLoop",
			text: `qubit q; while (true) { x q; }`,
			want: "while loops",
		},
		{
			name: "mutableQubitSize",
			text: `int n = 1; n = 2; qubit[n] q;`,
			want: "qubit size requires a constant expression",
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
			t.Errorf("%s: Compile(%q): %v", c.name, c.text, err)
			continue
		}

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: NewLayout(%q): error=%v, want containing %q", c.name, c.text, err, c.want)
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
