package lowering_test

import (
	"errors"
	"fmt"
	"math/cmplx"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
)

func ExampleLower() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		qubit[2] q;
		h q;
		cx q[0], q[1];
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	resolved, err := lowering.Lower(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	for _, op := range resolved.Ops {
		gate := op.(*ir.Gate)
		fmt.Println(gate.Name, gate.Qubits)
	}

	// Output:
	// h [0]
	// h [1]
	// cx [0 1]
}

func TestLower(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "empty",
			text: "",
		},
		{
			name: "static control flow",
			text: `include "stdgates.inc"; qubit[3] q; int n;
			for int i in [2:-1:0] { if (i == 1) { continue; } x q[i]; n += 1; }
			while (n < 4) { n += 1; if (n == 4) { break; } h q[1]; }
			switch (n) { case 4 { z q[0]; } default { x q[2]; } }
			for int i in {0, 2} { s q[i]; }`,
		},
		{
			name: "scope and closure",
			text: `include "stdgates.inc"; const float a = pi/3;
			gate g q { rx(a) q; }
			qubit q; { float a = pi/7; qubit q; h q; }
			g q; { float a = pi/9; g q; }`,
		},
		{
			name: "mutable closure",
			text: `include "stdgates.inc"; float a = pi/3;
			def rotate(qubit q) { rx(a) q; }
			qubit q; a = pi/5; rotate(q); { float a = pi/9; rotate(q); }`,
		},
		{
			name: "hardware and end",
			text: `include "stdgates.inc"; h $12; cx $12, $5; end; x $8;`,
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

func TestLower_invalidNotStatic(t *testing.T) {
	cases := []struct {
		name string
		text string
		want error
	}{
		{
			name: "feedback",
			text: `qubit q; bit m = measure q; if (m) { reset q; }`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "parameter feedback",
			text: `qubit q; bit m = measure q; U(float(m), 0, 0) q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "index feedback",
			text: `qubit[2] q; bit m = measure q[0]; reset q[int(m)];`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "scalar measurement",
			text: `qubit q; bool m = measure q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "compound measurement",
			text: `qubit q; bit m; m ^= measure q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "nonzero bit initializer",
			text: `bit[2] m = "01";`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "bit assignment",
			text: `bit m; m = 1;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "classical array",
			text: `array[int[32], 2] a = {1, 2};`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "missing input",
			text: `input float a; qubit q; U(a, 0, 0) q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "classical output",
			text: `output int n;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "timing",
			text: `duration d = 10ns;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "duration gate",
			text: `qubit q; U(0,0,0)[10ns] q;`,
			want: lowering.ErrNotStatic,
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

		got, err := lowering.Lower(input)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want=%v", c.name, err, c.want)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}

		if !ir.Equal(input, before) {
			t.Errorf("%s: input modified on error", c.name)
		}
	}
}

func TestLower_invalidCircuit(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
	}{
		{
			name: "nilCircuit",
		},
		{
			name: "nilOperation",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					nil,
				},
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
		got, err := lowering.Lower(c.circuit)
		if err == nil {
			t.Errorf("%s: expected error", c.name)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}
	}
}

func TestLower_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "duplicateOperand",
			text: `qubit q; ctrl @ U(0,0,0) q, q;`,
		},
		{
			name: "qubitOutOfBounds",
			text: `qubit[2] q; U(0,0,0) q[2];`,
		},
		{
			name: "divisionByZero",
			text: `qubit q; U(1/0,0,0) q;`,
		},
		{
			name: "nonFiniteParameter",
			text: `qubit q; U(sqrt(-1),0,0) q;`,
		},
		{
			name: "broadcastSizeMismatch",
			text: `qubit[2] a; qubit[3] b; ctrl @ U(0,0,0) a, b;`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		got, err := lowering.Lower(circuit)
		if err == nil {
			t.Errorf("%s: expected error", c.name)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
		}
	}
}

func TestLower_examples(t *testing.T) {
	cases := []struct {
		name string
	}{
		{
			name: "bell",
		},
		{
			name: "qft",
		},
		{
			name: "grover",
		},
		{
			name: "shor15",
		},
		{
			name: "quantum_counting",
		},
		{
			name: "qsp",
		},
		{
			name: "stdgates",
		},
		{
			name: "deutsch_jozsa_balanced",
		},
		{
			name: "deutsch_jozsa_constant",
		},
	}

	for _, c := range cases {
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}

		t.Chdir("..")
		input, err := compiler.CompileFile(filepath.Join("testdata", c.name+".qasm"))
		t.Chdir(dir)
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

func TestLower_numericAngleToBit(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{
			name: "halfTurn",
			text: `angle[4] a = pi; uint[4] n = uint[4](bit[4](a)); qubit[n] q;`,
			want: 8,
		},
		{
			name: "negative",
			text: `angle[4] a = -pi/2; uint[4] n = uint[4](bit[4](a)); qubit[n] q;`,
			want: 12,
		},
		{
			name: "wrapped",
			text: `angle[4] a = 5*pi/2; uint[4] n = uint[4](bit[4](a)); qubit[n] q;`,
			want: 4,
		},
		{
			name: "zero",
			text: `angle[4] a; uint[4] n = uint[4](bit[4](a)); qubit[n] q;`,
			want: 0,
		},
		{
			name: "explicitCast",
			text: `uint[4] n = uint[4](bit[4](angle[4](pi))); qubit[n] q;`,
			want: 8,
		},
		{
			name: "assignment",
			text: `angle[4] a; a = pi/2; uint[4] n = uint[4](bit[4](a)); qubit[n] q;`,
			want: 4,
		},
		{
			name: "arithmetic",
			text: `angle[4] a = pi/2; a += pi/2; uint[4] n = uint[4](bit[4](a)); qubit[n] q;`,
			want: 8,
		},
		{
			name: "subroutine",
			text: `def echo(angle[4] a) -> angle[4] { return a; } uint[4] n = uint[4](bit[4](echo(pi))); qubit[n] q;`,
			want: 8,
		},
		{
			name: "singleBit",
			text: `angle[1] a = pi; uint[1] n = uint[1](bit[1](a)); qubit[n] q;`,
			want: 1,
		},
		{
			name: "fullWidth",
			text: `angle[64] a = pi / 4611686018427387904.0; uint[64] n = uint[64](bit[64](a)); qubit[n] q;`,
			want: 2,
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

		if got := len(resolved.Qubits); got != c.want {
			t.Errorf("%s: qubits=%d, want=%d", c.name, got, c.want)
		}
	}
}

func TestLower_invalidNumericAngleToBit(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "widerRegister",
			text: `angle[4] a = pi; bit[8] b = bit[8](a);`,
			want: "angle to bit width mismatch",
		},
		{
			name: "narrowerRegister",
			text: `angle[4] a = pi; bit[2] b = bit[2](a);`,
			want: "angle to bit width mismatch",
		},
		{
			name: "implicitWidth",
			text: `angle[1] a = pi; bit b = bit(a);`,
			want: "angle to bit requires an explicit width",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile(%q): %v", c.name, c.text, err)
			continue
		}

		if _, err := lowering.Lower(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: lower(%q): got=%v, want=%q", c.name, c.text, err, c.want)
		}
	}
}

func TestLower_nopAndUnaryPlus(t *testing.T) {
	type want struct {
		Wires  int
		Qubits [][]ir.Qubit
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "nopOperands",
			text: `qubit[+2] q; nop; nop q, q[0]; nop $7, $7; nop q, $7;`,
			want: want{
				Wires: 3,
				Qubits: [][]ir.Qubit{
					{0, 1, 0},
					{2, 2},
					{0, 1, 2},
				},
			},
		},
		{
			name: "unaryPlusAngle",
			text: `angle[4] a = pi; qubit[+uint[4](bit[4](+a))] q;`,
			want: want{
				Wires:  8,
				Qubits: nil,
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

		if len(resolved.Qubits) != c.want.Wires {
			t.Errorf("%s: wires=%d, want=%d", c.name, len(resolved.Qubits), c.want.Wires)
		}

		if len(resolved.Ops) != len(c.want.Qubits) {
			t.Errorf("%s: operations=%d, want=%d", c.name, len(resolved.Ops), len(c.want.Qubits))
			continue
		}

		for i, op := range resolved.Ops {
			nop, ok := op.(*ir.Nop)
			if !ok {
				t.Errorf("%s: operation[%d]=%T, want=*ir.Nop", c.name, i, op)
				continue
			}

			if len(nop.Operands) != 0 {
				t.Errorf("%s: operation[%d] has unresolved operands", c.name, i)
			}

			if !reflect.DeepEqual(nop.Qubits, c.want.Qubits[i]) {
				t.Errorf("%s: operation[%d]=%v, want=%v", c.name, i, nop.Qubits, c.want.Qubits[i])
			}
		}
	}
}
