package lowering_test

import (
	"errors"
	"math"
	"math/cmplx"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
)

func TestLower_nonStaticMixedGateReference(t *testing.T) {
	type want struct {
		Err   error
		State []complex128
	}

	cases := []struct {
		name   string
		effect ir.Op
		want   want
	}{
		{
			name: "primitive",
			effect: &ir.Gate{
				Name:   "x",
				Qubits: []ir.Qubit{0},
			},
			want: want{
				Err:   lowering.ErrNotStatic,
				State: []complex128{0, 0, 1, 0},
			},
		},
		{
			name: "composite",
			effect: &ir.Gate{
				Name:   "composite",
				Qubits: []ir.Qubit{0},
				Body: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{0},
					},
				},
			},
			want: want{
				Err:   lowering.ErrNotStatic,
				State: []complex128{0, 0, 1, 0},
			},
		},
		{
			name: "barrier",
			effect: &ir.Barrier{
				Qubits: []ir.Qubit{0},
			},
			want: want{
				Err:   lowering.ErrNotStatic,
				State: []complex128{1, 0, 0, 0},
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Qubits: []ir.Wire{
				{
					Name: "global",
				},
			},
			Ops: []ir.Op{
				&ir.FunctionDefinition{
					Name: "parameter",
					ReturnType: &ir.Type{
						Kind: "float",
					},
					Body: []ir.Op{
						c.effect,
						&ir.Return{
							Value: &ir.Literal{
								Value: float64(0),
							},
						},
					},
				},
				&ir.GateDefinition{
					Name:   "g",
					Qubits: []string{"p"},
					Body: []ir.Op{
						&ir.GateCall{
							Name: "U",
							Params: []ir.Expr{
								&ir.CallExpr{
									Name: "parameter",
								},
								&ir.Literal{
									Value: float64(0),
								},
								&ir.Literal{
									Value: float64(0),
								},
							},
							Operands: []ir.Expr{
								&ir.Identifier{
									Name: "p",
								},
							},
						},
					},
				},
				&ir.Declaration{
					Name: "q",
					Type: ir.Type{
						Kind: "qubit",
					},
				},
				&ir.GateCall{
					Name: "g",
					Operands: []ir.Expr{
						&ir.Identifier{
							Name: "q",
						},
					},
				},
			},
		}

		if err := ir.Validate(circuit); err != nil {
			t.Errorf("%s: validate: %v", c.name, err)
			continue
		}

		direct, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: direct execution: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(direct.Q.Amplitude(), c.want.State) {
			t.Errorf("%s: direct state=%v, want=%v", c.name, direct.Q.Amplitude(), c.want.State)
		}

		got, err := lowering.Lower(circuit)
		if !errors.Is(err, c.want.Err) {
			t.Errorf("%s: err=%v, want=%v", c.name, err, c.want.Err)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}
	}
}

func TestLower_mixedGatePhase(t *testing.T) {
	effect := &ir.Gate{
		Name:   "gphase",
		Params: []float64{math.Pi / 2},
	}
	want := []complex128{1i, 0, 0, 0}

	circuit := &ir.Circuit{
		Qubits: []ir.Wire{
			{
				Name: "global",
			},
		},
		Ops: []ir.Op{
			&ir.FunctionDefinition{
				Name: "parameter",
				ReturnType: &ir.Type{
					Kind: "float",
				},
				Body: []ir.Op{
					effect,
					&ir.Return{
						Value: &ir.Literal{
							Value: float64(0),
						},
					},
				},
			},
			&ir.GateDefinition{
				Name:   "g",
				Qubits: []string{"p"},
				Body: []ir.Op{
					&ir.GateCall{
						Name: "U",
						Params: []ir.Expr{
							&ir.CallExpr{
								Name: "parameter",
							},
							&ir.Literal{
								Value: float64(0),
							},
							&ir.Literal{
								Value: float64(0),
							},
						},
						Operands: []ir.Expr{
							&ir.Identifier{
								Name: "p",
							},
						},
					},
				},
			},
			&ir.Declaration{
				Name: "q",
				Type: ir.Type{
					Kind: "qubit",
				},
			},
			&ir.GateCall{
				Name: "g",
				Operands: []ir.Expr{
					&ir.Identifier{
						Name: "q",
					},
				},
			},
		},
	}

	resolved, err := lowering.Lower(circuit)
	if err != nil {
		t.Fatalf("lower: %v", err)
	}

	got, err := executor.Execute(resolved)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	if len(got.Q.Amplitude()) != len(want) {
		t.Error("state dimensions differ")
		return
	}

	for i, amplitude := range got.Q.Amplitude() {
		if diff := cmplx.Abs(amplitude - want[i]); math.IsNaN(diff) || diff > 1e-10 {
			t.Errorf("amplitude[%d]=%v, want=%v", i, amplitude, want[i])
		}
	}
}

func TestLower_gateBody(t *testing.T) {
	type want struct {
		Qubits []ir.Qubit
		Body   [][]ir.Qubit
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "localTargetIndices",
			text: `include "stdgates.inc";
				gate g(a) p, q { rx(a) q; cx q, p; }
				qubit[4] q; ctrl @ g(pi/3) q[3], q[2], q[0];`,
			want: want{
				Qubits: []ir.Qubit{3, 2, 0},
				Body: [][]ir.Qubit{
					{1},
					{1, 0},
				},
			},
		},
		{
			name: "overlappingBarrierTargets",
			text: `gate fence p, q { barrier q, p, q; }
				qubit[2] q; fence q[0], q[1];`,
			want: want{
				Qubits: []ir.Qubit{0, 1},
				Body: [][]ir.Qubit{
					{1, 0},
				},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		resolved, err := lowering.Lower(circuit)
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		if len(resolved.Ops) != 1 {
			t.Errorf("%s: got=%d operations, want=1", c.name, len(resolved.Ops))
			continue
		}

		gate, ok := resolved.Ops[0].(*ir.Gate)
		if !ok {
			t.Errorf("%s: got=%T, want=*ir.Gate", c.name, resolved.Ops[0])
			continue
		}

		if !reflect.DeepEqual(gate.Qubits, c.want.Qubits) {
			t.Errorf("%s: qubits=%v, want=%v", c.name, gate.Qubits, c.want.Qubits)
		}

		if len(gate.Body) != len(c.want.Body) {
			t.Errorf("%s: body length=%d, want=%d", c.name, len(gate.Body), len(c.want.Body))
			continue
		}

		for i, op := range gate.Body {
			if got := op.QubitIDs(); !reflect.DeepEqual(got, c.want.Body[i]) {
				t.Errorf("%s: body[%d] qubits=%v, want=%v", c.name, i, got, c.want.Body[i])
			}
		}
	}
}
