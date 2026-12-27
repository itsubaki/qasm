package lowering_test

import (
	"errors"
	"fmt"
	"math/cmplx"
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
		file string
	}{
		{
			name: "parenthesized void call",
			text: `def f() {} int n; (f());`,
		},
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
		{
			name: "typed arithmetic",
			text: `include "stdgates.inc";
			int[4] a = 7; a += 2; uint[4] b = 17; float[32] c = 0.3;
			angle[4] d = angle[4]("1000"); qubit q;
			rx(a+int(b)+c+d) q; rz(float(uint[64]("1000000000000000000000000000000000000000000000000000000000000001"))) q;`,
		},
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
		{
			name: "broadcast",
			text: `include "stdgates.inc"; qubit[3] q; qubit c;
			x c; h q; ctrl @ rz(pi/3) c, q;`,
		},
		{
			name: "gate local indices and phase",
			text: `include "stdgates.inc";
			gate pair(a) p, q { h q; cx q, p; gphase(a); }
			qubit[4] q; x q[3]; negctrl @ inv @ pair(pi/7) q[0], q[3], q[2];
			pow(0.5) @ ctrl @ pair(pi/9) q[3], q[1], q[2];`,
		},
		{
			name: "modifier order",
			text: `include "stdgates.inc"; qubit[3] q; h q;
			pow(0.5) @ negctrl @ inv @ rx(pi/3) q[2], q[0];
			inv @ ctrl @ pow(-2) @ rz(pi/5) q[0], q[1];`,
		},
		{
			name: "gate loop and empty body",
			text: `include "stdgates.inc";
			gate empty p { }
			gate repeated(a) p { for int i in [0:2] { rx(a) p; barrier p; } }
			qubit[2] q; repeated(pi/8) q; ctrl @ empty q[1], q[0];`,
		},
		{
			name: "staticFunctionReturn",
			text: `def twice(float a) -> float { return a*2; }
			gate rotate(a) q { U(twice(a), 0, 0) q; }
			qubit q; rotate(pi/4) q;`,
		},
		{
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
		},
		{
			name: "example/bell",
			file: "testdata/bell.qasm",
		},
		{
			name: "example/qft",
			file: "testdata/qft.qasm",
		},
		{
			name: "example/grover",
			file: "testdata/grover.qasm",
		},
		{
			name: "example/shor15",
			file: "testdata/shor15.qasm",
		},
		{
			name: "example/quantum_counting",
			file: "testdata/quantum_counting.qasm",
		},
		{
			name: "example/qsp",
			file: "testdata/qsp.qasm",
		},
		{
			name: "example/stdgates",
			file: "testdata/stdgates.qasm",
		},
		{
			name: "example/deutsch_jozsa_balanced",
			file: "testdata/deutsch_jozsa_balanced.qasm",
		},
		{
			name: "example/deutsch_jozsa_constant",
			file: "testdata/deutsch_jozsa_constant.qasm",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var input *ir.Circuit
			var err error
			if c.file != "" {
				t.Chdir("..")
				input, err = compiler.CompileFile(c.file)
			} else {
				input, err = compiler.Compile(c.text)
			}
			if err != nil {
				t.Fatalf("compile: %v", err)
			}

			before, err := ir.Clone(input)
			if err != nil {
				t.Fatalf("clone: %v", err)
			}

			// Compare amplitudes directly, including the global phase, and use identical
			// randomness to compare measurement and reset behavior.
			execOptions := []executor.Option{
				executor.WithRand(func() float64 { return 0.37 }),
				executor.WithMaxSteps(1_000_000),
			}

			direct, err := executor.Execute(input, execOptions...)
			if err != nil {
				t.Fatalf("execute input: %v", err)
			}

			resolved, err := lowering.Lower(input)
			if err != nil {
				t.Fatalf("lower: %v", err)
			}

			if !ir.Equal(input, before) {
				t.Error("input modified")
			}

			for _, op := range resolved.Ops {
				switch op := op.(type) {
				case *ir.Gate, *ir.Measurement:
				case *ir.Reset:
					if op.Operand != nil {
						t.Error("unresolved reset")
					}
				case *ir.Barrier:
					if len(op.Operands) != 0 {
						t.Error("unresolved barrier")
					}
				default:
					t.Errorf("unresolved operation %T", op)
				}
			}

			if err := ir.Validate(resolved); err != nil {
				t.Fatalf("validate: %v", err)
			}

			got, err := executor.Execute(resolved, execOptions...)
			if err != nil {
				t.Fatalf("execute resolved: %v", err)
			}

			if len(got.Q.Amplitude()) != len(direct.Q.Amplitude()) {
				t.Fatalf("lowered circuit has %d amplitudes, want %d", len(got.Q.Amplitude()), len(direct.Q.Amplitude()))
			}

			for i, v := range direct.Q.Amplitude() {
				if diff := cmplx.Abs(v - got.Q.Amplitude()[i]); diff > 1e-10 {
					t.Errorf("amplitude[%d]=%v, want=%v", i, got.Q.Amplitude()[i], v)
				}
			}

			for label, bits := range direct.Clbits {
				// Empty registers have no wires or source bindings in resolved IR.
				if len(bits) > 0 && !reflect.DeepEqual(got.Clbits[label], bits) {
					t.Errorf("clbits[%s]=%v, want=%v", label, got.Clbits[label], bits)
				}
			}

			// Lower the resolved circuit again and check that it remains unchanged.
			again, err := lowering.Lower(resolved)
			if err != nil {
				t.Fatalf("lower resolved: %v", err)
			}

			if !ir.Equal(again, resolved) {
				t.Error("resolved circuit changed on second lowering")
			}

			optimized, err := optimizer.Optimize(resolved)
			if err != nil {
				t.Fatalf("optimize: %v", err)
			}

			if _, err := executor.Execute(optimized, execOptions...); err != nil {
				t.Errorf("execute optimized: %v", err)
			}
		})
	}
}

