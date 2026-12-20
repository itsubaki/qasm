package optimizer_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func ExampleOptimize() {
	circuit := &ir.Circuit{
		Qubits: []ir.Wire{
			{
				Name: "q",
			},
		},
		Ops: []ir.Op{
			&ir.Gate{
				Name:   "h",
				Qubits: []ir.Qubit{0},
			},
			&ir.Gate{
				Name:   "h",
				Qubits: []ir.Qubit{0},
			},
		},
	}

	optimized, err := optimizer.Optimize(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(len(circuit.Ops), len(optimized.Ops))

	// Output:
	// 2 0
}

func TestOptimize_invalid(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
	}{
		{
			name: "nil",
		},
		{
			name: "nilOperation",
			circuit: &ir.Circuit{
				Ops: []ir.Op{nil},
			},
		},
		{
			name: "qubitOutOfBounds",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{0},
					},
				},
			},
		},
	}

	for _, c := range cases {
		got, err := optimizer.Optimize(c.circuit)
		if err == nil {
			t.Errorf("%s: expected error", c.name)
		}

		if got != nil {
			t.Errorf("%s: got=%v, want=nil", c.name, got)
		}
	}
}

func TestOptimizeWith(t *testing.T) {
	type want struct {
		Changed bool
		Version string
		Err     string
	}

	cases := []struct {
		name  string
		funcs []optimizer.OptimizeFunc
		want  want
	}{
		{
			name: "errorStopsPasses",
			funcs: []optimizer.OptimizeFunc{
				func(circuit *ir.Circuit) (bool, error) {
					return false, fmt.Errorf("test failure")
				},
				func(circuit *ir.Circuit) (bool, error) {
					circuit.Version += "B"
					return true, nil
				},
			},
			want: want{
				Err: "test failure",
			},
		},
		{
			name: "empty",
		},
		{
			name: "runsEveryPass",
			funcs: []optimizer.OptimizeFunc{
				func(circuit *ir.Circuit) (bool, error) {
					circuit.Version += "A"
					return true, nil
				},
				func(circuit *ir.Circuit) (bool, error) {
					circuit.Version += "B"
					return false, nil
				},
			},
			want: want{
				Changed: true,
				Version: "AB",
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{}

		got, err := optimizer.OptimizeWith(circuit, c.funcs)
		if c.want.Err == "" && err != nil || c.want.Err != "" && (err == nil || !strings.Contains(err.Error(), c.want.Err)) {
			t.Errorf("%s: err=%v, want=%s", c.name, err, c.want.Err)
		}

		if got != c.want.Changed || circuit.Version != c.want.Version {
			t.Errorf("%s: got=%v/%s, want=%v/%s", c.name, got, circuit.Version, c.want.Changed, c.want.Version)
		}
	}
}

func TestOptimize(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   int64
	}{
		{
			name:   "constantChain",
			source: `const int a = 1 + 2; const int b = a + 3; int result = b + 4;`,
			want:   10,
		},
		{
			name:   "typedConstantChain",
			source: `const int width = 1 + 2; const int[width] a = 7; int result = a;`,
			want:   -1,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		optimized, err := optimizer.Optimize(circuit)
		if err != nil {
			t.Errorf("%s: optimizer.Optimize: %v", c.name, err)
			continue
		}

		if literal, ok := optimized.Ops[len(optimized.Ops)-1].(*ir.Declaration).Value.(*ir.Literal); !ok || literal.Value != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, literal, c.want)
		}
	}
}
