package resolver_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg/internal/resolver"
)

func TestResolve_operand(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
		{
			name: "complementPreservesBit",
			decl: `bit a; bit b; qubit q;`,
			call: `bool r=(~a)<b; rx(r) q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "bitwisePreservesBit",
			decl: `bit a; bit b; qubit q;`,
			call: `bool r=(a & b)<b; rx(r) q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "shiftPreservesBit",
			decl: `bit a; bit b; qubit q;`,
			call: `bool r=(a<<1)<b; rx(r) q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "wordSliceChainedNegativeIndex",
			decl: `const uint[4] v=5; qubit[2] q;`,
			call: `x q[int(v[0:1][-1])];`,
			qubits: [][]ir.Qubit{
				{1},
			},
		},
		{
			name: "indexedSignedAndAngle",
			decl: `const int[4] i=-1; const angle[4] a=pi; qubit[2] q;`,
			call: `x q[int(i[0][0])]; x q[uint[1](a[-1])];`,
			qubits: [][]ir.Qubit{
				{1},
				{0},
			},
		},
		{
			name: "wordAndArrayMeasurements",
			decl: `qubit[2] q; uint[4] v; array[bit,2,2] a;`,
			call: `v[-1]=measure q[0]; a[0]=measure q; a[0:1,1]=measure q;`,
			qubits: [][]ir.Qubit{
				{0},
				{0},
				{1},
				{0},
				{1},
			},
		},
		{
			name: "negativeMeasurementIndex",
			decl: `array[bit,2] a; qubit q;`,
			call: `a[-1]=measure q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "measuredArrayRetainsShape",
			decl: `qubit[2] q;`,
			call: `array[bit,2] a=measure q; bit b=a[-1]; a[-1]=measure q[0];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0},
			},
		},
		{
			name:   "vectorLogicalNot",
			decl:   `bit[2] b; qubit q;`,
			call:   `rx(!b) q;`,
			qubits: [][]ir.Qubit{{0}},
		},
		{
			name: "runtimeAngleBitwise",
			decl: `input angle[4] a; input angle[4] b; qubit q;`,
			call: `rx(~a) q; ry(a & b) q; rz(a | b) q; rx(a ^ b) q;`,
			qubits: [][]ir.Qubit{
				{0},
				{0},
				{0},
				{0},
			},
		},
		{
			name: "unsignedBitSelection",
			decl: `const uint[4] n=8; input uint[4] v; qubit[2] q;`,
			call: `x q[uint[1](n[0])]; rx(-v) q[0]; ry(uint[2](v[1:2])) q[1];`,
			qubits: [][]ir.Qubit{
				{1},
				{0},
				{1},
			},
		},
		{
			name: "unsignedNegativeBitSelection",
			decl: `const uint[4] n=5; input uint[4] v; qubit[2] q;`,
			call: `x q[uint[1](n[-1])]; rx(uint[1](v[-1] & "1")) q[0];`,
			qubits: [][]ir.Qubit{
				{1},
				{0},
			},
		},
		{
			name: "runtimeScalarBitComparison",
			decl: `bit a; bit b; qubit q;`,
			call: `bool result = a < b; rx(result) q;`,
			qubits: [][]ir.Qubit{
				{0},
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
			name: "angleDivision",
			decl: `angle[4] a; angle[4] b; uint[4] d; qubit q;`,
			call: `bit[4] half = bit[4](a/d); bit[4] ratio = bit[4](a/b); rx(a/d) q;`,
			qubits: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "runtimeShiftCount",
			decl: "bit[2] b; uint[2] n = uint[2](b); bit[2] v = b << n; qubit q;",
			call: "rx(uint[2](v)) q;",
			qubits: [][]ir.Qubit{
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

func TestResolve_invalidOperand(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "unknownLogicalOperand",
			text: `qubit[2] q; uint[2] a=0; a[0]=measure q[0]; x q[int(a||false)];`,
			want: "short-circuit",
		},
		{
			name: "unknownScalarBit",
			text: `qubit[2] q; uint[3] a=0; a[0]=measure q[0]; x q[int(bit(uint(a)))];`,
			want: "static number",
		},
		{
			name: "powerPlusBool",
			text: `def f(qubit q)->int{return 1;} qubit q; int k=(1**f(q))+true;`,
			want: "unexpected",
		},
		{
			name: "bitsPlusPower",
			text: `def f(qubit q)->int{return 1;} qubit q; int k="11"+(1**f(q));`,
			want: "unexpected",
		},
		{
			name: "powerAndFloat",
			text: `def f(qubit q)->int{return 1;} qubit q; int k=(uint[4](1)**f(q)) & 1.5;`,
			want: "unexpected",
		},
		{
			name: "runtimePowerIntegerWidth",
			text: `def f(qubit q)->int[3]{return 2;} qubit q; bit[3] b=bit[3](2**f(q));`,
			want: "integer to bit width mismatch",
		},
		{
			name: "shortCircuitCastWidth",
			text: `int n=2; bool b=true || int[n](1)==1;`,
			want: "constant expression",
		},
		{
			name: "shortCircuitFractionalWidth",
			text: `const bool b=false && int[2.5](1)==1;`,
			want: "expected an integer",
		},
		{
			name: "qubitParameterCastWidth",
			text: `def f(int n, qubit[int[n](1)] q){}`,
			want: "constant expression",
		},
		{
			name: "arrayParameterCastWidth",
			text: `def f(int n, readonly array[int,int[n](1)] a){}`,
			want: "constant expression",
		},
		{
			name: "runtimeAngleNegativeDivisor",
			text: `angle[4] a; float b=float(a/(-2));`,
			want: "negative angle divisor",
		},
		{
			name: "runtimePowerFloatBase",
			text: `def f(qubit a)->float{return 1.5;} qubit q; bit[3] b=bit[3](f(q)**2);`,
			want: "expected an integer",
		},
		{
			name: "runtimePowerFloatExponent",
			text: `def f(qubit a)->float{return 1.5;} qubit q; bit[3] b=bit[3](2**f(q));`,
			want: "expected an integer",
		},
		{
			name: "bitVectorComparedToNegative",
			text: `bit[2] b; bool k=b == -1;`,
			want: "unexpected uint and int64",
		},
		{
			name: "negativeComparedToBitVector",
			text: `bit[2] b; bool k= -1 != b;`,
			want: "unexpected int64 and uint",
		},
		{
			name: "scalarBitArgument",
			text: `bit b; qubit q; rx(b) q;`,
			want: "numeric argument",
		},
		{
			name: "bitSliceArgument",
			text: `bit[2] b; qubit q; rx(b[0:1]) q;`,
			want: "numeric argument",
		},
		{
			name: "scalarBitBuiltin",
			text: `bit b; float a=sin(b);`,
			want: "numeric argument",
		},
		{
			name: "vectorFloatCast",
			text: `bit[2] b; float f=float(b);`,
			want: "cannot convert bit",
		},
		{
			name: "scalarBitIndexedAgain",
			text: `bit[2] b; bool a=b[0][0];`,
			want: "cannot index",
		},
		{
			name: "scalarBitIndex",
			text: `bit b; qubit q; rx(b[0]) q;`,
			want: "cannot index",
		},
		{
			name: "bitArrayScalarIndex",
			text: `array[bit,2] a; bit b=a[0][0];`,
			want: "cannot index",
		},
		{
			name: "variableControl",
			text: `int n=1; qubit[2] q; ctrl(n) @ x q[0],q[1];`,
			want: "constant expression",
		},
		{
			name: "negativeControlExpression",
			text: `int n=2; qubit[2] q; negctrl(n-1) @ x q[0],q[1];`,
			want: "constant expression",
		},
		{
			name: "measurementSetIndex",
			text: `qubit[2] q; array[bit,2] a; a[{0,1}]=measure q;`,
			want: "set indexing",
		},
		{
			name: "boolOrdering",
			text: `input bool a; bool b=a<true;`,
			want: "unexpected",
		},
		{
			name: "bitPower",
			text: `bit b; float f=b**2;`,
			want: "exponentiation",
		},
		{
			name: "integerAngleDivision",
			text: `input int n; angle a; float f=n/a;`,
			want: "cannot divide",
		},
		{
			name: "scalarBitFloat",
			text: `bit b; float f=float(b);`,
			want: "to float",
		},
		{
			name: "angleBitwiseWidthMismatch",
			text: `input angle[3] a; input angle[4] b; qubit q; rx(a & b) q;`,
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
			text: `bit[2] b; array[int,2] n={1,0}; qubit q; rx(n[uint[2](b)+0.5]) q;`,
			want: "expected an integer",
		},
		{
			name: "floatingPointShiftCount",
			text: `bit[2] b; bit[2] v=b << (0.5+uint[2](b));`,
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
			name: "floatComplement",
			text: `float u; qubit q; rx(~u) q;`,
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
			name: "angleRatioWidth",
			text: `angle[4] a; angle[6] b; bit[4] ratio = bit[4](a/b);`,
			want: "width mismatch",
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
			name: "sizedShiftCount",
			text: `int[4] n; int[3] count; bit[3] result=bit[3](n << count);`,
			want: "width mismatch",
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
			text: `bit[4] b; bit[4] c = b ^ (uint[4](b)+1);`,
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
			text: `bit[2] b; bit[2] c = b >> sqrt(uint[2](b));`,
			want: "shift count",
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
			text: "bit[2] b; input int[2] n; bit[2] v = b ^ n;",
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
			name: "bitwiseWidthMismatch",
			text: `bit[4] a; bit[2] b; bit[4] c = a | b;`,
			want: "different sizes",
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