func TestLower_notStatic(t *testing.T) {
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
		{
			name: "qubitAllocation",
			text: `def parameter() -> float { qubit tmp; return 0; }
			gate g q { U(parameter(), 0, 0) q; }
			qubit q; g q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "reset",
			text: `qubit q;
			def parameter() -> float { reset q; return 0; }
			gate g p { U(parameter(), 0, 0) p; }
			g q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "measurement",
			text: `qubit q;
			def parameter() -> float { measure q; return 0; }
			gate g p { U(parameter(), 0, 0) p; }
			g q;`,
			want: lowering.ErrNotStatic,
		},
		{
			name: "hardwareQubit",
			text: `def parameter() -> float { U(pi, 0, pi) $0; return 0; }
			gate g q { U(parameter(), 0, 0) q; }
			qubit q; g q;`,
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
			t.Errorf("%s: clone: %v", c.name, err)
			continue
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
		want    string
	}{
		{
			name: "void call in assignment",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
					},
					&ir.Declaration{
						Name: "n",
						Type: ir.Type{
							Kind: "int",
						},
					},
					&ir.Assignment{
						Target: &ir.Identifier{
							Name: "n",
						},
						Operator: "=",
						Value: &ir.CallExpr{
							Name: "f",
						},
					},
				},
			},
			want: "void function",
		},
		{
			name: "nilCircuit",
			want: "nil circuit",
		},
		{
			name: "nilOperation",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					nil,
				},
			},
			want: "unsupported operation",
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
			want: "out of range",
		},
	}

	for _, c := range cases {
		got, err := lowering.Lower(c.circuit)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Lower() error = %v, want error containing %q", c.name, err, c.want)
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
		want string
	}{
		{
			name: "unsized angle product",
			text: `angle a = pi; angle b = pi; float c = a * b;`,
			want: "cannot multiply two angles",
		},
		{
			name: "duplicateOperand",
			text: `qubit q; ctrl @ U(0,0,0) q, q;`,
			want: "duplicate qubit",
		},
		{
			name: "qubitOutOfBounds",
			text: `qubit[2] q; U(0,0,0) q[2];`,
			want: "index 2 out of range",
		},
		{
			name: "divisionByZero",
			text: `qubit q; U(1/0,0,0) q;`,
			want: "division by zero",
		},
		{
			name: "nonFiniteParameter",
			text: `qubit q; U(sqrt(-1),0,0) q;`,
			want: "non-finite number",
		},
		{
			name: "broadcastSizeMismatch",
			text: `qubit[2] a; qubit[3] b; ctrl @ U(0,0,0) a, b;`,
			want: "gate broadcast size mismatch",
		},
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
		{
			name: "nopIndex",
			text: `qubit[2] q; nop q[2];`,
			want: "index 2 out of range",
		},
		{
			name: "unaryPlusBoolean",
			text: `bool b = +true;`,
			want: "unexpected type: bool",
		},
		{
			name: "unaryPlusQubit",
			text: `qubit q; int n = +q;`,
			want: "unexpected type: lowering.register",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		got, err := lowering.Lower(circuit)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want containing %q", c.name, err, c.want)
		}

		if got != nil {
			t.Errorf("%s: returned partial circuit", c.name)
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
