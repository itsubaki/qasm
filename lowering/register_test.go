package lowering_test

import (
	"math/cmplx"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
)

func TestLower_registers(t *testing.T) {
	cases := []lowerCase{
		prepareLowerCase(t, lowerCase{
			name: "slices and aliases",
			text: `include "stdgates.inc"; qubit[4] q;
			let a = q[3:-1:1] ++ q[0]; x a[{0, 2}]; h q[:];
			cx q[0:1], q[2:3]; barrier a;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "measurement and reset",
			text: `include "stdgates.inc"; qubit[2] q;
			x q[0]; h q[1]; bit[2] m = measure q; reset q;
			h q[0]; m[{1, 0}] = measure q; measure q[1];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "measurement evaluation order",
			text: `int index = 0;
			def next() -> int { int n = index; index += 1; return n; }
			qubit[2] q; bit[2] m; U(pi,0,pi) q[1];
			m[next()] = measure q[next()];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "phase before allocation",
			text: `gphase(pi/7); qubit a;
			U(pi/2,0,pi) a; gphase(pi/9); qubit b; U(pi,0,pi) b;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "zero classical initializers",
			text: `qubit[2] q; bit[2] m = "00"; bit n = 0;
			m = measure q; n = measure q[0];`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "empty registers",
			text: `qubit[0] q; bit[0] c; U(0, 0, 0) q; c = measure q; reset q;`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "measurementInitializerShadowsQubit",
			text: `qubit q; U(pi, 0, pi) q; { bit q = measure q; }`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "measurementInitializerShadowsArray",
			text: `qubit[2] q; U(pi/2, 0, pi) q[1]; { bit[2] q = measure q; }`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "zeroInitializerShadowsInteger",
			text: `int n; { bit n = n; }`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "initializerFunctionCapturesShadowedQubit",
			text: `qubit q; {
				def initialize() -> int { U(pi, 0, pi) q; return 0; }
				bit q = initialize();
			}`,
		}),
		prepareLowerCase(t, lowerCase{
			name: "emptyInitializerShadowsArray",
			text: `qubit[0] q; { bit[0] q = measure q; }`,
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
		circuit := compile(t, c.name, c.text)
		if circuit == nil {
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
	cases := []struct {
		name      string
		text      string
		want      []ir.Op
		wantBits  map[string][]bool
		wantState []complex128
		wantCalls int
	}{
		{
			name: "measurementSource",
			text: `include "stdgates.inc"; qubit q; h q;
				let a = q ++ q; bit[2] m = measure a;`,
			want: []ir.Op{
				&ir.Measurement{
					Qubits: []ir.Qubit{0},
					Clbits: []ir.Clbit{0},
				},
				&ir.Measurement{
					Qubits: []ir.Qubit{0},
					Clbits: []ir.Clbit{1},
				},
			},
			wantBits: map[string][]bool{
				"m": {false, false},
			},
			wantState: []complex128{1, 0},
			wantCalls: 2,
		},
		{
			name: "discardedMeasurement",
			text: `qubit q; let a = q ++ q; measure a;`,
			want: []ir.Op{
				&ir.Measurement{
					Qubits: []ir.Qubit{0},
				},
				&ir.Measurement{
					Qubits: []ir.Qubit{0},
				},
			},
			wantState: []complex128{1, 0},
			wantCalls: 2,
		},
		{
			name: "measurementTarget",
			text: `include "stdgates.inc"; qubit[2] q; x q[1];
				bit[1] m; m[{0,0}] = measure q;`,
			want: []ir.Op{
				&ir.Measurement{
					Qubits: []ir.Qubit{0},
					Clbits: []ir.Clbit{0},
				},
				&ir.Measurement{
					Qubits: []ir.Qubit{1},
					Clbits: []ir.Clbit{0},
				},
			},
			wantBits: map[string][]bool{
				"m": {true},
			},
			wantState: []complex128{0, 1, 0, 0},
			wantCalls: 2,
		},
		{
			name: "measurementSourceAndTarget",
			text: `include "stdgates.inc"; qubit[2] q; x q[1];
				let a = q ++ q[0]; bit[2] m; m[{0,0,1}] = measure a;`,
			want: []ir.Op{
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
			wantBits: map[string][]bool{
				"m": {true, false},
			},
			wantState: []complex128{0, 1, 0, 0},
			wantCalls: 3,
		},
		{
			name: "resetAlias",
			text: `include "stdgates.inc"; qubit[2] q; x q[1];
				let a = q[1] ++ q[0] ++ q[1]; reset a;`,
			want: []ir.Op{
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
			wantState: []complex128{1, 0, 0, 0},
			wantCalls: 3,
		},
		{
			name: "distinctWires",
			text: `qubit[2] q; bit[2] m = measure q; reset q;`,
			want: []ir.Op{
				&ir.Measurement{
					Qubits: []ir.Qubit{0, 1},
					Clbits: []ir.Clbit{0, 1},
				},
				&ir.Reset{
					Qubits: []ir.Qubit{0, 1},
				},
			},
			wantBits: map[string][]bool{
				"m": {false, false},
			},
			wantState: []complex128{1, 0, 0, 0},
			wantCalls: 4,
		},
	}

	for _, c := range cases {
		circuit := compile(t, c.name, c.text)
		if circuit == nil {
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

		if directCalls != c.wantCalls {
			t.Errorf("%s: direct random calls=%d, want=%d", c.name, directCalls, c.wantCalls)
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

		if !reflect.DeepEqual(operations, c.want) {
			t.Errorf("%s: operations=%v, want=%v", c.name, operations, c.want)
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

		if calls != c.wantCalls {
			t.Errorf("%s: resolved random calls=%d, want=%d", c.name, calls, c.wantCalls)
		}

		if len(got.Clbits) != len(c.wantBits) || !reflect.DeepEqual(got.Clbits, direct.Clbits) {
			t.Errorf("%s: resolved bits=%v, direct=%v, want=%v", c.name, got.Clbits, direct.Clbits, c.wantBits)
		}

		for name, bits := range c.wantBits {
			if !reflect.DeepEqual(got.Clbits[name], bits) {
				t.Errorf("%s: bits[%s]=%v, want=%v", c.name, name, got.Clbits[name], bits)
			}
		}

		if len(got.Q.Amplitude()) != len(c.wantState) || len(direct.Q.Amplitude()) != len(c.wantState) {
			t.Errorf("%s: state dimensions differ", c.name)
			continue
		}

		for i, amplitude := range got.Q.Amplitude() {
			if cmplx.Abs(amplitude-c.wantState[i]) > 1e-10 || cmplx.Abs(direct.Q.Amplitude()[i]-c.wantState[i]) > 1e-10 {
				t.Errorf("%s: amplitude[%d]=%v, direct=%v, want=%v", c.name, i, amplitude, direct.Q.Amplitude()[i], c.wantState[i])
			}
		}
	}
}
