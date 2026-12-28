package svg_test

import (
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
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
			decl: `const angle[4] a = angle[4]("10_00"); const int n = a;`,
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
			decl: "const angle[2] a = pi; const int x = a + a; const int n = x + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleMultiplicationWraps",
			decl: "const angle[2] a = pi; const int x = a * 2; const int n = x + 1;",
			want: want{
				Qubits: 1,
				Wires:  2,
			},
		},
		{
			name: "angleNegationWraps",
			decl: "const angle[2] a = pi; const int x = -a; const int n = x + 1;",
			want: want{
				Qubits: 4,
				Wires:  8,
			},
		},
		{
			name: "angleSubtractionWraps",
			decl: "const angle[2] a = pi; const int x = angle[2](0) - a; const int n = x + 1;",
			want: want{
				Qubits: 4,
				Wires:  8,
			},
		},
		{
			name: "anglePrecision",
			decl: "const angle[2] x = 0.9; const int n = x * 2;",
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
			decl: "const int w = 2; int[w] n = 5;",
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
