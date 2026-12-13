package optimizer_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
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
	cases := []struct {
		name        string
		funcs       []optimizer.OptimizeFunc
		want        bool
		wantVersion string
	}{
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
			want:        true,
			wantVersion: "AB",
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{}
		got, err := optimizer.OptimizeWith(circuit, c.funcs)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if got != c.want || circuit.Version != c.wantVersion {
			t.Errorf("%s: got=%v/%s, want=%v/%s", c.name, got, circuit.Version, c.want, c.wantVersion)
		}
	}
}

func TestOptimizeWith_invalid(t *testing.T) {
	cases := []struct {
		name        string
		funcs       []optimizer.OptimizeFunc
		want        bool
		wantVersion string
		wantErr     string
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
			wantErr: "test failure",
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{}
		got, err := optimizer.OptimizeWith(circuit, c.funcs)
		if c.wantErr == "" && err != nil || c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
			t.Errorf("%s: err=%v, want=%s", c.name, err, c.wantErr)
		}

		if got != c.want || circuit.Version != c.wantVersion {
			t.Errorf("%s: got=%v/%s, want=%v/%s", c.name, got, circuit.Version, c.want, c.wantVersion)
		}
	}
}

func TestOptimize_sharedScopes(t *testing.T) {
	cases := []struct {
		name   string
		source func() *ir.Circuit
		want   int64
	}{
		{
			name: "sharedExpression",
			source: func() *ir.Circuit {
				expr := &ir.BinaryExpr{
					Operator: "+",
					Left: &ir.Identifier{
						Name: "n",
					},
					Right: &ir.Literal{
						Value: int64(1),
					},
				}

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.Declaration{
							Name: "n",
							Type: ir.Type{
								Kind: "int",
							},
							Value: &ir.Literal{
								Value: int64(2),
							},
							Constant: true,
						},
						&ir.Declaration{
							Name: "result",
							Type: ir.Type{
								Kind: "int",
							},
							Value: expr,
						},
						&ir.Block{
							Body: []ir.Op{
								&ir.Declaration{
									Name: "n",
									Type: ir.Type{
										Kind: "int",
									},
									Value: &ir.Literal{
										Value: int64(5),
									},
									Constant: true,
								},
								&ir.Assignment{
									Target: &ir.Identifier{
										Name: "result",
									},
									Operator: "=",
									Value:    expr,
								},
							},
						},
					},
				}
			},
			want: 6,
		},
	}

	for _, c := range cases {
		circuit := c.source()
		before, err := ir.Clone(circuit)
		if err != nil {
			t.Fatal(err)
		}

		optimized, err := optimizer.Optimize(circuit)
		if err != nil {
			t.Fatal(err)
		}

		got, err := executor.Execute(optimized)
		if err != nil {
			t.Fatal(err)
		}

		if got.Variables["result"] != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got.Variables["result"], c.want)
		}

		if !reflect.DeepEqual(circuit, before) {
			t.Errorf("%s: shared input was modified", c.name)
		}
	}
}

func TestOptimize_convergence(t *testing.T) {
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
			t.Fatalf("%s: %v", c.name, err)
		}

		optimized, err := optimizer.Optimize(circuit)
		if err != nil {
			t.Fatal(err)
		}

		if literal, ok := optimized.Ops[len(optimized.Ops)-1].(*ir.Declaration).Value.(*ir.Literal); !ok || literal.Value != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, literal, c.want)
		}
	}
}
