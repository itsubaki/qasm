package resolver_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg/internal/resolver"
)

func TestResolve_qubitIDs(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
		{
			name: "qubitParameterSize",
			decl: `def dim(qubit t) -> int { U(pi,0,pi) t; return 2; }
				def f(qubit b, qubit[2] a) {}
				qubit[2] q;`,
			call: `qubit aux; dim(aux); f(aux,q);`,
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
			call: "U(float[64](uint[2](b)),0,0) q[0];",
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0},
			},
		},
		{
			name: "bitVectorToFloat",
			decl: "bit[4] b; float[32] theta=uint[4](b); qubit q;",
			call: "rx(theta) q;",
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "singleBitConversions",
			decl: "bit[2] b; bit[1] a = b[0]; bit c = a; bit[1] d = c; qubit q;",
			call: "rx(uint[1](d)) q;",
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

		result, err := resolver.Resolve(circuit)
		if err != nil {
			t.Errorf("%s: Resolve(%q): %v", c.name, text, err)
			continue
		}

		ops := result.Ops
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

func TestResolve_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "unsizedShiftInSkippedBranch",
			text: `uint a = 2; if (false) { a <<= 1; }`,
			want: "explicit uint width",
		},
		{
			name: "unsizedRegisterCast",
			text: `bit[2] b = "01"; int a = int(b);`,
			want: "explicit int width",
		},
		{
			name: "implicitConstantTruncation",
			text: `const int n = 2.9;`,
			want: "explicit cast",
		},
		{
			name: "callInArraySize",
			text: `def size() -> int { return 1; } array[int, size()] a;`,
			want: "constant expression",
		},
		{
			name: "runtimeQubitParameter",
			text: `def f(int n, qubit[n] q) {}`,
			want: "constant expression",
		},
		{
			name: "temporaryWordAfterTwoSlices",
			text: `def f(mutable array[bit,2] a){} uint[4] v=3; if(false){f(v[0:3][1:2]);}`,
			want: "requires an array reference",
		},
		{
			name: "temporarySelectionInBitwiseExpression",
			text: `uint[4] v=3; if(false){int n=int((v[0][0] & bit(1))[0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "scalarAfterWordView",
			text: `uint[4] v=3; if(false){int n=int((~v)[0][0:0][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "indexFloatSum",
			text: `float num=2.0; if(false){int n=int((num+num)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexUnaryBool",
			text: `if(false){int n=int((!false)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexFloatingMod",
			text: `float num=2.0; if(false){int n=int(mod(num,1)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexComparison",
			text: `int num=1; if(false){int n=int((num==1)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexNestedFloat",
			text: `def f(float num)->int{return int((-(num+1.0))[0]);}`,
			want: "cannot index",
		},
		{
			name: "wordThirdIndex",
			text: `uint[2] v=3; if(false){int n=int(v[0][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "wordSliceScalarIndex",
			text: `uint[2] v=3; if(false){int n=int(v[0:1][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "wordArrayScalarIndex",
			text: `array[int[2],1] v; if(false){int n=int(v[0][0][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "floatSubscript",
			text: `float v=1.0; if(false){int n=int(v[0]);}`,
			want: "cannot index",
		},
		{
			name: "unsizedIntegerSubscript",
			text: `int v=1; if(false){int n=int(v[0]);}`,
			want: "cannot index",
		},
		{
			name: "integerLiteralSubscript",
			text: `if(false){int n=int(3[0]);}`,
			want: "cannot index",
		},
		{
			name: "unreachableBooleanSubscript",
			text: `def f(bool v)->int{return int(v[0]);}`,
			want: "cannot index",
		},
		{
			name: "scalarAfterEnd",
			text: `end; float v=1.0; int n=int(v[0]);`,
			want: "cannot index",
		},
		{
			name: "readonlyScalarCell",
			text: `def f(readonly array[int,2] a){} array[int,2] v; if(false){f(v[0]);}`,
			want: "requires an array reference",
		},
		{
			name: "readonlyWordSlice",
			text: `def f(readonly array[bit,2] a){} uint[2] v=1; if(false){f(v[0:1]);}`,
			want: "requires an array reference",
		},
		{
			name: "readonlyTemporaryRegister",
			text: `def f(readonly array[bit,2] a){} if(false){f("01");}`,
			want: "requires an array reference",
		},
		{
			name: "readonlyScalarAfterEnd",
			text: `def stop()->int{end;} def f(int n,readonly array[int,2] a){} array[int,2] v; f(stop(),v[0]);`,
			want: "requires an array reference",
		},
		{
			name: "switchScalarBitAgain",
			text: `bit[2] b; if(false){switch(int(b[0][0])){case 1{}}}`,
			want: "cannot index scalar bit",
		},
		{
			name: "switchWordAxes",
			text: `uint[2] b; if(false){switch(int(b[0:1,0:1])){case 1{}}}`,
			want: "expected one register index",
		},
		{
			name: "switchLiteralAxes",
			text: `if(false){switch(int("10"[0:1,0:1])){case 1{}}}`,
			want: "expected one register index",
		},
		{
			name: "switchBinaryAxes",
			text: `bit[2] b; if(false){switch(int((b & b)[0:1,0:1])){case 1{}}}`,
			want: "expected one register index",
		},
		{
			name: "switchCastIndex",
			text: `array[int,2] v; if(false){switch(int(v[{0,1}][0])){case 1{}}}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "readonlySetSkipped",
			text: `def f(readonly array[int,2] a){} array[int,2] v; if(false){f(v[{0,1}]);}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "readonlyAxesAfterEnd",
			text: `def stop()->int{end;} def f(int n,readonly array[int,2] a){} array[int,2] v; f(stop(),v[0:1,0:1]);`,
			want: "too many array indices",
		},
		{
			name: "readonlyCastAxes",
			text: `def f(readonly array[int,2] a){} array[int,2] v; if(false){f(array[int,2](v)[0:1,0:1]);}`,
			want: "too many array indices",
		},
		{
			name: "readonlyRegisterAxes",
			text: `def f(readonly array[bit,2] a){} bit[2] v; if(false){f(v[0:1,0:1]);}`,
			want: "expected one register index",
		},
		{
			name: "switchArraySet",
			text: `array[float,2] v; if(false){switch(v[{0,1}][0]){case 1{}}}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "switchExtraAxis",
			text: `array[float,2] v; if(false){switch(v[0:1,0]){case 1{}}}`,
			want: "too many array indices",
		},
		{
			name: "switchNestedIndex",
			text: `array[int,2] v; if(false){switch(1+v[0:1,0]){case 1{}}}`,
			want: "too many array indices",
		},
		{
			name: "andOne",
			text: `qubit q; bit b=1; b &= measure q; if(b){reset q;}`,
			want: "not statically known",
		},
		{
			name: "orZero",
			text: `qubit q; bit b=0; b |= measure q; if(b){reset q;}`,
			want: "not statically known",
		},
		{
			name: "xorZero",
			text: `qubit q; bit b=0; b ^= measure q; if(b){reset q;}`,
			want: "not statically known",
		},
		{
			name: "recursiveParameterSize",
			text: `def f(qubit a,qubit[f(a,a)] b)->int{return 1;} qubit[2] q; f(q[0],q[1:1]);`,
			want: "constant expression",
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
			text: `def f(int n, qubit[3] a) {} qubit[2] q; f(3, q);`,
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

		if _, err := resolver.Resolve(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Resolve(%q): error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}
