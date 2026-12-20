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

func TestLower_expressions(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "functions",
			text: `include "stdgates.inc";
			def twice(float a) -> float { return a*2; }
			def rotate(qubit[2] q, float a) { rx(twice(a)) q; }
			qubit[2] q; rotate(q, pi/7);`,
		},
		{
			name: "recursive classical function",
			text: `def factorial(int n) -> int {
			if (n <= 1) { return 1; } return n*factorial(n-1); }
			qubit q; U(pi/factorial(4), 0, 0) q;`,
		},
		{
			name: "math",
			text: `qubit q; float a = sin(pi/4)+cos(pi/3)+tan(0)+sqrt(4)+exp(0)+log(1);
			float b = arcsin(0)+arccos(1)+arctan(1)+ceiling(0.2)+floor(1.9)+mod(2.5, 2.0);
			int c = (2**3) + (1<<2) + (8>>2) + (~1 & 3) + mod(7, 3);
			if (!(a < 0) && b >= 0 || false) { U(a+b+c, 0, 0) q; }`,
		},
		{
			name: "short circuit",
			text: `qubit q; bit m = measure q;
			if (false && m) { U(pi, 0, pi) q; }
			if (true || m) { U(pi/2, 0, pi) q; }`,
		},
		{
			name: "nestedSliceIndex",
			text: `int index;
			def next() -> int { int n = index; index += 1; return n; }
			def flip(qubit q) { U(pi, 0, pi) q; }
			qubit[4] q; flip((q[next():])[0]);
			if (index == 1) { U(pi, 0, pi) q[3]; }`,
		},
		{
			name: "nestedSetIndex",
			text: `int index;
			def next() -> int { int n = index; index += 1; return n; }
			def flip(qubit q) { U(pi, 0, pi) q; }
			qubit[6] q; flip((q[{next(), next()}])[0]);
			if (index == 2) { U(pi, 0, pi) q[5]; }`,
		},
		{
			name: "nestedIndexEvaluationOrder",
			text: `int index;
			def next() -> int { int n = index; index += 1; return n; }
			def flip(qubit q) { U(pi, 0, pi) q; }
			qubit[4] q; flip((q[next():])[next()]);
			if (index == 2) { U(pi, 0, pi) q[0]; }`,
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
