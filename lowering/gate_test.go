package lowering_test

import (
	"errors"
	"math"
	"math/cmplx"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
)

func TestLower_gates(t *testing.T) {
	cases := []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "broadcast",
			text: `include "stdgates.inc"; qubit[3] q; qubit c;
			x c; h q; ctrl @ rz(pi/3) c, q;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "gate local indices and phase",
			text: `include "stdgates.inc";
			gate pair(a) p, q { h q; cx q, p; gphase(a); }
			qubit[4] q; x q[3]; negctrl @ inv @ pair(pi/7) q[0], q[3], q[2];
			pow(0.5) @ ctrl @ pair(pi/9) q[3], q[1], q[2];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "modifier order",
			text: `include "stdgates.inc"; qubit[3] q; h q;
			pow(0.5) @ negctrl @ inv @ rx(pi/3) q[2], q[0];
			inv @ ctrl @ pow(-2) @ rz(pi/5) q[0], q[1];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "gate loop and empty body",
			text: `include "stdgates.inc";
			gate empty p { }
			gate repeated(a) p { for int i in [0:2] { rx(a) p; barrier p; } }
			qubit[2] q; repeated(pi/8) q; ctrl @ empty q[1], q[0];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "staticFunctionReturn",
			text: `def twice(float a) -> float { return a*2; }
			gate rotate(a) q { U(twice(a), 0, 0) q; }
			qubit q; rotate(pi/4) q;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "staticFunctionLocalsAndControlFlow",
			text: `def twice(float a) -> float {
				float result;
				for int i in [0:1] { result += a; }
				return result;
			}
			def magnitude(float a) -> float {
				if (a < 0) { return twice(-a); }
				return twice(a);
			}
			gate rotate(a) q { U(magnitude(a), 0, 0) q; gphase(twice(a)); }
			qubit[2] q; U(pi/2, 0, pi) q[0];
			ctrl @ inv @ rotate(-pi/7) q[0], q[1];`,
		}),
	}

	for _, c := range cases {
		if c.input == nil || c.want == nil {
			continue
		}

		resolved, err := lowering.Lower(c.input)
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		if !ir.Equal(c.input, c.wantInput) {
			t.Errorf("%s: input modified", c.name)
		}

		for _, op := range resolved.Ops {
			switch op := op.(type) {
			case *ir.Gate, *ir.Measurement:
			case *ir.Reset:
				if op.Operand != nil {
					t.Errorf("%s: unresolved reset", c.name)
				}
			case *ir.Barrier:
				if len(op.Operands) != 0 {
					t.Errorf("%s: unresolved barrier", c.name)
				}
			default:
				t.Errorf("%s: unresolved operation %T", c.name, op)
			}
		}

		if err := ir.Validate(resolved); err != nil {
			t.Errorf("%s: validate: %v", c.name, err)
			continue
		}

		// Compare amplitudes directly, including the global phase, and use identical
		// randomness to compare measurement and reset behavior.
		execOptions := []executor.Option{
			executor.WithRand(func() float64 { return 0.37 }),
			executor.WithMaxSteps(1_000_000),
		}

		got, err := executor.Execute(resolved, execOptions...)
		if err != nil {
			t.Errorf("%s: execute resolved: %v", c.name, err)
			continue
		}

		if len(got.Q.Amplitude()) != len(c.want.Q.Amplitude()) {
			t.Errorf("%s: state dimensions differ", c.name)
			continue
		}

		for i, v := range c.want.Q.Amplitude() {
			if diff := cmplx.Abs(v - got.Q.Amplitude()[i]); diff > 1e-10 {
				t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got.Q.Amplitude()[i], v)
			}
		}

		for label, bits := range c.want.Clbits {
			// Empty registers have no wires or source bindings in resolved IR.
			if len(bits) > 0 && !reflect.DeepEqual(got.Clbits[label], bits) {
				t.Errorf("%s: clbits[%s]=%v, want=%v", c.name, label, got.Clbits[label], bits)
			}
		}

		again, err := lowering.Lower(resolved)
		if err != nil {
			t.Errorf("%s: lower resolved: %v", c.name, err)
			continue
		}

		if !ir.Equal(again, resolved) {
			t.Errorf("%s: resolved circuit changed on second lowering", c.name)
		}

		optimized, err := optimizer.Optimize(resolved)
		if err != nil {
			t.Errorf("%s: optimize: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(optimized, execOptions...); err != nil {
			t.Errorf("%s: execute optimized: %v", c.name, err)
		}
	}
}

func TestLower_invalidMixedGateReference(t *testing.T) {
	cases := []struct {
		name      string
		circuit   *ir.Circuit
		want      error
		wantState []complex128
	}{
		{
			name: "primitive",
			circuit: mixedGateParameterCircuit(&ir.Gate{
				Name:   "x",
				Qubits: []ir.Qubit{0},
			}),
			want:      lowering.ErrNotStatic,
			wantState: []complex128{0, 0, 1, 0},
		},
		{
			name: "composite",
			circuit: mixedGateParameterCircuit(&ir.Gate{
				Name:   "composite",
				Qubits: []ir.Qubit{0},
				Body: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{0},
					},
				},
			}),
			want:      lowering.ErrNotStatic,
			wantState: []complex128{0, 0, 1, 0},
		},
		{
			name: "barrier",
			circuit: mixedGateParameterCircuit(&ir.Barrier{
				Qubits: []ir.Qubit{0},
			}),
			want:      lowering.ErrNotStatic,
			wantState: []complex128{1, 0, 0, 0},
		},
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err != nil {
			t.Errorf("%s: validate: %v", c.name, err)
			continue
		}

		direct, err := executor.Execute(c.circuit)
		if err != nil {
			t.Errorf("%s: direct execution: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(direct.Q.Amplitude(), c.wantState) {
			t.Errorf("%s: direct state=%v, want=%v", c.name, direct.Q.Amplitude(), c.wantState)
		}

		got, err := lowering.Lower(c.circuit)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want=%v", c.name, err, c.want)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}
	}
}

func TestLower_mixedGatePhase(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    []complex128
	}{
		{
			name: "zeroTargetPhase",
			circuit: mixedGateParameterCircuit(&ir.Gate{
				Name:   "gphase",
				Params: []float64{math.Pi / 2},
			}),
			want: []complex128{1i, 0, 0, 0},
		},
	}

	for _, c := range cases {
		resolved, err := lowering.Lower(c.circuit)
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		got, err := executor.Execute(resolved)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if len(got.Q.Amplitude()) != len(c.want) {
			t.Errorf("%s: state dimensions differ", c.name)
			continue
		}

		for i, amplitude := range got.Q.Amplitude() {
			if cmplx.Abs(amplitude-c.want[i]) > 1e-10 {
				t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, amplitude, c.want[i])
			}
		}
	}
}

func mixedGateParameterCircuit(effect ir.Op) *ir.Circuit {
	return &ir.Circuit{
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
}

func TestLower_invalidGateFunction(t *testing.T) {
	cases := []invalidLowerCase{
		prepareInvalidLowerCase(t, invalidLowerCase{
			name: "qubitAllocation",
			text: `def parameter() -> float { qubit tmp; return 0; }
			gate g q { U(parameter(), 0, 0) q; }
			qubit q; g q;`,
			want: lowering.ErrNotStatic,
		}),
		prepareInvalidLowerCase(t, invalidLowerCase{
			name: "reset",
			text: `qubit q;
			def parameter() -> float { reset q; return 0; }
			gate g p { U(parameter(), 0, 0) p; }
			g q;`,
			want: lowering.ErrNotStatic,
		}),
		prepareInvalidLowerCase(t, invalidLowerCase{
			name: "measurement",
			text: `qubit q;
			def parameter() -> float { measure q; return 0; }
			gate g p { U(parameter(), 0, 0) p; }
			g q;`,
			want: lowering.ErrNotStatic,
		}),
		prepareInvalidLowerCase(t, invalidLowerCase{
			name: "hardwareQubit",
			text: `def parameter() -> float { U(pi, 0, pi) $0; return 0; }
			gate g q { U(parameter(), 0, 0) q; }
			qubit q; g q;`,
			want: lowering.ErrNotStatic,
		}),
	}

	for _, c := range cases {
		if c.input == nil {
			continue
		}

		got, err := lowering.Lower(c.input)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want=%v", c.name, err, c.want)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}

		if !ir.Equal(c.input, c.wantInput) {
			t.Errorf("%s: input modified on error", c.name)
		}
	}
}

func TestLower_gateBody(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		want     []ir.Qubit
		wantBody [][]ir.Qubit
	}{
		{
			name: "localTargetIndices",
			text: `include "stdgates.inc";
				gate g(a) p, q { rx(a) q; cx q, p; }
				qubit[4] q; ctrl @ g(pi/3) q[3], q[2], q[0];`,
			want: []ir.Qubit{3, 2, 0},
			wantBody: [][]ir.Qubit{
				{1},
				{1, 0},
			},
		},
		{
			name: "overlappingBarrierTargets",
			text: `gate fence p, q { barrier q, p, q; }
				qubit[2] q; fence q[0], q[1];`,
			want: []ir.Qubit{0, 1},
			wantBody: [][]ir.Qubit{
				{1, 0},
			},
		},
	}

	for _, c := range cases {
		circuit := compile(t, c.name, c.text)
		if circuit == nil {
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

		if !reflect.DeepEqual(gate.Qubits, c.want) {
			t.Errorf("%s: qubits=%v, want=%v", c.name, gate.Qubits, c.want)
		}

		if len(gate.Body) != len(c.wantBody) {
			t.Errorf("%s: body length=%d, want=%d", c.name, len(gate.Body), len(c.wantBody))
			continue
		}

		for i, op := range gate.Body {
			if got := op.QubitIDs(); !reflect.DeepEqual(got, c.wantBody[i]) {
				t.Errorf("%s: body[%d] qubits=%v, want=%v", c.name, i, got, c.wantBody[i])
			}
		}
	}
}
