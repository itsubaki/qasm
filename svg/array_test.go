package svg_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg"
)

func TestNewLayout_array(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
		{
			name: "bitArrayMeasurement",
			decl: `qubit[2] q; array[bit,2] dst;`,
			call: `array[bit,2] a = measure q; dst = measure q;`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
				{0},
				{1},
			},
		},
		{
			name: "bitArrayAndRegisterParameters",
			decl: `
				def readBits(bit[2] a, qubit b) {}
				def change(mutable array[bit,2] a, qubit b) {}
				qubit q;
				bit[2] bits;
				array[bit,2] a = bits;
			`,
			call: `bit[2] copy = a; readBits(a,q); change(bits,q);`,
			qubits: [][]ir.Qubit{
				{0},
				{0},
			},
		},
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
			name: "inferredArrayLength",
			decl: `def f(qubit a) -> int { U(pi,0,pi) a; return 1; } qubit[2] q;`,
			call: `array[int,f(q[0])] a={1}; x q[a[0]];`,
			qubits: [][]ir.Qubit{
				{0},
				{1},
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
			name: "arrayElementParameter",
			decl: "array[int,2] a = {0,1}; qubit q;",
			call: "rx(a[1]) q;",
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

func TestNewLayout_invalidArray(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "arrayInitializerElementType",
			text: `array[float,2] a = {1.9,2.1}; array[int,2] b = a;`,
			want: "array element type",
		},
		{
			name: "nestedArrayInitializerWidth",
			text: `array[int[4],2] a; array[int[8],1,2] b = {a};`,
			want: "width mismatch",
		},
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
			name: "raggedInferredDimension",
			text: `def f(qubit a) -> int { return 1; } qubit q; array[int,2,f(q)] a={{1},{1,2}};`,
			want: "array size mismatch",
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
			name: "invalidArrayElementWidth",
			text: `array[float[16],2] a;`,
			want: "unsupported float width 16",
		},
		{
			name: "arrayInBuiltinParameter",
			text: `qubit q; array[float,2] a; U(sin(a),0,0) q;`,
			want: "expected a number",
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
