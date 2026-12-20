package optimizer_test

import (
	"fmt"
	"math"
	"math/cmplx"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func ExampleOptimize_staticRotations() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		qubit q;
		rx(0.25) q;
		rx(0.5) q;
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	optimized, err := optimizer.Optimize(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	for _, op := range optimized.Ops {
		if call, ok := op.(*ir.GateCall); ok {
			fmt.Println(call.Name, call.Params[0].(*ir.Literal).Value)
		}
	}

	// Output:
	// rx 0.75
}

func TestOptimize_mergeStaticRotations(t *testing.T) {
	cases := []rotationCase{
		prepareRotationCase(t, rotationCase{
			name:   "rx",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; rx(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "ry",
			source: `include "stdgates.inc"; qubit q; ry(0.25) q; ry(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "rz",
			source: `include "stdgates.inc"; qubit q; rz(0.25) q; rz(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "phaseAlias",
			source: `include "stdgates.inc"; qubit q; phase(0.25) q; phase(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "u1Alias",
			source: `include "stdgates.inc"; qubit q; u1(0.25) q; u1(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "renamedDefinition",
			source: `gate custom(a) q { U(a, 0, 0) q; gphase(-a/2); } qubit q; custom(0.25) q; custom(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "parameterAlias",
			source: `include "stdgates.inc"; gate custom(b) q { rx(b) q; } qubit q; custom(0.25) q; custom(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "constantAngle",
			source: `include "stdgates.inc"; const float a = 0.25; qubit q; rx(a) q; rx(0.5) q;`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "chain",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; rx(0.5) q; rx(0.25) q;`,
			want:   1,
			angle:  1,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "phasePreserved",
			source: `include "stdgates.inc"; qubit q; rx(pi) q; rx(pi) q;`,
			want:   1,
			angle:  2 * math.Pi,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "superposition",
			source: `include "stdgates.inc"; qubit q; h q; rz(0.25) q; rz(0.5) q;`,
			want:   2,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "differentAxes",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; ry(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "indexedQubit",
			source: `include "stdgates.inc"; qubit[2] q; rx(0.25) q[1]; rx(0.5) q[1];`,
			want:   1,
			angle:  0.75,
			merged: true,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "differentQubits",
			source: `include "stdgates.inc"; qubit[2] q; rx(0.25) q[0]; rx(0.5) q[1];`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "angleOverflow",
			source: `include "stdgates.inc"; qubit q; rx(1e308) q; rx(1e308) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "parameterIndependentDefinition",
			source: `include "stdgates.inc"; gate custom(a) q { rx(0.25) q; } qubit q; custom(0.25) q; custom(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "nonlinearDefinition",
			source: `gate rx(a) q { U(a*a, 0, 0) q; gphase(-a*a/2); } qubit q; rx(0.25) q; rx(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "extraPhase",
			source: `gate custom(a) q { U(a, 0, 0) q; gphase(-a/2+0.1); } qubit q; custom(0.25) q; custom(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "dynamicInput",
			source: `include "stdgates.inc"; input float a; qubit q; rx(a) q; rx(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "sideEffects",
			source: `include "stdgates.inc"; int n = 0; def f() -> float { n += 1; return 0.25; } qubit q; rx(f()) q; rx(f()) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "barrier",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; barrier q; rx(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "broadcast",
			source: `include "stdgates.inc"; qubit[2] q; rx(0.25) q; rx(0.5) q;`,
			want:   2,
		}),
		prepareRotationCase(t, rotationCase{
			name:   "fractionalPower",
			source: `include "stdgates.inc"; qubit q; pow(0.5) @ rx(0.25) q; pow(0.5) @ rx(0.5) q;`,
			want:   2,
		}),
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		before, err := ir.Clone(circuit)
		if err != nil {
			t.Fatal(err)
		}

		optimized, err := optimizer.Optimize(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		var calls int
		var last *ir.GateCall
		for _, op := range optimized.Ops {
			if call, ok := op.(*ir.GateCall); ok {
				calls++
				last = call
			}
		}

		if calls != c.want {
			t.Errorf("%s: calls=%d, want=%d", c.name, calls, c.want)
		}

		if c.merged {
			if last == nil || len(last.Params) != 1 {
				t.Fatalf("%s: missing merged call", c.name)
			}

			if angle, ok := last.Params[0].(*ir.Literal); !ok || angle.Value != c.angle {
				t.Errorf("%s: angle=%v, want=%v", c.name, angle, c.angle)
			}
		}

		if !ir.Equal(circuit, before) {
			t.Errorf("%s: input changed", c.name)
		}

		// Optimize the already optimized circuit again and check that it remains unchanged.
		again, err := optimizer.Optimize(optimized)
		if err != nil {
			t.Fatal(err)
		}

		if !ir.Equal(optimized, again) {
			t.Errorf("%s: not idempotent", c.name)
		}

		// Check both basis inputs, preserving global phase as well as probability.
		for basis, want := range c.wantResults {
			updated, err := ir.Clone(optimized)
			if err != nil {
				t.Fatal(err)
			}

			if basis == 1 {
				prepareRotationInput(updated)
			}

			got, err := executor.Execute(updated, executor.WithInputs(map[string]any{
				"a": 0.25,
			}))
			if err != nil {
				t.Fatalf("%s: optimized: %v", c.name, err)
			}

			if !reflect.DeepEqual(got.Variables, want.Variables) || !reflect.DeepEqual(got.Qubits, want.Qubits) {
				t.Errorf("%s: bindings changed", c.name)
			}

			if len(got.Q.Amplitude()) != len(want.Q.Amplitude()) {
				t.Fatalf("%s: state dimensions changed", c.name)
			}

			for i, amplitude := range got.Q.Amplitude() {
				if cmplx.Abs(amplitude-want.Q.Amplitude()[i]) > 1e-12 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, amplitude, want.Q.Amplitude()[i])
				}
			}
		}
	}
}

func prepareRotationInput(circuit *ir.Circuit) {
	for i, op := range circuit.Ops {
		if declaration, ok := op.(*ir.Declaration); ok && declaration.Name == "q" {
			// U(pi, 0, pi) changes the basis; its phase is identical on both paths.
			prepare := &ir.GateCall{
				Name: "U",
				Params: []ir.Expr{
					&ir.Literal{
						Value: math.Pi,
					},
					&ir.Literal{
						Value: int64(0),
					},
					&ir.Literal{
						Value: math.Pi,
					},
				},
				Operands: []ir.Expr{
					&ir.Identifier{
						Name: "q",
					},
				},
			}

			circuit.Ops = append(circuit.Ops[:i+1:i+1], append([]ir.Op{prepare}, circuit.Ops[i+1:]...)...)
			return
		}
	}
}

type rotationCase struct {
	name        string
	source      string
	want        int
	angle       float64
	merged      bool
	wantResults [2]*executor.Result
}

func prepareRotationCase(t *testing.T, c rotationCase) rotationCase {
	t.Helper()

	circuit, err := compiler.Compile(c.source)
	if err != nil {
		t.Fatalf("%s: %v", c.name, err)
	}

	for basis := range c.wantResults {
		original, err := ir.Clone(circuit)
		if err != nil {
			t.Fatal(err)
		}

		if basis == 1 {
			prepareRotationInput(original)
		}

		result, err := executor.Execute(original, executor.WithInputs(map[string]any{
			"a": 0.25,
		}))
		if err != nil {
			t.Fatalf("%s: original: %v", c.name, err)
		}
		c.wantResults[basis] = result
	}

	return c
}
