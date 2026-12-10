package executor_test

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/environ"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
	"github.com/itsubaki/qasm/parser"
	"github.com/itsubaki/qasm/visitor"
)

func ExampleExecute() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		qubit q;
		x q;
		bit m = measure q;
		if (m) { reset q; }
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	circuit, err = optimizer.Optimize(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Clbits["m"])
	fmt.Println(result.Q.Probability())

	// Output:
	// [true]
	// [1 0]
}

func TestExecute(t *testing.T) {
	cases := []struct {
		name string
		text string
		want map[string]any
		bits map[string][]bool
	}{
		{
			name: "feedback",
			text: `include "stdgates.inc"; qubit q; x q;
				bit m = measure q; int count = 0;
				while (m) { count += 1; if (count == 2) { reset q; }
					m = measure q; if (!m) { break; } continue; }
				if (!m) { count += 1; } else { count = 100; }`,
			want: map[string]any{"count": int64(3)},
			bits: map[string][]bool{"m": {false}},
		},
		{
			name: "loops and end",
			text: `int total; for int i in [4:-1:0] {
				if (i == 3) { continue; } if (i == 1) { break; } total += i; }
				for int j in {2, 3} { total += j; } end; total = -1;`,
			want: map[string]any{"total": int64(11)},
		},
		{
			name: "lexical scope and recursion",
			text: `int n = 2;
				def f(int x) -> int { if (x == 0) { return n; } return f(x-1) + 1; }
				int result; { int n = 100; result = f(3); }`,
			want: map[string]any{"n": int64(2), "result": int64(5)},
		},
		{
			name: "return measurement",
			text: `include "stdgates.inc";
				def readout(qubit q) -> bit { x q; return measure q; }
				qubit q; bit m = readout(q);`,
			bits: map[string][]bool{"m": {true}},
		},
		{
			name: "arrays and alias",
			text: `include "stdgates.inc";
				qubit[3] q; let a = q[{2, 0}]; x a;
				bit[3] m = measure q; m[{2, 0}] = m[{0, 2}];
				array[int[32], 2, 2] data = {{1, 2}, {3, 4}};
				data[1, 0] += 5; int n = data[1][0];`,
			want: map[string]any{"data": []any{
				[]any{int64(1), int64(2)},
				[]any{int64(8), int64(4)},
			}, "n": int64(8)},
			bits: map[string][]bool{"m": {true, false, true}},
		},
		{
			name: "array reference parameters",
			text: `def f(readonly array[int[32], #dim=2] a, mutable array[float, 2] b) -> int {
					b[1] = a[1, 0]; return a[0, 1]; }
				array[int[32], 2, 2] a = {{1, 2}, {3, 4}};
				array[float, 2] b = {0.0, 0.0}; int result = f(a, b);`,
			want: map[string]any{"a": []any{
				[]any{int64(1), int64(2)},
				[]any{int64(3), int64(4)},
			}, "b": []any{0.0, 3.0}, "result": int64(2)},
		},
		{
			name: "switch matching before default",
			text: `bit[2] m = "10"; int result;
				switch (int(m)) { default { result = 100; } case 1, 2 { result = 7; } }`,
			want: map[string]any{"result": int64(7)},
			bits: map[string][]bool{"m": {true, false}},
		},
		{
			name: "bitwise and casts",
			text: `bit[4] a = "1010"; bit[4] b = ~a;
				b ^= "0011"; b <<= 1; a[0:2] = "011";
				uint[4] u = 15; u += 1; int[4] i = 15;
				float f = sqrt(4) + sin(pi/2) + mod(5, 2);`,
			want: map[string]any{"u": uint(0), "i": int64(-1), "f": 4.0},
			bits: map[string][]bool{"a": {false, true, true, false}, "b": {true, true, false, false}},
		},
		{
			name: "short circuit",
			text: `bool a = false && (1/0 == 0); bool b = true || (1/0 == 0);`,
			want: map[string]any{"a": false, "b": true},
		},
		{
			name: "sliced arrays and overlapping assignment",
			text: `array[int, 3] a = {1, 2, 3}; a[{2, 0}] = a[{0, 2}];
				int sum; for int i in a { sum += i; }`,
			want: map[string]any{"a": []any{int64(3), int64(2), int64(1)}, "sum": int64(6)},
		},
		{
			name: "classical register parameters",
			text: `def f(bit[2] bits) -> bit[2] { bits[0] = true; return bits; }
                bit[2] b = "00"; bit[2] out = f(b); bool eq = out == 2;`,
			want: map[string]any{"eq": true},
			bits: map[string][]bool{"b": {false, false}, "out": {true, false}},
		},
		{
			name: "array of bit registers",
			text: `array[bit[2], 2] a = {"00", "10"}; a[0][1] = true; bit[2] out = a[0];`,
			want: map[string]any{"a": []any{
				[]bool{false, true},
				[]bool{true, false},
			}},
			bits: map[string][]bool{"out": {false, true}},
		},
		{
			name: "empty multidimensional array references",
			text: `def f(mutable array[int, 0, 2] a) {} array[int, 0, 2] a; f(a);`,
			want: map[string]any{"a": []any{}},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithMaxSteps(10000))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		for name, want := range c.want {
			if got := result.Variables[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s: got=%v (%T), want=%v (%T)", c.name, name, got, got, want, want)
			}
		}

		for name, want := range c.bits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, want)
			}
		}
	}
}

