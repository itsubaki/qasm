package lowering_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
)

func ExampleWithMaxSteps() {
	circuit, err := compiler.Compile(`while (true) { }`)
	if err != nil {
		fmt.Println(err)
		return
	}

	if _, err := lowering.Lower(circuit, lowering.WithMaxSteps(40)); err != nil {
		fmt.Println(errors.Is(err, lowering.ErrStepLimit))
	}

	// Output:
	// true
}

func ExampleWithInputs() {
	circuit, err := compiler.Compile(`input float a; qubit q; U(a,0,0) q;`)
	if err != nil {
		fmt.Println(err)
		return
	}

	resolved, err := lowering.Lower(circuit, lowering.WithInputs(map[string]any{
		"a": math.Pi,
	}))
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(resolved.Ops[0].(*ir.Gate).Params)

	// Output:
	// [3.141592653589793 0 0]
}

func TestWithMaxSteps(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit uint64
		want  *ir.Circuit
	}{
		{
			name: "unlimited",
			text: `qubit q; U(0,0,0) q;`,
			want: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:      "U",
						Params:    []float64{0, 0, 0},
						Qubits:    []ir.Qubit{0},
						Modifiers: []ir.Modifier{},
					},
				},
			},
		},
		{
			name:  "boundedConcatenation",
			text:  `qubit q; let a = q ++ q; barrier a;`,
			limit: 25,
			want: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Barrier{
						Qubits: []ir.Qubit{0},
					},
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

		got, err := lowering.Lower(circuit, lowering.WithMaxSteps(c.limit))
		if err != nil {
			t.Errorf("%s: lower: %v", c.name, err)
			continue
		}

		if !ir.Equal(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestWithMaxSteps_invalid(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit uint64
		want  error
	}{
		{
			name:  "infiniteLoop",
			text:  `while (true) { }`,
			limit: 40,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "forLoop",
			text:  `for int i in [0:1000] { }`,
			limit: 40,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "wireAllocation",
			text:  `qubit[1000] q;`,
			limit: 40,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "recursiveFunction",
			text:  `def f(int n) -> int { return f(n); } int a = f(0);`,
			limit: 40,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "bitConversion",
			text:  `bool a = bool(bit[1000](0));`,
			limit: 40,
			want:  lowering.ErrStepLimit,
		},
		{
			name: "aliasConcatenation",
			text: `qubit q;
				let a0 = q ++ q;
				let a1 = a0 ++ a0;
				let a2 = a1 ++ a1;
				let a3 = a2 ++ a2;
				barrier a3;`,
			limit: 25,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "repeatedBarrierOperands",
			text:  `qubit q; let a = q ++ q; barrier a, a, a, a, a, a, a, a, a, a, a;`,
			limit: 25,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "duplicatedMeasurementExpansion",
			text:  `qubit q; let a = q ++ q; bit[2] m = measure a;`,
			limit: 10,
			want:  lowering.ErrStepLimit,
		},
		{
			name:  "duplicatedResetExpansion",
			text:  `qubit q; let a = q ++ q; reset a;`,
			limit: 7,
			want:  lowering.ErrStepLimit,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		got, err := lowering.Lower(circuit, lowering.WithMaxSteps(c.limit))
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want=%v", c.name, err, c.want)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}
	}
}

func TestWithInputs(t *testing.T) {
	type want struct {
		Params []float64
		Inputs map[string]any
	}

	cases := []struct {
		name   string
		text   string
		inputs map[string]any
		want   want
	}{
		{
			name: "floatParameter",
			text: `input float a; qubit q; U(a,0,0) q;`,
			inputs: map[string]any{
				"a": math.Pi,
			},
			want: want{
				Params: []float64{math.Pi, 0, 0},
				Inputs: map[string]any{
					"a": math.Pi,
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

		resolved, err := lowering.Lower(circuit, lowering.WithInputs(c.inputs))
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

		if !reflect.DeepEqual(gate.Params, c.want.Params) {
			t.Errorf("%s: params=%v, want=%v", c.name, gate.Params, c.want.Params)
		}

		if !reflect.DeepEqual(c.inputs, c.want.Inputs) {
			t.Errorf("%s: inputs=%v, want=%v", c.name, c.inputs, c.want.Inputs)
		}
	}
}
