package svg_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg"
)

func TestNewLayout_operand(t *testing.T) {
	cases := []struct {
		name   string
		decl   string
		call   string
		qubits [][]ir.Qubit
	}{
		{
			name: "runtimeIntegerArithmetic",
			decl: `int[2] v; const int[3] k=1; qubit q;`,
			call: `bit[3] b=bit[3](k+v); rx(k/(v+v)) q;`,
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

func TestNewLayout_invalidOperand(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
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
			text: `int n; int[3] count; bit[3] result=bit[3](n << count);`,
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

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: NewLayout(%q): error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}