func TestExecute_gates(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []complex128
	}{
		{
			name: "Bell",
			text: `qubit[2] q; h q[0]; cx q[0], q[1];`,
			want: []complex128{complex(1/math.Sqrt2, 0), 0, 0, complex(1/math.Sqrt2, 0)},
		},
		{
			name: "composite inverse",
			text: `gate g(a) q { h q; p(a) q; } qubit q; g(pi/3) q; inv @ g(pi/3) q;`,
			want: []complex128{1, 0},
		},
		{
			name: "composite repetition",
			text: `gate g q { x q; z q; } qubit q; pow(2) @ g q;`,
			want: []complex128{-1, 0},
		},
		{
			name: "fractional composite power",
			text: `gate g q { h q; z q; h q; } qubit q; pow(0.5) @ g q;`,
			want: []complex128{(1 + 1i) / 2, (1 - 1i) / 2},
		},
		{
			name: "controlled composite phase",
			text: `gate g q { gphase(pi); x q; } qubit[2] q;
				x q[0]; ctrl @ g q[0], q[1];`,
			want: []complex128{0, 0, 0, -1},
		},
		{
			name: "power of controlled gate",
			text: `qubit[2] q; x q[0]; pow(0.5) @ ctrl @ x q[0], q[1];`,
			want: []complex128{0, 0, (1 + 1i) / 2, (1 - 1i) / 2},
		},
		{
			name: "controlled powered gate",
			text: `qubit[2] q; x q[0]; ctrl @ pow(0.5) @ x q[0], q[1];`,
			want: []complex128{0, 0, (1 + 1i) / 2, (1 - 1i) / 2},
		},
		{
			name: "power of negative controlled gate",
			text: `qubit[2] q; pow(0.5) @ negctrl @ x q[0], q[1];`,
			want: []complex128{(1 + 1i) / 2, (1 - 1i) / 2, 0, 0},
		},
		{
			name: "controlled negative powered gate",
			text: `qubit[2] q; negctrl @ pow(0.5) @ x q[0], q[1];`,
			want: []complex128{(1 + 1i) / 2, (1 - 1i) / 2, 0, 0},
		},
		{
			name: "mixed controls and global phase",
			text: `qubit[3] q; h q; ctrl @ negctrl @ gphase(pi) q[0], q[2];`,
			want: []complex128{complex(1/math.Sqrt(8), 0), complex(1/math.Sqrt(8), 0), complex(1/math.Sqrt(8), 0), complex(1/math.Sqrt(8), 0), complex(-1/math.Sqrt(8), 0), complex(1/math.Sqrt(8), 0), complex(-1/math.Sqrt(8), 0), complex(1/math.Sqrt(8), 0)},
		},
		{
			name: "fractional swap",
			text: `qubit[2] q; x q[1]; pow(0.5) @ swap q[0], q[1];`,
			want: []complex128{0, (1 + 1i) / 2, (1 - 1i) / 2, 0},
		},
		{
			name: "modifier order",
			text: `qubit q; x q; inv @ pow(0.5) @ z q;`,
			want: []complex128{0, -1i},
		},
		{
			name: "power after inverse",
			text: `qubit q; x q; pow(0.5) @ inv @ z q;`,
			want: []complex128{0, 1i},
		},
		{
			name: "fractional composite phase",
			text: `gate g q { gphase(pi/2); x q; } qubit q; pow(0.5) @ g q;`,
			want: []complex128{complex(1/math.Sqrt2, 0), complex(0, 1/math.Sqrt2)},
		},
		{
			name: "rotated conjugate eigenphases",
			text: `qubit q; pow(0.5) @ rx(pi) q;`,
			want: []complex128{complex(1/math.Sqrt2, 0), complex(0, -1/math.Sqrt2)},
		},
		{
			name: "fractional power conjugate eigenphases",
			text: `qubit q; h q; pow(0.5) @ rz(pi) q;`,
			want: []complex128{cmplx.Exp(-1i*math.Pi/4) / math.Sqrt2, cmplx.Exp(1i*math.Pi/4) / math.Sqrt2},
		},
		{
			name: "negative and zero powers",
			text: `qubit q; pow(-1) @ s q; pow(0) @ x q;`,
			want: []complex128{1, 0},
		},
		{
			name: "phase before allocation",
			text: `gphase(pi/2); qubit q;`,
			want: []complex128{1i, 0},
		},
		{
			name: "zero qubits phase",
			text: `gphase(pi/2);`,
			want: []complex128{1i},
		},
		{
			name: "empty register",
			text: `qubit[0] q; x q; bit[0] m = measure q; reset q;`,
			want: []complex128{1},
		},
		{
			name: "controlled identity",
			text: `gate g a, b {} qubit[3] q; x q[0]; ctrl @ g q[0], q[1], q[2];`,
			want: []complex128{0, 0, 0, 0, 1, 0, 0, 0},
		},
		{
			name: "gate loop parameter",
			text: `gate g(n) q { for int i in [1:int(n)] { x q; } }
				qubit q; g(3) q;`,
			want: []complex128{0, 1},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile("include \"stdgates.inc\";\n" + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithMaxSteps(100000))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Amplitude(); !closeAmplitudes(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_visitor(t *testing.T) {
	cases, err := filepath.Glob("../testdata/*.qasm")
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range cases {
		if strings.HasPrefix(filepath.Base(path), "invalid") {
			continue
		}

		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		// Fixture includes are written relative to the repository root.
		source := strings.ReplaceAll(string(text), "\"testdata/", "\"../testdata/")
		circuit, err := compiler.Compile(source)
		if err != nil {
			t.Errorf("%s: compile: %v", path, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithRand(func() float64 { return 0.4 }))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}

		program, err := parser.Parse(source)
		if err != nil {
			t.Fatal(err)
		}

		sim := q.New()
		sim.SetRand(func() float64 { return 0.4 })
		if err := visitor.New(sim, environ.New()).Run(program); err != nil {
			t.Errorf("%s: visitor: %v", path, err)
			continue
		}

		if sim.NumQubits() == 0 {
			continue
		}

		if got, want := result.Q.Amplitude(), sim.Amplitude(); !closeAmplitudes(got, want) {
			t.Errorf("%s: state differs from visitor", path)
		}
	}
}

func closeAmplitudes(got, want []complex128) bool {
	if len(got) != len(want) {
		return false
	}

	for i := range got {
		if cmplx.Abs(got[i]-want[i]) > 1e-8 {
			return false
		}
	}

	return true
}

func TestExecute_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "index",
			text: `qubit q; U(0,0,0) q[1];`,
			want: "out of range",
		},
		{
			name: "range",
			text: `qubit[2] q; U(0,0,0) q[0:2];`,
			want: "out of range",
		},
		{
			name: "zero step",
			text: `for int i in [0:0:2] {}`,
			want: "step",
		},
		{
			name: "negative shift",
			text: `int i = 1 << -1;`,
			want: "negative shift",
		},
		{
			name: "broadcast",
			text: `qubit[2] a; qubit[3] b; ctrl @ U(0,0,0) a,b;`,
			want: "broadcast",
		},
		{
			name: "same operand",
			text: `qubit q; ctrl @ U(0,0,0) q,q;`,
			want: "duplicate",
		},
		{
			name: "bit sizes",
			text: `bit[2] b = "100";`,
			want: "size mismatch",
		},
		{
			name: "array sizes",
			text: `array[int, 2] a = {1};`,
			want: "size mismatch",
		},
		{
			name: "array rank",
			text: `def f(readonly array[int, #dim=2] a) {} array[int, 2] a; f(a);`,
			want: "rank mismatch",
		},
		{
			name: "array element type",
			text: `def f(mutable array[float, 2] a) {} array[int, 2] a; f(a);`,
			want: "element type mismatch",
		},
		{
			name: "missing input",
			text: `input int n;`,
			want: "missing input",
		},
		{
			name: "division by zero",
			text: `float f = 1.0/0.0;`,
			want: "division by zero",
		},
		{
			name: "math domain",
			text: `float f = sqrt(-1);`,
			want: "non-finite",
		},
		{
			name: "missing return",
			text: `def f() -> int {} int n = f();`,
			want: "did not return",
		},
		{
			name: "unsupported type",
			text: `complex[float] c;`,
			want: "unsupported runtime type",
		},
		{
			name: "negative size",
			text: `int n = -1; qubit[n] q;`,
			want: "invalid size",
		},
		{
			name: "readonly forwarding",
			text: `def mutate(mutable array[int, 2] a) { a[0] = 3; }
                def forward(readonly array[int, 2] a) { mutate(a); }
                array[int, 2] a = {1, 2}; forward(a);`,
			want: "readonly",
		},
		{
			name: "dynamic control count",
			text: `int n = 0; qubit[2] q; ctrl(n) @ U(0,0,0) q[0],q[1];`,
			want: "control count",
		},
		{
			name: "fractional local matrix limit",
			text: `gate g a,b,c,d,e,f,g,h,i,j,k { U(pi,0,pi) a; U(pi,0,pi) b;
                U(pi,0,pi) c; U(pi,0,pi) d; U(pi,0,pi) e; U(pi,0,pi) f;
                U(pi,0,pi) g; U(pi,0,pi) h; U(pi,0,pi) i; U(pi,0,pi) j; U(pi,0,pi) k; }
                qubit[11] q; pow(0.5) @ g q[0],q[1],q[2],q[3],q[4],q[5],q[6],q[7],q[8],q[9],q[10];`,
			want: "at most 10",
		},
		{
			name: "non-integer index",
			text: `qubit[2] q; U(0,0,0) q[0.5];`,
			want: "integer",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%q", c.name, err, c.want)
		}
	}
}

