package svg_test

import (
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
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

		lowered, err := lowering.Lower(circuit)
		if err != nil {
			t.Errorf("%s: Lower: %v", c.name, err)
			continue
		}

		for name, input := range map[string]*ir.Circuit{
			"source":  circuit,
			"lowered": lowered,
		} {
			layout, err := svg.NewLayout(input)
			if err != nil {
				t.Errorf("%s: %s: NewLayout: %v", c.name, name, err)
				continue
			}

			if got := len(layout.Wires); got != c.want.Wires {
				t.Errorf("%s: %s wires=%d, want=%d", c.name, name, got, c.want.Wires)
			}
		}
	}
}

func TestNewLayout_invalidDeclarationWidth(t *testing.T) {
	cases := []struct {
		name string
		decl string
		want string
	}{
		{
			name: "zeroInt",
			decl: "const int[0] n = 5;",
			want: "unsupported integer width 0",
		},
		{
			name: "oversizedUint",
			decl: "const uint[65] n = 5;",
			want: "unsupported integer width 65",
		},
		{
			name: "float16",
			decl: "const float[16] n = 5;",
			want: "unsupported float width 16",
		},
		{
			name: "oversizedAngle",
			decl: "const angle[65] n = 5;",
			want: "unsupported angle width 65",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.decl + " qubit q;")
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, c.decl, err)
			continue
		}

		if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: NewLayout(%q): got=%v, want=%q", c.name, c.decl, err, c.want)
		}
	}
}
