package lowering_test

import (
	"math/cmplx"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
)

func TestLower_registers(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "slices and aliases",
			text: `include "stdgates.inc"; qubit[4] q;
			let a = q[3:-1:1] ++ q[0]; x a[{0, 2}]; h q[:];
			cx q[0:1], q[2:3]; barrier a;`,
		},
		{
			name: "measurement and reset",
			text: `include "stdgates.inc"; qubit[2] q;
			x q[0]; h q[1]; bit[2] m = measure q; reset q;
			h q[0]; m[{1, 0}] = measure q; measure q[1];`,
		},
		{
			name: "measurement evaluation order",
			text: `int index = 0;
			def next() -> int { int n = index; index += 1; return n; }
			qubit[2] q; bit[2] m; U(pi,0,pi) q[1];
			m[next()] = measure q[next()];`,
		},
		{
			name: "phase before allocation",
			text: `gphase(pi/7); qubit a;
			U(pi/2,0,pi) a; gphase(pi/9); qubit b; U(pi,0,pi) b;`,
		},
		{
			name: "zero classical initializers",
			text: `qubit[2] q; bit[2] m = "00"; bit n = 0;
			m = measure q; n = measure q[0];`,
		},
		{
			name: "empty registers",
			text: `qubit[0] q; bit[0] c; U(0, 0, 0) q; c = measure q; reset q;`,
		},
		{
			name: "measurementInitializerShadowsQubit",
			text: `qubit q; U(pi, 0, pi) q; { bit q = measure q; }`,
		},
		{
			name: "measurementInitializerShadowsArray",
			text: `qubit[2] q; U(pi/2, 0, pi) q[1]; { bit[2] q = measure q; }`,
		},
		{
			name: "zeroInitializerShadowsInteger",
			text: `int n; { bit n = n; }`,
		},
		{
			name: "initializerFunctionCapturesShadowedQubit",
			text: `qubit q; {
				def initialize() -> int { U(pi, 0, pi) q; return 0; }
				bit q = initialize();
			}`,
		},
		{
			name: "emptyInitializerShadowsArray",
			text: `qubit[0] q; { bit[0] q = measure q; }`,
		},
	}

	for _, c := range cases {
		input, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		before, err := ir.Clone(input)
		if err != nil {
			t.Fatalf("%s: clone: %v", c.name, err)
		}

		// Compare amplitudes directly, including the global phase, and use identical
		// randomness to compare measurement and reset behavior.
		execOptions := []executor.Option{
			executor.WithRand(func() float64 { return 0.37 }),
			executor.WithMaxSteps(1_000_000),
		}

		direct, err := executor.Execute(input, execOptions...)
		if err != nil {
			t.Fatalf("%s: execute input: %v", c.name, err)
		}

		resolved, err := lowering.Lower(input)
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		if !ir.Equal(input, before) {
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

		got, err := executor.Execute(resolved, execOptions...)
		if err != nil {
			t.Errorf("%s: execute resolved: %v", c.name, err)
			continue
		}

		if len(got.Q.Amplitude()) != len(direct.Q.Amplitude()) {
			t.Errorf("%s: state dimensions differ", c.name)
			continue
		}

		for i, v := range direct.Q.Amplitude() {
			if diff := cmplx.Abs(v - got.Q.Amplitude()[i]); diff > 1e-10 {
				t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got.Q.Amplitude()[i], v)
			}
		}

		for label, bits := range direct.Clbits {
			// Empty registers have no wires or source bindings in resolved IR.
			if len(bits) > 0 && !reflect.DeepEqual(got.Clbits[label], bits) {
				t.Errorf("%s: clbits[%s]=%v, want=%v", c.name, label, got.Clbits[label], bits)
			}
		}

		// Lower the resolved circuit again and check that it remains unchanged.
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

func TestLower_barrierAllocation(t *testing.T) {
	cases := []struct {
		name string
		text string
		want [][]ir.Qubit
	}{
		{
			name: "laterDeclaration",
			text: `qubit a; barrier; qubit b; barrier;`,
			want: [][]ir.Qubit{
				{0},
				{0, 1},
			},
		},
		{
			name: "overlappingRegister",
			text: `qubit[2] q; barrier q, q[0];`,
			want: [][]ir.Qubit{
				{0, 1},
			},
		},
		{
			name: "overlappingAliases",
			text: `qubit[3] q; let a = q[2:-1:0]; barrier a, q[1], q;`,
			want: [][]ir.Qubit{
				{2, 1, 0},
			},
		},
		{
			name: "duplicatedScalar",
			text: `qubit q; barrier q, q;`,
			want: [][]ir.Qubit{
				{0},
			},
		},
		{
			name: "overlappingSlices",
			text: `qubit[4] q; barrier q[0:2], q[1:3];`,
			want: [][]ir.Qubit{
				{0, 1, 2, 3},
			},
		},
		{
			name: "duplicateOperandSideEffects",
			text: `int calls;
				def operand() -> int { calls += 1; return 0; }
				qubit[3] q; barrier q[operand()], q[operand()]; barrier q[calls];`,
			want: [][]ir.Qubit{
				{0},
				{2},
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

		if len(resolved.Ops) != len(c.want) {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(resolved.Ops), len(c.want))
			continue
		}

		for i, op := range resolved.Ops {
			if got := op.QubitIDs(); !reflect.DeepEqual(got, c.want[i]) {
				t.Errorf("%s: barrier[%d] qubits=%v, want=%v", c.name, i, got, c.want[i])
			}
		}
	}
}

func TestLower_repeatedNonUnitary(t *testing.T) {
	type want struct {
		Ops    []ir.Op
		Clbits map[string][]bool
		State  []complex128
		Calls  int
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "measurementSource",
			text: `include "stdgates.inc"; qubit q; h q;
				let a = q ++ q; bit[2] m = measure a;`,
			want: want{
				Ops: []ir.Op{
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{1},
					},
				},
				Clbits: map[string][]bool{
					"m": {false, false},
				},
				State: []complex128{1, 0},
				Calls: 2,
			},
		},
		{
			name: "discardedMeasurement",
			text: `qubit q; let a = q ++ q; measure a;`,
			want: want{
				Ops: []ir.Op{
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
					},
				},
				State: []complex128{1, 0},
				Calls: 2,
			},
		},
		{
			name: "measurementTarget",
			text: `include "stdgates.inc"; qubit[2] q; x q[1];
				bit[1] m; m[{0,0}] = measure q;`,
			want: want{
				Ops: []ir.Op{
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{1},
						Clbits: []ir.Clbit{0},
					},
				},
				Clbits: map[string][]bool{
					"m": {true},
				},
				State: []complex128{0, 1, 0, 0},
				Calls: 2,
			},
		},
		{
			name: "measurementSourceAndTarget",
			text: `include "stdgates.inc"; qubit[2] q; x q[1];
				let a = q ++ q[0]; bit[2] m; m[{0,0,1}] = measure a;`,
			want: want{
				Ops: []ir.Op{
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{1},
						Clbits: []ir.Clbit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{1},
					},
				},
				Clbits: map[string][]bool{
					"m": {true, false},
				},
				State: []complex128{0, 1, 0, 0},
				Calls: 3,
			},
		},
		{
			name: "resetAlias",
			text: `include "stdgates.inc"; qubit[2] q; x q[1];
				let a = q[1] ++ q[0] ++ q[1]; reset a;`,
			want: want{
				Ops: []ir.Op{
					&ir.Reset{
						Qubits: []ir.Qubit{1},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{0},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{1},
					},
				},
				State: []complex128{1, 0, 0, 0},
				Calls: 3,
			},
		},
		{
			name: "distinctWires",
			text: `qubit[2] q; bit[2] m = measure q; reset q;`,
			want: want{
				Ops: []ir.Op{
					&ir.Measurement{
						Qubits: []ir.Qubit{0, 1},
						Clbits: []ir.Clbit{0, 1},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{0, 1},
					},
				},
				Clbits: map[string][]bool{
					"m": {false, false},
				},
				State: []complex128{1, 0, 0, 0},
				Calls: 4,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		var directCalls int
		direct, err := executor.Execute(circuit, executor.WithRand(func() float64 {
			directCalls++
			return 0.37
		}))
		if err != nil {
			t.Errorf("%s: direct execution: %v", c.name, err)
			continue
		}

		if directCalls != c.want.Calls {
			t.Errorf("%s: direct random calls=%d, want=%d", c.name, directCalls, c.want.Calls)
		}

		resolved, err := lowering.Lower(circuit)
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		var operations []ir.Op
		for _, op := range resolved.Ops {
			switch op.(type) {
			case *ir.Measurement, *ir.Reset:
				operations = append(operations, op)
			}
		}

		if !reflect.DeepEqual(operations, c.want.Ops) {
			t.Errorf("%s: operations=%v, want=%v", c.name, operations, c.want.Ops)
		}

		var calls int
		got, err := executor.Execute(resolved, executor.WithRand(func() float64 {
			calls++
			return 0.37
		}))
		if err != nil {
			t.Errorf("%s: resolved execution: %v", c.name, err)
			continue
		}

		if calls != c.want.Calls {
			t.Errorf("%s: resolved random calls=%d, want=%d", c.name, calls, c.want.Calls)
		}

		if len(got.Clbits) != len(c.want.Clbits) || !reflect.DeepEqual(got.Clbits, direct.Clbits) {
			t.Errorf("%s: resolved bits=%v, direct=%v, want=%v", c.name, got.Clbits, direct.Clbits, c.want.Clbits)
		}

		for name, bits := range c.want.Clbits {
			if !reflect.DeepEqual(got.Clbits[name], bits) {
				t.Errorf("%s: bits[%s]=%v, want=%v", c.name, name, got.Clbits[name], bits)
			}
		}

		if len(got.Q.Amplitude()) != len(c.want.State) || len(direct.Q.Amplitude()) != len(c.want.State) {
			t.Errorf("%s: state dimensions differ", c.name)
			continue
		}

		for i, amplitude := range got.Q.Amplitude() {
			if cmplx.Abs(amplitude-c.want.State[i]) > 1e-10 || cmplx.Abs(direct.Q.Amplitude()[i]-c.want.State[i]) > 1e-10 {
				t.Errorf("%s: amplitude[%d]=%v, direct=%v, want=%v", c.name, i, amplitude, direct.Q.Amplitude()[i], c.want.State[i])
			}
		}
	}
}