func TestExecute_options(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		options []executor.Option
		want    error
		value   any
	}{
		{
			name:    "qubit limit",
			text:    `qubit[30] q;`,
			options: []executor.Option{executor.WithMaxQubits(2)},
			want:    executor.ErrTooManyQubits,
		},
		{
			name:    "step limit",
			text:    `while (true) {}`,
			options: []executor.Option{executor.WithMaxSteps(10)},
			want:    executor.ErrStepLimit,
		},
		{
			name:    "gate repetition limit",
			text:    `qubit q; pow(1000) @ U(0,0,0) q;`,
			options: []executor.Option{executor.WithMaxSteps(10)},
			want:    executor.ErrStepLimit,
		},
		{
			name:    "input",
			text:    `input int n; int result = n*2;`,
			options: []executor.Option{executor.WithInputs(map[string]any{"n": int64(3)})},
			value:   int64(6),
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, c.options...)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want)
			continue
		}

		if c.value != nil && !reflect.DeepEqual(result.Variables["result"], c.value) {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables["result"], c.value)
		}
	}
}

func TestExecute_resolved(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    []complex128
		bits    map[string][]bool
	}{
		{
			name: "measurement and reset",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Clbits: []ir.Wire{
					{
						Name: "m",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{0},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{0},
					},
				},
			},
			want: []complex128{1, 0},
			bits: map[string][]bool{"m": {true}},
		},
		{
			name: "composite local operands",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{2},
					},
					&ir.Gate{Name: "g", Qubits: []ir.Qubit{2, 1, 0},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.Ctrl,
								Count: 1,
							},
						},
						Body: []ir.Op{
							&ir.Gate{
								Name:   "h",
								Qubits: []ir.Qubit{0},
							},
							&ir.Barrier{},
							&ir.Gate{
								Name:   "cx",
								Qubits: []ir.Qubit{0, 1},
							},
						},
					},
				},
			},
			want: []complex128{0, complex(1/math.Sqrt2, 0), 0, 0, 0, 0, 0, complex(1/math.Sqrt2, 0)},
		},

		{
			name: "duplicate wire labels",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "wire",
					},
					{
						Name: "wire",
					},
				},
				Clbits: []ir.Wire{
					{
						Name: "wire",
					},
					{
						Name: "wire",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{1},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{0, 1},
						Clbits: []ir.Clbit{0, 1},
					},
				},
			},
			want: []complex128{0, 1, 0, 0},
			bits: map[string][]bool{"wire": {false, true}},
		},
	}

	for _, c := range cases {
		result, err := executor.Execute(c.circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Amplitude(); !closeAmplitudes(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}

		for name, want := range c.bits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, want)
			}
		}
	}
}

