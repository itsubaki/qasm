package transpiler_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/transpiler"
)

func ExampleTranspile() {
	circuit := &ir.Circuit{
		Qubits: []ir.Wire{
			{Name: "q"},
		},
	}

	addReset := func(c *ir.Circuit) (*ir.Circuit, error) {
		c.Ops = append(c.Ops, &ir.Reset{
			Qubits: []ir.Qubit{0},
		})

		return c, nil
	}

	result, err := transpiler.Transpile(circuit, ir.Clone, addReset)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(len(circuit.Ops), len(result.Ops))

	// Output:
	// 0 1
}

func TestTranspile(t *testing.T) {
	addReset := func(c *ir.Circuit) (*ir.Circuit, error) {
		out, err := ir.Clone(c)
		if err != nil {
			return nil, err
		}

		out.Ops = append(out.Ops, &ir.Reset{
			Qubits: []ir.Qubit{0},
		})

		return out, nil
	}

	addBarrier := func(c *ir.Circuit) (*ir.Circuit, error) {
		out, err := ir.Clone(c)
		if err != nil {
			return nil, err
		}

		out.Ops = append(out.Ops, &ir.Barrier{
			Qubits: []ir.Qubit{0},
		})

		return out, nil
	}

	cases := []struct {
		name   string
		passes []transpiler.Pass
		want   []string
	}{
		{
			name:   "no passes",
			passes: nil,
			want:   nil,
		},
		{
			name:   "reset then barrier",
			passes: []transpiler.Pass{addReset, addBarrier},
			want:   []string{"*ir.Reset", "*ir.Barrier"},
		},
		{
			name:   "barrier then reset",
			passes: []transpiler.Pass{addBarrier, addReset},
			want:   []string{"*ir.Barrier", "*ir.Reset"},
		},
		{
			name:   "repeat reset",
			passes: []transpiler.Pass{addReset, addBarrier, addReset},
			want:   []string{"*ir.Reset", "*ir.Barrier", "*ir.Reset"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			input := &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
			}

			result, err := transpiler.Transpile(input, c.passes...)
			if err != nil {
				t.Fatalf("Transpile: %v", err)
			}

			if len(c.passes) == 0 && result != input {
				t.Error("Transpile without passes did not return the original circuit")
			}

			var got []string
			for _, op := range result.Ops {
				got = append(got, fmt.Sprintf("%T", op))
			}

			if !slices.Equal(got, c.want) {
				t.Errorf("Transpile operation order = %v, want %v", got, c.want)
			}
		})
	}
}

func TestTranspile_passError(t *testing.T) {
	want := errors.New("pass failed")
	fail := func(*ir.Circuit) (*ir.Circuit, error) {
		return nil, want
	}

	unreachable := func(c *ir.Circuit) (*ir.Circuit, error) {
		t.Error("Transpile continued after a pass failed")
		return c, nil
	}

	got, err := transpiler.Transpile(&ir.Circuit{}, fail, unreachable)
	if got != nil || !errors.Is(err, want) {
		t.Errorf("Transpile = %v, %v, want nil, %v", got, err, want)
	}
}

func TestTranspile_invalid(t *testing.T) {
	cases := []struct {
		name string
		pass transpiler.Pass
	}{
		{
			name: "nil pass",
			pass: nil,
		},
		{
			name: "nil result without error",
			pass: func(*ir.Circuit) (*ir.Circuit, error) {
				return nil, nil
			},
		},
	}

	for _, c := range cases {
		got, err := transpiler.Transpile(&ir.Circuit{}, c.pass)
		if got != nil || err == nil {
			t.Errorf("%s: Transpile = %v, %v, want nil and an error", c.name, got, err)
		}
	}
}
