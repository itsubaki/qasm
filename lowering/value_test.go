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

func TestLower_values(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "typed arithmetic",
			text: `include "stdgates.inc";
			int[4] a = 7; a += 2; uint[4] b = 17; float[32] c = 0.3;
			angle[4] d = angle[4]("1000"); qubit q;
			rx(a+int(b)+c+d) q; rz(float(uint[64]("1000000000000000000000000000000000000000000000000000000000000001"))) q;`,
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