func TestExecute_reusable(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "gate and measurement feedback",
			text: `include "stdgates.inc"; gate g(a) q { h q; p(a) q; }
 qubit q; g(pi/3) q; bit m = measure q; if (m) { reset q; }`,
		},
		{
			name: "array dimensions",
			text: `int n = 2; array[int, n] a = {1, 2}; a[0] = 3; n = 1;`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		want, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		first, err := executor.Execute(circuit, executor.WithRand(func() float64 { return 0.8 }))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		second, err := executor.Execute(circuit, executor.WithRand(func() float64 { return 0.8 }))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(circuit, want) {
			t.Errorf("%s: changed input circuit", c.name)
		}

		if first.Q == second.Q || !closeAmplitudes(first.Q.Amplitude(), second.Q.Amplitude()) {
			t.Errorf("%s: executions did not produce independent matching states", c.name)
		}

		if !reflect.DeepEqual(first.Variables, second.Variables) || !reflect.DeepEqual(first.Clbits, second.Clbits) {
			t.Errorf("%s: executions did not produce matching classical values", c.name)
		}
	}
}

func TestExecute_hardwareQubits(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		want      map[int64]q.Qubit
		amplitude []complex128
	}{
		{
			name:      "sparse physical labels",
			text:      `U(pi,0,pi) $1000000000; U(pi,0,pi) $2; U(pi,0,pi) $1000000000;`,
			want:      map[int64]q.Qubit{1000000000: 0, 2: 1},
			amplitude: []complex128{0, -1i, 0, 0},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithMaxQubits(2))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(result.HardwareQubits, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, result.HardwareQubits, c.want)
		}

		if got := result.Q.Amplitude(); !closeAmplitudes(got, c.amplitude) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.amplitude)
		}
	}
}

func TestExecute_invalidCircuit(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name: "nil",
			want: "nil circuit",
		},
		{
			name: "invalid wire",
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
		{
			name: "unknown primitive",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "unknown",
						Qubits: []ir.Qubit{0},
					},
				},
			},
			want: "unknown primitive",
		},
		{
			name: "invalid signature",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "U",
						Qubits: []ir.Qubit{0},
					},
				},
			},
			want: "parameters",
		},
		{
			name: "undefined identifier",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.ExpressionStatement{
						Expression: &ir.Identifier{
							Name: "missing",
						},
					},
				},
			},
			want: "undefined identifier",
		},
		{
			name: "constant assignment",
			circuit: &ir.Circuit{Ops: []ir.Op{
				&ir.Declaration{
					Name: "n",
					Type: ir.Type{
						Kind: "int",
					},
					Value: &ir.Literal{
						Value: int64(1),
					},
					Constant: true,
				},
				&ir.Assignment{
					Target: &ir.Identifier{
						Name: "n",
					},
					Operator: "=",
					Value: &ir.Literal{
						Value: int64(2),
					},
				},
			}},
			want: "constant",
		},
	}

	for _, c := range cases {
		if _, err := executor.Execute(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%q", c.name, err, c.want)
		}
	}
}
