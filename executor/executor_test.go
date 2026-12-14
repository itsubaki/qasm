package executor_test

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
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

func ExampleExecute_compoundMeasurement() {
	circuit, err := compiler.Compile(`
		OPENQASM 3.0;
		qubit q;
		reset q;
		U(pi, 0, pi) q;
		bit parity = "1";
		parity ^= measure q;
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Clbits["parity"])

	// Output:
	// [false]
}

func ExampleExecute_classicalOperations() {
	circuit, err := compiler.Compile(`
		OPENQASM 3.0;
		uint[32] count = 2;
		float[64] sum = count + 1.5;
		array[int[64], 2, 2] data = {{1, 2}, {3, 4}};
		array[int[64], 2] column = data[0:1, 0];
		angle[4] phase = angle[4]("1000");
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Variables["sum"])
	fmt.Println(result.Variables["column"])
	fmt.Println(result.Variables["phase"] == math.Pi)

	// Output:
	// 3.5
	// [1 3]
	// true
}

func ExampleExecute_nop() {
	circuit, err := compiler.Compile(`
        qubit q;
        nop;
        nop q, q;
        U(+pi, 0, pi) q;
    `)
	if err != nil {
		panic(err)
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%.0f\n", result.Q.Probability())

	// Output:
	// [0 1]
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
			want: map[string]any{
				"count": int64(3),
			},
			bits: map[string][]bool{
				"m": {
					false,
				},
			},
		},
		{
			name: "loops and end",
			text: `int total; for int i in [4:-1:0] {
				if (i == 3) { continue; } if (i == 1) { break; } total += i; }
				for int j in {2, 3} { total += j; } end; total = -1;`,
			want: map[string]any{
				"total": int64(11),
			},
		},
		{
			name: "lexical scope and recursion",
			text: `int n = 2;
				def f(int x) -> int { if (x == 0) { return n; } return f(x-1) + 1; }
				int result; { int n = 100; result = f(3); }`,
			want: map[string]any{
				"n":      int64(2),
				"result": int64(5),
			},
		},
		{
			name: "return measurement",
			text: `include "stdgates.inc";
				def readout(qubit q) -> bit { x q; return measure q; }
				qubit q; bit m = readout(q);`,
			bits: map[string][]bool{
				"m": {
					true,
				},
			},
		},
		{
			name: "arrays and alias",
			text: `include "stdgates.inc";
				qubit[3] q; let a = q[{2, 0}]; x a;
				bit[3] m = measure q; m[{2, 0}] = m[{0, 2}];
				array[int[32], 2, 2] data = {{1, 2}, {3, 4}};
				data[1, 0] += 5; int n = data[1][0];`,
			want: map[string]any{
				"data": []any{
					[]any{
						int64(1),
						int64(2),
					},
					[]any{
						int64(8),
						int64(4),
					},
				},
				"n": int64(8),
			},
			bits: map[string][]bool{
				"m": {
					true,
					false,
					true,
				},
			},
		},
		{
			name: "array reference parameters",
			text: `def f(readonly array[int[32], #dim=2] a, mutable array[float, 2] b) -> int {
					b[1] = a[1, 0]; return a[0, 1]; }
				array[int[32], 2, 2] a = {{1, 2}, {3, 4}};
				array[float, 2] b = {0.0, 0.0}; int result = f(a, b);`,
			want: map[string]any{
				"a": []any{
					[]any{
						int64(1),
						int64(2),
					},
					[]any{
						int64(3),
						int64(4),
					},
				},
				"b": []any{
					0.0,
					3.0,
				},
				"result": int64(2),
			},
		},
		{
			name: "switch matching before default",
			text: `bit[2] m = "10"; int result;
				switch (int(m)) { default { result = 100; } case 1, 2 { result = 7; } }`,
			want: map[string]any{
				"result": int64(7),
			},
			bits: map[string][]bool{
				"m": {
					true,
					false,
				},
			},
		},
		{
			name: "bitwise and casts",
			text: `bit[4] a = "1010"; bit[4] b = ~a;
				b ^= "0011"; b <<= 1; a[0:2] = "011";
				uint[4] u = 15; u += 1; int[4] i = 15;
				float f = sqrt(4) + sin(pi/2) + mod(5, 2);`,
			want: map[string]any{
				"u": uint(0),
				"i": int64(-1),
				"f": 4.0,
			},
			bits: map[string][]bool{
				"a": {
					false,
					true,
					true,
					false,
				},
				"b": {
					true,
					true,
					false,
					false,
				},
			},
		},
		{
			name: "short circuit",
			text: `bool a = false && (1/0 == 0); bool b = true || (1/0 == 0);`,
			want: map[string]any{
				"a": false,
				"b": true,
			},
		},
		{
			name: "sliced arrays and overlapping assignment",
			text: `array[int, 3] a = {1, 2, 3}; a[{2, 0}] = a[{0, 2}];
				int sum; for int i in a { sum += i; }`,
			want: map[string]any{
				"a": []any{
					int64(3),
					int64(2),
					int64(1),
				},
				"sum": int64(6),
			},
		},
		{
			name: "classical register parameters",
			text: `def f(bit[2] bits) -> bit[2] { bits[0] = true; return bits; }
                bit[2] b = "00"; bit[2] out = f(b); bool eq = out == 2;`,
			want: map[string]any{
				"eq": true,
			},
			bits: map[string][]bool{
				"b": {
					false,
					false,
				},
				"out": {
					true,
					false,
				},
			},
		},
		{
			name: "array of bit registers",
			text: `array[bit[2], 2] a = {"00", "10"}; a[0][1] = true; bit[2] out = a[0];`,
			want: map[string]any{
				"a": []any{
					[]bool{
						false,
						true,
					},
					[]bool{
						true,
						false,
					},
				},
			},
			bits: map[string][]bool{
				"out": {
					false,
					true,
				},
			},
		},
		{
			name: "empty multidimensional array references",
			text: `def f(mutable array[int, 0, 2] a) {} array[int, 0, 2] a; f(a);`,
			want: map[string]any{
				"a": []any{},
			},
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

func TestExecute_evaluationOrder(t *testing.T) {
	cases := []struct {
		name string
		text string
		want map[string]any
		bits map[string][]bool
	}{
		{
			name: "compound integer value before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[int[64], 1] a) -> int[64] {
					a[0] = 9;
					return 2;
				}
				array[int[64], 1] a = {5};
				a[0] += rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					int64(7),
				},
			},
		},
		{
			name: "compound scalar bit value before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit, 1] a) -> bit {
					a[0] = "0";
					return "1";
				}
				array[bit, 1] a = {"1"};
				a[0] ^= rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					false,
				},
			},
		},
		{
			name: "compound bit register copied before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit[2], 1] a) -> bit[2] {
					a[0] = "00";
					return "01";
				}
				array[bit[2], 1] a = {"10"};
				a[0] ^= rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					[]bool{
						true,
						true,
					},
				},
			},
		},
		{
			name: "binary scalar bit value before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit, 1] a) -> bit {
					a[0] = "0";
					return "1";
				}
				array[bit, 1] a = {"1"};
				bit result = a[0] ^ rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					false,
				},
			},
			bits: map[string][]bool{
				"result": {
					false,
				},
			},
		},
		{
			name: "binary bit register copied before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit[2], 1] a) -> bit[2] {
					a[0] = "00";
					return "01";
				}
				array[bit[2], 1] a = {"10"};
				bit[2] result = a[0] ^ rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					[]bool{
						false,
						false,
					},
				},
			},
			bits: map[string][]bool{
				"result": {
					true,
					true,
				},
			},
		},
		{
			name: "scalar bit argument copied before later argument",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit, 1] a) -> bit {
					a[0] = "0";
					return "1";
				}
				def combine(bit left, bit right) -> bit {
					return left ^ right;
				}
				array[bit, 1] a = {"1"};
				bit result = combine(a[0], rhs(a));
			`,
			want: map[string]any{
				"a": []any{
					false,
				},
			},
			bits: map[string][]bool{
				"result": {
					false,
				},
			},
		},
		{
			name: "bit register argument copied before later argument",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit[2], 1] a) -> bit[2] {
					a[0] = "00";
					return "01";
				}
				def combine(bit[2] left, bit[2] right) -> bit[2] {
					return left ^ right;
				}
				array[bit[2], 1] a = {"10"};
				bit[2] result = combine(a[0], rhs(a));
			`,
			want: map[string]any{
				"a": []any{
					[]bool{
						false,
						false,
					},
				},
			},
			bits: map[string][]bool{
				"result": {
					true,
					true,
				},
			},
		},
		{
			name: "short circuit skips right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[int[64], 1] a) -> bool {
					a[0] += 1;
					return true;
				}
				array[int[64], 1] a = {0};
				bool conjunction = false && rhs(a);
				bool disjunction = true || rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					int64(0),
				},
				"conjunction": false,
				"disjunction": true,
			},
		},
		{
			name: "compound target index evaluated once",
			text: `
				OPENQASM 3.0;
				def index(mutable array[int[64], 2] a) -> int[64] {
					a[1] += 1;
					return 0;
				}
				def rhs(mutable array[int[64], 2] a) -> int[64] {
					a[0] = 9;
					return 2;
				}
				array[int[64], 2] a = {5, 0};
				a[index(a)] += rhs(a);
			`,
			want: map[string]any{
				"a": []any{
					int64(7),
					int64(1),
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

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		for name, want := range c.want {
			if got := result.Variables[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, want)
			}
		}

		for name, want := range c.bits {
			if got := result.Clbits[name]; !slices.Equal(got, want) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, want)
			}
		}
	}
}

func TestExecute_compoundMeasurement(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []bool
	}{
		{
			name: "scalar xor",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				U(pi, 0, pi) q;
				bit b = "1";
				b ^= measure q;
			`,
			want: []bool{
				false,
			},
		},
		{
			name: "scalar and",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				bit b = "1";
				b &= measure q;
			`,
			want: []bool{
				false,
			},
		},
		{
			name: "scalar or",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				U(pi, 0, pi) q;
				bit b = "0";
				b |= measure q;
			`,
			want: []bool{
				true,
			},
		},
		{
			name: "register xor",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[2] b = "11";
				b ^= measure q;
			`,
			want: []bool{
				false,
				true,
			},
		},
		{
			name: "register and",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[2] b = "11";
				b &= measure q;
			`,
			want: []bool{
				true,
				false,
			},
		},
		{
			name: "register or",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[2] b = "01";
				b |= measure q;
			`,
			want: []bool{
				true,
				true,
			},
		},
		{
			name: "indexed bit",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				U(pi, 0, pi) q;
				bit[2] b = "11";
				b[1] ^= measure q;
			`,
			want: []bool{
				true,
				false,
			},
		},
		{
			name: "register slice",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[3] b = "111";
				b[1:2] ^= measure q;
			`,
			want: []bool{
				true,
				false,
				true,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Clbits["b"]; !slices.Equal(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_unsignedFloatPromotion(t *testing.T) {
	cases := []struct {
		name       string
		expression string
		typ        string
		want       any
	}{
		{
			name:       "unsigned plus float",
			expression: "u + f",
			typ:        "float[64]",
			want:       3.5,
		},
		{
			name:       "float plus unsigned",
			expression: "f + u",
			typ:        "float[64]",
			want:       3.5,
		},
		{
			name:       "unsigned minus float",
			expression: "u - f",
			typ:        "float[64]",
			want:       0.5,
		},
		{
			name:       "float minus unsigned",
			expression: "f - u",
			typ:        "float[64]",
			want:       -0.5,
		},
		{
			name:       "unsigned times float",
			expression: "u * f",
			typ:        "float[64]",
			want:       3.0,
		},
		{
			name:       "float times unsigned",
			expression: "f * u",
			typ:        "float[64]",
			want:       3.0,
		},
		{
			name:       "unsigned divided by float",
			expression: "u / f",
			typ:        "float[64]",
			want:       4.0 / 3.0,
		},
		{
			name:       "float divided by unsigned",
			expression: "f / u",
			typ:        "float[64]",
			want:       0.75,
		},
		{
			name:       "unsigned less than float",
			expression: "u < f",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "float less than unsigned",
			expression: "f < u",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "unsigned less than or equal to float",
			expression: "u <= f",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "float less than or equal to unsigned",
			expression: "f <= u",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "unsigned greater than float",
			expression: "u > f",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "float greater than unsigned",
			expression: "f > u",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "unsigned greater than or equal to float",
			expression: "u >= f",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "float greater than or equal to unsigned",
			expression: "f >= u",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "unsigned equal to float",
			expression: "u == f",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "float equal to unsigned",
			expression: "f == u",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "unsigned not equal to float",
			expression: "u != f",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "float not equal to unsigned",
			expression: "f != u",
			typ:        "bool",
			want:       true,
		},
	}

	for _, c := range cases {
		text := `OPENQASM 3.0; uint[32] u = 2; float[64] f = 1.5; ` + c.typ + ` result = ` + c.expression + `;`
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v (%T), want=%v (%T)", c.name, got, got, c.want, c.want)
		}
	}
}

func TestExecute_multidimensionalSlice(t *testing.T) {
	cases := []struct {
		name string
		text string
		want map[string]any
	}{
		{
			name: "column read",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1, 0];
			`,
			want: map[string]any{
				"result": []any{
					int64(1),
					int64(3),
				},
				"a": []any{
					[]any{
						int64(1),
						int64(2),
					},
					[]any{
						int64(3),
						int64(4),
					},
				},
			},
		},
		{
			name: "column assignment",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				array[int[64], 3, 2] b = {{7, 8}, {9, 10}, {11, 12}};
				a[1:2, 0] = b[0:1, 1];
			`,
			want: map[string]any{
				"a": []any{
					[]any{
						int64(1),
						int64(2),
					},
					[]any{
						int64(8),
						int64(4),
					},
					[]any{
						int64(10),
						int64(6),
					},
				},
			},
		},
		{
			name: "reversed column",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				array[int[64], 3] result = a[2:-1:0, 1];
			`,
			want: map[string]any{
				"result": []any{
					int64(6),
					int64(4),
					int64(2),
				},
			},
		},
		{
			name: "rectangular slice",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 3] a = {{1, 2, 3}, {4, 5, 6}, {7, 8, 9}};
				array[int[64], 2, 2] result = a[0:1, 1:2];
			`,
			want: map[string]any{
				"result": []any{
					[]any{
						int64(2),
						int64(3),
					},
					[]any{
						int64(5),
						int64(6),
					},
				},
			},
		},
		{
			name: "three dimensions",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2, 2] a = {{{1, 2}, {3, 4}}, {{5, 6}, {7, 8}}};
				array[int[64], 2] result = a[0:1, 1, 0];
			`,
			want: map[string]any{
				"result": []any{
					int64(3),
					int64(7),
				},
			},
		},
		{
			name: "mutable column argument",
			text: `
				OPENQASM 3.0;
				def update(mutable array[int[64], 2] column) {
				    column[0] = 9;
				    column[1] = 8;
				}
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				update(a[0:1, 1]);
			`,
			want: map[string]any{
				"a": []any{
					[]any{
						int64(1),
						int64(9),
					},
					[]any{
						int64(3),
						int64(8),
					},
				},
			},
		},
		{
			name: "overlapping column assignment",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				a[1:2, 0] = a[0:1, 0];
			`,
			want: map[string]any{
				"a": []any{
					[]any{
						int64(1),
						int64(2),
					},
					[]any{
						int64(1),
						int64(4),
					},
					[]any{
						int64(3),
						int64(6),
					},
				},
			},
		},
		{
			name: "column index evaluated once",
			text: `
				OPENQASM 3.0;
				def column(mutable array[int[64], 1] calls) -> int[64] {
				    calls[0] += 1;
				    return 0;
				}
				array[int[64], 1] calls = {0};
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1, column(calls)];
			`,
			want: map[string]any{
				"result": []any{
					int64(1),
					int64(3),
				},
				"calls": []any{
					int64(1),
				},
			},
		},
		{
			name: "separate brackets retain their meaning",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1][0];
				array[int[64], 2] column = a[0:1, 0];
			`,
			want: map[string]any{
				"result": []any{
					int64(1),
					int64(2),
				},
				"column": []any{
					int64(1),
					int64(3),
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

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		for name, want := range c.want {
			if got := result.Variables[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, want)
			}
		}
	}
}

func TestExecute_integerToBits(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  []bool
	}{
		{
			name:  "uint high bit",
			value: "n",
			want: func() []bool {
				bits := make([]bool, 64)
				bits[0] = true
				return bits
			}(),
		},
		{
			name:  "uint all bits",
			value: "~uint[64](0)",
			want: func() []bool {
				bits := make([]bool, 64)
				for i := range bits {
					bits[i] = true
				}
				return bits
			}(),
		},
		{
			name:  "uint low bits preserved",
			value: "(uint[64](1) << 63) | uint[64](5)",
			want: func() []bool {
				bits := make([]bool, 64)
				bits[0], bits[61], bits[63] = true, true, true
				return bits
			}(),
		},
		{
			name:  "uint truncated",
			value: "(uint[64](1) << 63) | uint[64](5)",
			want:  []bool{false, false, false, false, false, true, false, true},
		},
		{
			name:  "uint zero extended",
			value: "uint[64](1) << 63",
			want: func() []bool {
				bits := make([]bool, 65)
				bits[1] = true
				return bits
			}(),
		},
		{
			name:  "signed negative",
			value: "int[64](-1)",
			want: func() []bool {
				bits := make([]bool, 64)
				for i := range bits {
					bits[i] = true
				}
				return bits
			}(),
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(fmt.Sprintf(`
			uint[64] n = uint[64](1) << 63;
			bit[%d] b = bit[%d](%s);
		`, len(c.want), len(c.want), c.value))
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Clbits["b"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_bitToAngle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want float64
	}{
		{
			name: "literal bits",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("1000");
			`,
			want: math.Pi,
		},
		{
			name: "register bits",
			text: `
				OPENQASM 3.0;
				bit[4] b = "0100";
				angle[4] a = angle[4](b);
			`,
			want: math.Pi / 2,
		},
		{
			name: "upper half turn",
			text: `
				OPENQASM 3.0;
				bit[4] b = "1100";
				angle[4] a = angle[4](b);
			`,
			want: 3 * math.Pi / 2,
		},
		{
			name: "zero",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("0000");
			`,
			want: 0,
		},
		{
			name: "largest four bit angle",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("1111");
			`,
			want: 15 * math.Pi / 8,
		},
		{
			name: "single bit register",
			text: `
				OPENQASM 3.0;
				bit[1] b = "1";
				angle[1] a = angle[1](b);
			`,
			want: math.Pi,
		},
		{
			name: "sixty four bit register",
			text: `
				OPENQASM 3.0;
				bit[64] b = "1000000000000000000000000000000000000000000000000000000000000000";
				angle[64] a = angle[64](b);
			`,
			want: math.Pi,
		},
		{
			name: "constant width",
			text: `
				OPENQASM 3.0;
				const int[64] width = 8;
				bit[width] b = "01100000";
				angle[width] a = angle[width](b);
			`,
			want: 3 * math.Pi / 4,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got, ok := result.Variables["a"].(float64); !ok || math.IsNaN(got) || math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables["a"], c.want)
		}
	}
}

func TestExecute_bitToAngleRoundTrip(t *testing.T) {
	cases := []struct {
		name  string
		width int
		want  string
	}{
		{
			name:  "four bit half turn",
			width: 4,
			want:  "1000",
		},
		{
			name:  "four bit upper angle",
			width: 4,
			want:  "1111",
		},
		{
			name:  "sixty four bit maximum",
			width: 64,
			want:  "1111111111111111111111111111111111111111111111111111111111111111",
		},
		{
			name:  "sixty four bit low bit",
			width: 64,
			want:  "0000000000000000000000000000000000000000000000000000000000000001",
		},
		{
			name:  "sixty four bit exact pattern",
			width: 64,
			want:  "1010101010101010101010101010101010101010101010101010101010101010",
		},
	}

	for _, c := range cases {
		text := fmt.Sprintf(`
			OPENQASM 3.0;
			def echo(angle[%[1]d] phase) -> angle[%[1]d] { return phase; }
			bit[%[1]d] source = "%[2]s";
			angle[%[1]d] phase = angle[%[1]d](source);
			bit[%[1]d] result = bit[%[1]d](echo(phase));
		`, c.width, c.want)
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		var got strings.Builder
		for _, bit := range result.Clbits["result"] {
			if bit {
				got.WriteByte('1')
			} else {
				got.WriteByte('0')
			}
		}

		if got.String() != c.want {
			t.Errorf("%s: got=%s, want=%s", c.name, got.String(), c.want)
		}
	}
}

func TestExecute_bitToAngleOperations(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{
			name: "gate parameter through subroutine",
			text: `
				OPENQASM 3.0;
				def rotate(angle[4] phase, qubit q) { U(phase, 0, pi) q; }
				angle[4] phase = angle[4]("1000");
				qubit q;
				reset q;
				rotate(phase, q);
				bit measured = measure q;
				bool result = bool(measured);
			`,
			want: true,
		},
		{
			name: "unary and binary expressions",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("0100");
				angle[4] b = -a;
				angle[4] c = a + a;
				bool result = (b == 3*pi/2) && (c == pi);
			`,
			want: true,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_invalidBitToAngle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "wider target",
			text: `OPENQASM 3.0; bit[4] b = "1000"; angle[8] a = angle[8](b);`,
			want: "width mismatch",
		},
		{
			name: "narrower target",
			text: `OPENQASM 3.0; bit[8] b = "10000000"; angle[4] a = angle[4](b);`,
			want: "width mismatch",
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

func TestExecute_invalidMultidimensionalSlice(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "column out of bounds",
			text: `OPENQASM 3.0; array[int[64], 2, 2] a = {{1, 2}, {3, 4}}; a[0:1, 2];`,
			want: "out of range",
		},
		{
			name: "too many indices",
			text: `OPENQASM 3.0; array[int[64], 2, 2] a = {{1, 2}, {3, 4}}; a[0:1, 0, 0];`,
			want: "too many array indices",
		},
		{
			name: "slice assignment size mismatch",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 1] b = {5};
				a[0:1, 0] = b;
			`,
			want: "size mismatch",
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

func TestExecute_openQASM3(t *testing.T) {
	type testCase struct {
		theta  float64
		phi    float64
		lambda float64
		want   [2][2]complex128
	}

	cases := func() []testCase {
		cases := []testCase{
			{
				theta:  0,
				phi:    0,
				lambda: 0,
			},
			{
				theta:  math.Pi,
				phi:    0,
				lambda: math.Pi,
			},
			{
				theta:  math.Pi / 2,
				phi:    0,
				lambda: math.Pi,
			},
			{
				theta:  2 * math.Pi,
				phi:    0,
				lambda: 0,
			},
			{
				theta:  0.7,
				phi:    0.3,
				lambda: 1.1,
			},
			{
				theta:  0.7 + 2*math.Pi,
				phi:    0.3,
				lambda: 1.1,
			},
			{
				theta:  0.7,
				phi:    0.3 + 2*math.Pi,
				lambda: 1.1,
			},
			{
				theta:  0.7,
				phi:    0.3,
				lambda: 1.1 + 2*math.Pi,
			},
		}

		for i := range cases {
			c := &cases[i]
			theta, phi, lambda := c.theta, c.phi, c.lambda
			// Directly use the specification's matrix, independently of gate.U.
			// https://openqasm.com/versions/3.0/language/gates.html#built-in-single-qubit-gate-u
			e := cmplx.Exp(complex(0, theta))
			c.want = [2][2]complex128{
				{
					(1 + e) / 2,
					-1i * cmplx.Exp(complex(0, lambda)) * (1 - e) / 2,
				},
				{
					1i * cmplx.Exp(complex(0, phi)) * (1 - e) / 2,
					cmplx.Exp(complex(0, phi+lambda)) * (1 + e) / 2,
				},
			}
		}

		return cases
	}()

	for _, c := range cases {
		for col := range 2 {
			var prepare string
			if col == 1 {
				prepare = "U(pi,0,pi) q; gphase(-pi/2);"
			}

			source := fmt.Sprintf("qubit q; %s U(%.17g, %.17g, %.17g) q;", prepare, c.theta, c.phi, c.lambda)
			qsim, _, err := runSource(source)
			if err != nil {
				t.Fatal(err)
			}

			for row, got := range qsim.Amplitude() {
				if cmplx.Abs(got-c.want[row][col]) > 1e-12 {
					t.Errorf("U[%d,%d]=%v, want %v", row, col, got, c.want[row][col])
				}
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
			want: []complex128{
				complex(1/math.Sqrt2, 0),
				0,
				0,
				complex(1/math.Sqrt2, 0),
			},
		},
		{
			name: "composite inverse",
			text: `gate g(a) q { h q; p(a) q; } qubit q; g(pi/3) q; inv @ g(pi/3) q;`,
			want: []complex128{
				1,
				0,
			},
		},
		{
			name: "composite repetition",
			text: `gate g q { x q; z q; } qubit q; pow(2) @ g q;`,
			want: []complex128{
				-1,
				0,
			},
		},
		{
			name: "fractional composite power",
			text: `gate g q { h q; z q; h q; } qubit q; pow(0.5) @ g q;`,
			want: []complex128{
				(1 + 1i) / 2,
				(1 - 1i) / 2,
			},
		},
		{
			name: "controlled composite phase",
			text: `gate g q { gphase(pi); x q; } qubit[2] q;
				x q[0]; ctrl @ g q[0], q[1];`,
			want: []complex128{
				0,
				0,
				0,
				-1,
			},
		},
		{
			name: "power of controlled gate",
			text: `qubit[2] q; x q[0]; pow(0.5) @ ctrl @ x q[0], q[1];`,
			want: []complex128{
				0,
				0,
				(1 + 1i) / 2,
				(1 - 1i) / 2,
			},
		},
		{
			name: "controlled powered gate",
			text: `qubit[2] q; x q[0]; ctrl @ pow(0.5) @ x q[0], q[1];`,
			want: []complex128{
				0,
				0,
				(1 + 1i) / 2,
				(1 - 1i) / 2,
			},
		},
		{
			name: "power of negative controlled gate",
			text: `qubit[2] q; pow(0.5) @ negctrl @ x q[0], q[1];`,
			want: []complex128{
				(1 + 1i) / 2,
				(1 - 1i) / 2,
				0,
				0,
			},
		},
		{
			name: "controlled negative powered gate",
			text: `qubit[2] q; negctrl @ pow(0.5) @ x q[0], q[1];`,
			want: []complex128{
				(1 + 1i) / 2,
				(1 - 1i) / 2,
				0,
				0,
			},
		},
		{
			name: "mixed controls and global phase",
			text: `qubit[3] q; h q; ctrl @ negctrl @ gphase(pi) q[0], q[2];`,
			want: []complex128{
				complex(1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(-1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
				complex(-1/math.Sqrt(8), 0),
				complex(1/math.Sqrt(8), 0),
			},
		},
		{
			name: "fractional swap",
			text: `qubit[2] q; x q[1]; pow(0.5) @ swap q[0], q[1];`,
			want: []complex128{
				0,
				(1 + 1i) / 2,
				(1 - 1i) / 2,
				0,
			},
		},
		{
			name: "controlled fractional swap with nonadjacent targets",
			text: `qubit[3] q; h q[1]; x q[2];
				ctrl @ pow(0.5) @ swap q[1],q[2],q[0];`,
			want: []complex128{
				1: complex(1/math.Sqrt2, 0),
				3: complex(1, 1) / complex(2*math.Sqrt2, 0),
				6: complex(1, -1) / complex(2*math.Sqrt2, 0),
				7: 0,
			},
		},
		{
			name: "negative controlled fractional swap with nonadjacent targets",
			text: `qubit[3] q; h q[1]; x q[2];
				negctrl @ pow(0.5) @ swap q[1],q[2],q[0];`,
			want: []complex128{
				1: complex(1, 1) / complex(2*math.Sqrt2, 0),
				3: complex(1/math.Sqrt2, 0),
				4: complex(1, -1) / complex(2*math.Sqrt2, 0),
				7: 0,
			},
		},
		{
			name: "modifier order",
			text: `qubit q; x q; inv @ pow(0.5) @ z q;`,
			want: []complex128{
				0,
				-1i,
			},
		},
		{
			name: "power after inverse",
			text: `qubit q; x q; pow(0.5) @ inv @ z q;`,
			want: []complex128{
				0,
				1i,
			},
		},
		{
			name: "fractional composite phase",
			text: `gate g q { gphase(pi/2); x q; } qubit q; pow(0.5) @ g q;`,
			want: []complex128{
				complex(1/math.Sqrt2, 0),
				complex(0, 1/math.Sqrt2),
			},
		},
		{
			name: "rotated conjugate eigenphases",
			text: `qubit q; pow(0.5) @ rx(pi) q;`,
			want: []complex128{
				complex(1/math.Sqrt2, 0),
				complex(0, -1/math.Sqrt2),
			},
		},
		{
			name: "fractional power conjugate eigenphases",
			text: `qubit q; h q; pow(0.5) @ rz(pi) q;`,
			want: []complex128{
				cmplx.Exp(-1i*math.Pi/4) / math.Sqrt2,
				cmplx.Exp(1i*math.Pi/4) / math.Sqrt2,
			},
		},
		{
			name: "negative and zero powers",
			text: `qubit q; pow(-1) @ s q; pow(0) @ x q;`,
			want: []complex128{
				1,
				0,
			},
		},
		{
			name: "phase before allocation",
			text: `gphase(pi/2); qubit q;`,
			want: []complex128{
				1i,
				0,
			},
		},
		{
			name: "zero qubits phase",
			text: `gphase(pi/2);`,
			want: []complex128{
				1i,
			},
		},
		{
			name: "zero qubits fractional phase",
			text: `pow(0.5) @ gphase(pi/2);`,
			want: []complex128{
				cmplx.Exp(1i * math.Pi / 4),
			},
		},
		{
			name: "global phase on entangled state",
			text: `qubit[2] q; h q[0]; cx q[0],q[1]; gphase(pi/2);`,
			want: []complex128{
				complex(0, 1/math.Sqrt2),
				0,
				0,
				complex(0, 1/math.Sqrt2),
			},
		},
		{
			name: "empty register",
			text: `qubit[0] q; x q; bit[0] m = measure q; reset q;`,
			want: []complex128{
				1,
			},
		},
		{
			name: "controlled identity",
			text: `gate g a, b {} qubit[3] q; x q[0]; ctrl @ g q[0], q[1], q[2];`,
			want: []complex128{
				0,
				0,
				0,
				0,
				1,
				0,
				0,
				0,
			},
		},
		{
			name: "gate loop parameter",
			text: `gate g(n) q { for int i in [1:int(n)] { x q; } }
				qubit q; g(3) q;`,
			want: []complex128{
				0,
				1,
			},
		},
		{
			name: "composite with controls and phase",
			text: `gate g a,b,c {
				h a;
				ctrl @ x a,c;
				negctrl @ x c,b;
				ctrl @ gphase(pi/2) a;
				swap b,c;
			}
			qubit[3] q; g q[0],q[1],q[2];`,
			want: []complex128{
				0,
				complex(1/math.Sqrt2, 0),
				0,
				0,
				0,
				0,
				complex(0, 1/math.Sqrt2),
				0,
			},
		},
		{
			name: "inherited control with nonadjacent targets and controlled swap",
			text: `gate g a,b,c {
				h a;
				ctrl @ x a,c;
				negctrl @ x c,b;
				ctrl @ gphase(pi/2) a;
				swap b,c;
			}
			qubit[4] q; h q[3]; ctrl @ g q[3],q[2],q[0],q[1];`,
			want: []complex128{
				0:  complex(1/math.Sqrt2, 0),
				5:  0.5,
				11: 0.5i,
				15: 0,
			},
		},
		{
			name: "fractional composite matrix with remapped targets",
			text: `gate g a,b {
				h a;
				cx a,b;
				gphase(pi/2);
				swap a,b;
				negctrl @ x a,b;
			}
			qubit[4] q;
			pow(0.5) @ g q[3],q[1];
			pow(0.5) @ g q[3],q[1];`,
			want: []complex128{
				4:  complex(0, 1/math.Sqrt2),
				5:  complex(0, 1/math.Sqrt2),
				15: 0,
			},
		},
		{
			name: "inverse and repeated swap",
			text: `qubit[3] q; x q[2];
			inv @ swap q[2],q[0];
			pow(2) @ swap q[0],q[2];`,
			want: []complex128{
				4: 1,
				7: 0,
			},
		},
		{
			name: "mixed controls with multiple negative controls in superposition",
			text: `qubit[4] q; h q[0]; h q[2]; x q[3];
				ctrl @ negctrl(2) @ y q[3],q[2],q[0],q[1];`,
			want: []complex128{
				3:  0.5,
				5:  0.5i,
				9:  0.5,
				11: 0.5,
				15: 0,
			},
		},
		{
			name: "negative controlled swap preserves control state",
			text: `qubit[3] q; h q[0]; x q[1];
				negctrl @ swap q[0],q[2],q[1];
				p(pi/2) q[0];`,
			want: []complex128{
				1: complex(1/math.Sqrt2, 0),
				6: complex(0, 1/math.Sqrt2),
				7: 0,
			},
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

		if got := result.Q.Amplitude(); len(got) != len(c.want) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want))
		} else {
			for i, v := range c.want {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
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
			name: "qubit limit",
			text: `qubit[30] q;`,
			options: []executor.Option{
				executor.WithMaxQubits(2),
			},
			want: executor.ErrTooManyQubits,
		},
		{
			name: "step limit",
			text: `while (true) {}`,
			options: []executor.Option{
				executor.WithMaxSteps(10),
			},
			want: executor.ErrStepLimit,
		},
		{
			name: "gate repetition limit",
			text: `qubit q; pow(1000) @ U(0,0,0) q;`,
			options: []executor.Option{
				executor.WithMaxSteps(10),
			},
			want: executor.ErrStepLimit,
		},
		{
			name: "input",
			text: `input int n; int result = n*2;`,
			options: []executor.Option{
				executor.WithInputs(map[string]any{
					"n": int64(3),
				}),
			},
			value: int64(6),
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
						Name: "x",
						Qubits: []ir.Qubit{
							0,
						},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{
							0,
						},
						Clbits: []ir.Clbit{
							0,
						},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{
							0,
						},
					},
				},
			},
			want: []complex128{
				1,
				0,
			},
			bits: map[string][]bool{
				"m": {
					true,
				},
			},
		},
		{
			name: "composite local operands",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
						Qubits: []ir.Qubit{
							2,
						},
					},
					&ir.Gate{
						Name: "g",
						Qubits: []ir.Qubit{
							2,
							1,
							0,
						},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.Ctrl,
								Count: 1,
							},
						},
						Body: []ir.Op{
							&ir.Gate{
								Name: "h",
								Qubits: []ir.Qubit{
									0,
								},
							},
							&ir.Barrier{},
							&ir.Gate{
								Name: "cx",
								Qubits: []ir.Qubit{
									0,
									1,
								},
							},
						},
					},
				},
			},
			want: []complex128{
				0,
				complex(1/math.Sqrt2, 0),
				0,
				0,
				0,
				0,
				0,
				complex(1/math.Sqrt2, 0),
			},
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
						Name: "x",
						Qubits: []ir.Qubit{
							1,
						},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{
							0,
							1,
						},
						Clbits: []ir.Clbit{
							0,
							1,
						},
					},
				},
			},
			want: []complex128{
				0,
				1,
				0,
				0,
			},
			bits: map[string][]bool{
				"wire": {
					false,
					true,
				},
			},
		},
	}

	for _, c := range cases {
		result, err := executor.Execute(c.circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Amplitude(); len(got) != len(c.want) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want))
		} else {
			for i, v := range c.want {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		for name, want := range c.bits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, want)
			}
		}
	}
}

func TestExecute_reusable(t *testing.T) {
	type testCase struct {
		name string
		text string
		want *ir.Circuit
	}

	cases := func() []testCase {
		cases := []testCase{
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

		for i := range cases {
			circuit, err := compiler.Compile(cases[i].text)
			if err != nil {
				t.Fatalf("%s: %v", cases[i].name, err)
			}

			cases[i].want = circuit
		}

		return cases
	}()

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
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

		if !ir.Equal(circuit, c.want) {
			t.Errorf("%s: changed input circuit", c.name)
		}

		if first.Q == second.Q {
			t.Errorf("%s: executions share quantum state", c.name)
		}

		if got := second.Q.Amplitude(); len(got) != len(first.Q.Amplitude()) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(first.Q.Amplitude()))
		} else {
			for i, v := range first.Q.Amplitude() {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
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
			name: "sparse physical labels",
			text: `U(pi,0,pi) $1000000000; U(pi,0,pi) $2; U(pi,0,pi) $1000000000;`,
			want: map[int64]q.Qubit{
				1000000000: 0,
				2:          1,
			},
			amplitude: []complex128{
				0,
				-1i,
				0,
				0,
			},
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

		if got := result.Q.Amplitude(); len(got) != len(c.amplitude) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.amplitude))
		} else {
			for i, v := range c.amplitude {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}
	}
}

func TestExecute_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "measurement with unsupported bit arithmetic",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				bit b = "0";
				b += measure q;
			`,
			want: "unexpected bool + bool",
		},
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
						Name: "x",
						Qubits: []ir.Qubit{
							0,
						},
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
						Name: "unknown",
						Qubits: []ir.Qubit{
							0,
						},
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
						Name: "U",
						Qubits: []ir.Qubit{
							0,
						},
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
			circuit: &ir.Circuit{
				Ops: []ir.Op{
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
				},
			},
			want: "constant",
		},
	}

	for _, c := range cases {
		if _, err := executor.Execute(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%q", c.name, err, c.want)
		}
	}
}

func TestExecute_constDeclarationStatement(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "const int a = 42;",
			want: "map[a:42]",
		},
		{
			text: "const uint N = 3 * 5;",
			want: "map[N:15]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_gateCallStatement(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{
			text: "qubit q; U(pi, 0, pi) q; gphase(-pi/2);",
			want: []string{
				"[1] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `qubit q; U(pi/2, 0, pi) q; gphase(-pi/4);`,
			want: []string{
				"[0] ( 0.7071 0.0000i): 0.5000",
				"[1] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `qubit q; gphase(-π/2);`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				ctrl @ U(pi, 0, pi) q[0], q[1];
				ctrl @ gphase(-pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				inv @ U(pi/2, 0, pi) q[0];
			`,
			want: []string{
				"[00] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `
				qubit[2] q;
				pow(2) @ U(pi/2, 0, pi) q[0];
				gphase(-pi/2);
			`,
			want: []string{
				"[00] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `
				qubit[2] q;
				pow(0.5) @ U(pi, 0, pi) q[0];
				gphase(-pi/4);
				pow(0.5) @ U(pi, 0, pi) q[0];
				gphase(-pi/4);
			`,
			want: []string{
				"[10] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `qubit[2] q; pow(3) @ U(pi/2, 0, pi) q[0]; gphase(-3*pi/4);`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[10] ( 0.7071 0.0000i): 0.5000",
			},
		},
	}

	for _, c := range cases {
		qsim, _, err := runSource(c.text)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := len(qsim.State()); got != len(c.want) {
			t.Errorf("%s: got %d states, want %d", c.text, got, len(c.want))
			continue
		}

		for i, s := range qsim.State() {
			if s.String() == c.want[i] {
				continue
			}

			t.Errorf("got=%v, want=%v", s.String(), c.want[i])
		}
	}
}

func TestExecute_gateCallStatementUserDefined(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{
			text: `
				gate h q0 { U(pi/2, 0, pi) q0; gphase(-pi/4); }
				gate cx q0, q1 { ctrl @ U(pi, 0, pi) q0, q1; ctrl @ gphase(-pi/2) q0; }
				qubit[2] q;
				h q[0];
				cx q[0], q[1];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `
				gate x q0 { U(pi, 0, pi) q0; gphase(-pi/2); }
				gate y q0 { U(pi, pi/2, pi/2) q0; gphase(-pi/2); }
				qubit q;
				x q;
				y q;
			`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			text: `
				gate x q { U(pi, 0, pi) q; gphase(-pi/2); }
				gate y q { U(pi, pi/2, pi/2) q; gphase(-pi/2); }
				gate xy q { x q; y q; }
				qubit q;
				xy q;
			`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; gphase(-p0/2); }
				qubit q;
				u(pi, 0, pi) q;
			`,
			want: []string{
				"[1] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; gphase(-p0/2); }
				qubit[2] q;
				u(pi, 0, pi) q;
			`,
			want: []string{
				"[11] ( 1.0000 0.0000i): 1.0000",
			},
		},
	}

	for _, c := range cases {
		qsim, _, err := runSource(c.text)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := len(qsim.State()); got != len(c.want) {
			t.Errorf("%s: got %d states, want %d", c.text, got, len(c.want))
			continue
		}

		for i, s := range qsim.State() {
			if s.String() == c.want[i] {
				continue
			}

			t.Errorf("got=%v, want=%v", s.String(), c.want[i])
		}
	}
}

func TestExecute_gateCallStatementBarrier(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{
			name: "barrier only",
			text: `gate g a { barrier a; } qubit q; g q;`,
			want: 0b0,
		},
		{
			name: "barrier before gate",
			text: `gate g a { barrier a; U(pi, 0, pi) a; } qubit q; g q;`,
			want: 0b1,
		},
		{
			name: "barrier between gates",
			text: `gate g a { U(pi, 0, pi) a; barrier a; inv @ U(pi, 0, pi) a; } qubit q; g q;`,
			want: 0b0,
		},
		{
			name: "barrier without operands",
			text: `gate g a { barrier; U(pi, 0, pi) a; } qubit q; g q;`,
			want: 0b1,
		},
		{
			name: "nested gate",
			text: `gate g a { barrier a; U(pi, 0, pi) a; } gate h a { g a; barrier a; } qubit q; h q;`,
			want: 0b1,
		},
		{
			name: "parameterized broadcast",
			text: `gate g(theta) a { U(theta, 0, pi) a; barrier a; } qubit[2] q; g(pi) q;`,
			want: 0b11,
		},
	}

	for _, c := range cases {
		qsim, _, err := runSource(c.text)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := qsim.Probability()[c.want]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: P(%b)=%v, want 1", c.name, c.want, got)
		}
	}
}

func TestExecute_gateModifier(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{
			text: `
				qubit q0;
				qubit q1;
				U(pi/2.0, 0, pi) q0;
				gphase(-pi/4);
				ctrl @ U(pi, 0, pi) q0, q1;
				ctrl @ gphase(-pi/2) q0;
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `
				qubit[3] q;
				U(pi/2.0, 0, pi) q[{0, 1}];
				gphase(-pi/2);
				ctrl @ ctrl @ U(pi, 0, pi) q[0], q[1], q[2];
				ctrl @ ctrl @ gphase(-pi/2) q[0], q[1];
			`,
			want: []string{
				"[000] ( 0.5000 0.0000i): 0.2500",
				"[010] ( 0.5000 0.0000i): 0.2500",
				"[100] ( 0.5000 0.0000i): 0.2500",
				"[111] ( 0.5000 0.0000i): 0.2500",
			},
		},
		{
			text: `
				qubit[3] q;
				U(pi/2.0, 0, pi) q[{0, 1}];
				gphase(-pi/2);
				ctrl(2) @ U(pi, 0, pi) q[0], q[1], q[2];
				ctrl(2) @ gphase(-pi/2) q[0], q[1];
			`,
			want: []string{
				"[000] ( 0.5000 0.0000i): 0.2500",
				"[010] ( 0.5000 0.0000i): 0.2500",
				"[100] ( 0.5000 0.0000i): 0.2500",
				"[111] ( 0.5000 0.0000i): 0.2500",
			},
		},
		{
			text: `
				qubit q0;
				qubit q1;
				U(pi/2.0, 0, pi) q0;
				gphase(-pi/4);
				negctrl @ U(pi, 0, pi) q0, q1;
				negctrl @ gphase(-pi/2) q0;
			`,
			want: []string{
				"[01] ( 0.7071 0.0000i): 0.5000",
				"[10] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `
				qubit q;
				U(pi, tau, euler) q;
				inv @ U(pi, tau, euler) q;
			`,
			want: []string{
				"[0] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `
				const float half = pi / 2;
				qubit q;
				pow(2) @ U(half, -half, half) q;
				gphase(-half);
			`,
			want: []string{
				"[1] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			text: `
				qubit q;
				inv @ pow(2) @ U(pi, 0, pi) q;
				gphase(pi);
			`,
			want: []string{
				"[0] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			text: `qubit q; inv @ pow(0.5) @ U(0.3, 1.1, 2.7) q; gphase(0.3/4);`,
			want: []string{
				"[0] ( 0.9958 0.0040i): 0.9915",
				"[1] ( 0.0905-0.0164i): 0.0085",
			},
		},
		{
			text: `qubit q; pow(0.5) @ inv @ U(0.3, 1.1, 2.7) q; gphase(0.3/4);`,
			want: []string{
				"[0] ( 0.9958 0.0040i): 0.9915",
				"[1] ( 0.0905-0.0164i): 0.0085",
			},
		},
		{
			text: `
				qubit[3] q;
				U(pi/2.0, 0, pi) q[{0, 1}];
				gphase(-pi/2);
				ctrl @ negctrl @ U(pi, 0, pi) q[0], q[1], q[2];
				ctrl @ negctrl @ gphase(-pi/2) q[0], q[1];
			`,
			want: []string{
				"[000] ( 0.5000 0.0000i): 0.2500",
				"[010] ( 0.5000 0.0000i): 0.2500",
				"[101] ( 0.5000 0.0000i): 0.2500",
				"[110] ( 0.5000 0.0000i): 0.2500",
			},
		},
		{
			// RX(pi/2)^2 = -iX
			text: `
				qubit q;
				pow(2.0) @ U(pi/2, -pi/2, pi/2) q;
				gphase(-pi/2);
			`,
			want: []string{
				"[1] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			text: `
				qubit q;
				U(pi/2, -pi/2, pi/2) q;
				gphase(-pi/4);
			`,
			want: []string{
				"[0] ( 0.7071 0.0000i): 0.5000",
				"[1] ( 0.0000-0.7071i): 0.5000",
			},
		},
		{
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				inv @ ctrl @ U(pi, 0, pi) q[0], q[1];
				ctrl @ gphase(pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				ctrl @ inv @ U(pi, 0, pi) q[0], q[1];
				ctrl @ gphase(pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				ctrl @ pow(2) @ U(pi/2, -pi/2, pi/2) q[0], q[1];
				ctrl @ gphase(-pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.0000-0.7071i): 0.5000",
			},
		},
	}

	for _, c := range cases {
		qsim, _, err := runSource(c.text)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if got := len(qsim.State()); got != len(c.want) {
			t.Errorf("%s: got %d states, want %d", c.text, got, len(c.want))
			continue
		}

		for i, s := range qsim.State() {
			if s.String() == c.want[i] {
				continue
			}

			t.Errorf("got=%v, want=%v", s.String(), c.want[i])
		}
	}
}

func TestExecute_forStatementStep(t *testing.T) {
	cases := []struct {
		name       string
		text       string
		wantCount  int64
		wantResult int64
	}{
		{
			name:       "positive step",
			text:       `for int i in [0:2:6] { count = count + 1; result = result * 10 + i; }`,
			wantCount:  4,
			wantResult: 246,
		},
		{
			name:       "negative step",
			text:       `for int i in [6:-2:0] { count = count + 1; result = result * 10 + i; }`,
			wantCount:  4,
			wantResult: 6420,
		},
		{
			name:       "positive step past end",
			text:       `for int i in [1:3:8] { count = count + 1; result = result * 10 + i; }`,
			wantCount:  3,
			wantResult: 147,
		},
		{
			name:       "negative step past end",
			text:       `for int i in [5:-2:0] { count = count + 1; result = result * 10 + i; }`,
			wantCount:  3,
			wantResult: 531,
		},
		{
			name:       "equal bounds positive step",
			text:       `for int i in [3:2:3] { count = count + 1; result = i; }`,
			wantCount:  1,
			wantResult: 3,
		},
		{
			name:       "equal bounds negative step",
			text:       `for int i in [3:-2:3] { count = count + 1; result = i; }`,
			wantCount:  1,
			wantResult: 3,
		},
		{
			name:       "empty positive range",
			text:       `for int i in [3:2:0] { count = count + 1; result = i; }`,
			wantCount:  0,
			wantResult: 0,
		},
		{
			name:       "empty negative range",
			text:       `for int i in [0:-2:3] { count = count + 1; result = i; }`,
			wantCount:  0,
			wantResult: 0,
		},
		{
			name:       "step expression",
			text:       `const int stride = 2; for int i in [1:stride:5] { count = count + 1; result = result * 10 + i; }`,
			wantCount:  3,
			wantResult: 135,
		},
		{
			name:       "break",
			text:       `for int i in [6:-2:0] { count = count + 1; result = result * 10 + i; if (i == 4) { break; } }`,
			wantCount:  2,
			wantResult: 64,
		},
		{
			name:       "continue",
			text:       `for int i in [0:2:6] { if (i == 2) { continue; } count = count + 1; result = result * 10 + i; }`,
			wantCount:  3,
			wantResult: 46,
		},
		{
			name:       "maximum integer default step",
			text:       `for int i in [9223372036854775807:9223372036854775807] { count = count + 1; result = i; if (count == 2) { break; } }`,
			wantCount:  1,
			wantResult: math.MaxInt64,
		},
		{
			name:       "minimum integer negative step",
			text:       `for int i in [(-9223372036854775807-1):-1:(-9223372036854775807-1)] { count = count + 1; result = i; if (count == 2) { break; } }`,
			wantCount:  1,
			wantResult: math.MinInt64,
		},
		{
			name:       "positive step overflow",
			text:       `for int i in [9223372036854775806:2:9223372036854775807] { count = count + 1; result = i; if (count == 2) { break; } }`,
			wantCount:  1,
			wantResult: math.MaxInt64 - 1,
		},
		{
			name:       "negative step overflow",
			text:       `for int i in [-9223372036854775807:-2:(-9223372036854775807-1)] { count = count + 1; result = i; if (count == 2) { break; } }`,
			wantCount:  1,
			wantResult: math.MinInt64 + 1,
		},
	}

	for _, c := range cases {
		_, env, err := runSource(`int count = 0; int result = 0; ` + c.text)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := env.Variables["count"]; got != c.wantCount {
			t.Errorf("%s: count=%v, want=%v", c.name, got, c.wantCount)
		}

		if got := env.Variables["result"]; got != c.wantResult {
			t.Errorf("%s: result=%v, want=%v", c.name, got, c.wantResult)
		}
	}
}

func TestExecute_forStatement(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + 1;
				}
			`,
			want: "map[a:10]",
		},
		{
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + i;
				}
			`,
			want: "map[a:45]",
		},
		{
			text: `
				int a = 0;
				for int i in [(1-1):9] {
					a = a + i;
				}
			`,
			want: "map[a:45]",
		},
		{
			text: `
				int R = 10;
				int a = 0;
				for int i in [0:R-1] {
					a = a + i;
				}
			`,
			want: "map[R:10 a:45]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Fail()
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_breakStatement(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `
				int a = 0;
				for int i in [0:10] {
					a = a + 1;
					if ( a > 10 ) {
						break;
					}
					a = a + 1;
				}
			`,
			want: "map[a:11]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Fail()
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_continueStatement(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + 1;
					if ( a > 10 ) {
						continue;
					}
					a = a + 1;
				}
			`,
			want: "map[a:15]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Fail()
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_whileStatement(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `
				int a = 0;
				while (a < 10) {
					a = a + 1;
				}
			`,
			want: "map[a:10]",
		},
		{
			text: `
				int a = 0;
				while (a < 100) {
					a = a + 1;
					if ( a > 10 ) {
						break;
					}
					a = a + 10;
				}
			`,
			want: "map[a:12]",
		},
		{
			text: `
				int a = 0;
				while (a < 100) {
					a = a + 1;
					if ( a < 10 ) {
						continue;
					}
					a = a + 10;
				}
			`,
			want: "map[a:108]",
		},
		{
			text: `
				int a = 0;
				for int i in [0:10] {
					{
						if (a > 2) {
							break;
						}
						a = a + 1;
					}
					a = a + 100;
				}
			`,
			want: "map[a:101]",
		},
		{
			text: `
				int a = 0;
				for int i in [0:10] {
					{
						if (a > 2) {
							continue;
						}
						a = a + 1;
					}
					a = a + 100;
				}
			`,
			want: "map[a:101]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Fail()
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_switchStatement(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `
				int a = 15;
				int b = 0;
				switch (a) {
					case 15 {
						b = 15;
					}
					default {
						b = -1;
					}
				}
			`,
			want: "map[a:15 b:15]",
		},
		{
			text: `
				int a = 20;
				int b = 0;
				switch (a) {
					case 15 {
						b = 15;
					}
					default {
						b = -1;
					}
				}
			`,
			want: "map[a:20 b:-1]",
		},
		{
			text: `
				int a = 20;
				int b = 0;
				switch (a) {
					case 1, 2, 3{
						b = 15;
					}
					case 20 {
						b = -1;
					}
				}
			`,
			want: "map[a:20 b:-1]",
		},
		{
			text: `
				int a = 20;
				int b = 0;
				switch (a) { }
			`,
			want: "map[a:20 b:0]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Fail()
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_programContinuesAfterScope(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int64
	}{
		{
			name: "if",
			body: `if (true) { n = 1; n = 2; }`,
			want: 12,
		},
		{
			name: "else",
			body: `if (false) {} else { n = 1; n = 2; }`,
			want: 12,
		},
		{
			name: "empty if",
			body: `if (true) {}`,
			want: 10,
		},
		{
			name: "scope",
			body: `{ n = 1; n = 2; }`,
			want: 12,
		},
		{
			name: "nested scope",
			body: `{ if (true) { n = 1; n = 2; } n = 3; }`,
			want: 13,
		},
		{
			name: "expression",
			body: `1 + 2;`,
			want: 10,
		},
		{
			name: "function call",
			body: `def f() -> int { return 1; } f();`,
			want: 10,
		},
	}

	for _, c := range cases {
		_, env, err := runSource(`int n = 0; ` + c.body + ` n = n + 10;`)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := env.Variables["n"]; got != c.want {
			t.Errorf("%s: n=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestExecute_returnStopsExecution(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "direct",
			body: `return 1;`,
		},
		{
			name: "if",
			body: `if (true) { return 1; touched = 1; }`,
		},
		{
			name: "else",
			body: `if (false) {} else { return 1; touched = 1; }`,
		},
		{
			name: "nested scope",
			body: `{ { return 1; } touched = 1; }`,
		},
		{
			name: "for",
			body: `for int i in [0:2] { return 1; touched = 1; }`,
		},
		{
			name: "while",
			body: `while (true) { return 1; touched = 1; break; }`,
		},
		{
			name: "switch case",
			body: `switch (1) { case 1 { return 1; touched = 1; } }`,
		},
		{
			name: "switch default",
			body: `switch (1) { default { return 1; touched = 1; } }`,
		},
		{
			name: "nested function",
			body: `def g() -> int { return 1; touched = 1; } return g();`,
		},
	}

	for _, c := range cases {
		qsim, env, err := runSource(`
				int touched = 0;
				qubit q;
				def f(qubit arg) -> int { ` + c.body + ` U(pi, 0, pi) arg; return 2; }
				int result = f(q);
				int after = 3;
		`)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := env.Variables["result"]; got != int64(1) {
			t.Errorf("%s: result=%v, want 1", c.name, got)
		}

		if got := env.Variables["touched"]; got != int64(0) {
			t.Errorf("%s: executed statements after return: touched=%v", c.name, got)
		}

		if got := env.Variables["after"]; got != int64(3) {
			t.Errorf("%s: caller did not continue: after=%v", c.name, got)
		}

		if got := qsim.Probability()[0]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: executed gate after return: P(0)=%v", c.name, got)
		}
	}
}

func TestExecute_emptyReturn(t *testing.T) {
	cases := []struct {
		text        string
		wantTouched int64
		wantAfter   int64
	}{
		{
			text: `
		int touched = 0;
		def f() { if (true) { return; } touched = 1; }
		f();
		int after = 2;
	`,
			wantTouched: 0,
			wantAfter:   2,
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Fatal(err)
		}

		if got := env.Variables["touched"]; got != c.wantTouched {
			t.Errorf("touched=%v, want=%v", got, c.wantTouched)
		}

		if got := env.Variables["after"]; got != c.wantAfter {
			t.Errorf("after=%v, want=%v", got, c.wantAfter)
		}
	}
}

func TestExecute_localBindings(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		want     string
		wantProb []float64
	}{
		{
			name: "loop variable",
			text: `int i=100; int sum=0; for int i in [0:2] { sum=sum+i; }`,
			want: "map[i:100 sum:3]",
		},
		{
			name: "nested loop variables",
			text: `int i=100; int sum=0; for int i in [0:1] { for int i in [0:1] { sum=sum+i; } sum=sum+i; }`,
			want: "map[i:100 sum:3]",
		},
		{
			name: "gate parameter",
			text: `float theta=0.0; gate g(theta) a { U(theta,0,0) a; } qubit q; g(pi) q;`,
			want: "map[theta:0]",
			wantProb: []float64{
				0,
				1,
			},
		},
		{
			name: "nested gate parameters",
			text: `float theta=0.0;
				gate inner(theta) a { U(theta,0,0) a; }
				gate outer(theta) a { inner(2*theta) a; U(theta,0,0) a; }
				qubit q; outer(pi/2) q;`,
			want: "map[theta:0]",
			wantProb: []float64{
				0.5,
				0.5,
			},
		},
	}

	for _, c := range cases {
		qsim, env, err := runSource(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := fmt.Sprint(env.Variables); got != c.want {
			t.Errorf("%s: got=%s, want=%s", c.name, got, c.want)
		}

		if got := qsim.Probability(); len(c.wantProb) > 0 && !slices.EqualFunc(got, c.wantProb, func(a, b float64) bool {
			return math.Abs(a-b) <= 1e-8
		}) {
			t.Errorf("%s: probabilities=%v, want=%v", c.name, got, c.wantProb)
		}
	}
}

func TestExecute_endInInclude(t *testing.T) {
	cases := []struct {
		code string
		want int64
	}{
		{
			code: "end;",
			want: 0,
		},
		{
			code: "int inside=1;",
			want: 1,
		},
		{
			code: "def stop() -> int { end; } int inside=stop();",
			want: 0,
		},
	}

	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "included.qasm")
		if err := os.WriteFile(path, []byte(c.code), 0600); err != nil {
			t.Fatal(err)
		}

		_, env, err := runSource(fmt.Sprintf(`int touched=0; include %q; touched=1;`, path))
		if err != nil {
			t.Errorf("%s: %v", c.code, err)
			continue
		}

		if got := env.Variables["touched"]; got != c.want {
			t.Errorf("%s: touched=%v, want=%v", c.code, got, c.want)
		}
	}
}

func TestExecute_controlledPhase(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []complex128
	}{
		{
			name: "controlled 2*pi is identity",
			text: `qubit[2] q; h q[0]; ctrl @ U(2*pi, 0, 0) q[0], q[1]; h q[0];`,
			want: []complex128{
				1,
				0,
				0,
				0,
			},
		},
		{
			name: "negative controlled 2*pi is identity",
			text: `qubit[2] q; h q[0]; negctrl @ U(2*pi, 0, 0) q[0], q[1]; h q[0];`,
			want: []complex128{
				1,
				0,
				0,
				0,
			},
		},
		{
			name: "controlled iX produces a relative phase",
			text: `qubit[2] q; h q[0]; ctrl @ U(pi, 0, pi) q[0], q[1]; cx q[0], q[1]; h q[0];`,
			want: []complex128{
				0.5 + 0.5i,
				0,
				0.5 - 0.5i,
				0,
			},
		},
		{
			name: "gphase applies once with spectators",
			text: `qubit[3] q; gphase(pi/2);`,
			want: []complex128{
				1i,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
			},
		},
		{
			name: "broadcast H includes one correction per call",
			text: `qubit[2] q; qubit spectator; h q;`,
			want: []complex128{
				0.5,
				0,
				0.5,
				0,
				0.5,
				0,
				0.5,
				0,
			},
		},
		{
			name: "broadcast CX preserves phase",
			text: `qubit[2] c; qubit[2] t; x c; cx c, t;`,
			want: []complex128{
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				0,
				1,
			},
		},
	}

	for _, c := range cases {
		qsim, _, err := runSource(`include "../testdata/stdgates.qasm";` + c.text)
		if err != nil {
			t.Fatal(err)
		}

		got := qsim.Amplitude()
		if len(got) != len(c.want) {
			t.Fatalf("got %d amplitudes, want %d", len(got), len(c.want))
		}

		for i := range got {
			if cmplx.Abs(got[i]-c.want[i]) > 1e-12 {
				t.Errorf("amplitude[%d]=%v, want %v", i, got[i], c.want[i])
			}
		}
	}
}

func TestExecute_controlledGphase(t *testing.T) {
	type testCase struct {
		text   string
		active func(int) bool
		want   []complex128
	}

	cases := func() []testCase {
		cases := []testCase{
			{
				text: `ctrl @ gphase(pi/2) q[0];`,
				active: func(i int) bool {
					return i&0b100 != 0
				},
			},
			{
				text: `negctrl @ gphase(pi/2) q[0];`,
				active: func(i int) bool {
					return i&0b100 == 0
				},
			},
			{
				text: `ctrl(2) @ gphase(pi/2) q[0], q[1];`,
				active: func(i int) bool {
					return i&0b110 == 0b110
				},
			},
			{
				text: `ctrl @ negctrl @ gphase(pi/2) q[0], q[1];`,
				active: func(i int) bool {
					return i&0b110 == 0b100
				},
			},
			{
				text: `negctrl @ ctrl @ gphase(pi/2) q[2], q[0];`,
				active: func(i int) bool {
					return i&0b101 == 0b100
				},
			},
			{
				text: `negctrl(2) @ gphase(pi/2) q[2], q[0];`,
				active: func(i int) bool {
					return i&0b101 == 0
				},
			},
			{
				text: `inv @ ctrl @ gphase(-pi/2) q[0];`,
				active: func(i int) bool {
					return i&0b100 != 0
				},
			},
			{
				text: `ctrl @ pow(2) @ gphase(pi/4) q[0];`,
				active: func(i int) bool {
					return i&0b100 != 0
				},
			},
		}

		for i := range cases {
			c := &cases[i]
			c.want = make([]complex128, 8)
			for j := range c.want {
				c.want[j] = complex(1/math.Sqrt(8), 0)
				if c.active(j) {
					c.want[j] *= 1i
				}
			}
		}

		return cases
	}()

	for _, c := range cases {
		qsim, _, err := runSource(`include "../testdata/stdgates.qasm"; qubit[3] q; h q;` + c.text)
		if err != nil {
			t.Fatal(err)
		}

		got := qsim.Amplitude()
		if len(got) != len(c.want) {
			t.Fatalf("%s: got %d amplitudes, want %d", c.text, len(got), len(c.want))
		}

		for i := range got {
			if cmplx.Abs(got[i]-c.want[i]) > 1e-12 {
				t.Errorf("amplitude[%d]=%v, want %v", i, got[i], c.want[i])
			}
		}
	}
}

func TestExecute_broadcast(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{
			name: "register control and scalar target",
			text: `qubit[2] c; qubit t; U(pi,0,pi) c[0]; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b101,
		},
		{
			name: "register control and register target",
			text: `qubit[2] c; qubit[2] t; U(pi,0,pi) c[0]; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b1010,
		},
		{
			name: "scalar control and register target",
			text: `qubit c; qubit[2] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b111,
		},
		{
			name: "negative register control",
			text: `qubit[2] c; qubit[2] t; U(pi,0,pi) c[0]; negctrl @ U(pi,0,pi) c,t;`,
			want: 0b1001,
		},
		{
			name: "negative scalar control",
			text: `qubit c; qubit[2] t; negctrl @ U(pi,0,pi) c,t;`,
			want: 0b011,
		},
		{
			name: "multiple register controls",
			text: `qubit[2] a; qubit[2] b; qubit[2] t; U(pi,0,pi) a[0]; U(pi,0,pi) b[0]; ctrl(2) @ U(pi,0,pi) a,b,t;`,
			want: 0b101010,
		},
		{
			name: "mixed controls",
			text: `qubit[2] a; qubit b; qubit[2] t; U(pi,0,pi) a[0]; ctrl @ negctrl @ U(pi,0,pi) a,b,t;`,
			want: 0b10010,
		},
		{
			name: "user-defined gate",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit[2] c; qubit[2] t; U(pi,0,pi) c[0]; cx c,t;`,
			want: 0b1010,
		},
		{
			name: "single-element arrays",
			text: `qubit[1] c; qubit[1] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b11,
		},
		{
			name: "indexed single-element control array",
			text: `qubit[1] c; qubit[2] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c[0],t;`,
			want: 0b111,
		},
		{
			name: "indexed single-element target array",
			text: `qubit[2] c; qubit[1] t; U(pi,0,pi) c[0]; ctrl @ U(pi,0,pi) c,t[0];`,
			want: 0b101,
		},
		{
			name: "scalar alias",
			text: `qubit[1] a; let c=a[0]; qubit[2] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b111,
		},
		{
			name: "user-defined gate with scalar control",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit c; qubit[2] t; U(pi,0,pi) c; cx c,t;`,
			want: 0b111,
		},
		{
			name: "nested user-defined gate with single-element arrays",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } gate g c,t { cx c,t; } qubit[1] c; qubit[1] t; U(pi,0,pi) c; g c,t;`,
			want: 0b11,
		},
		{
			name: "subroutine scalar parameter",
			text: `def f(qubit c, qubit[2] t) { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; U(pi,0,pi) c; f(c[0],t);`,
			want: 0b111,
		},
	}

	for _, c := range cases {
		qsim, _, err := runSource(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := qsim.Probability()[c.want]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: P(%b)=%v, want 1; probabilities=%v", c.name, c.want, got, qsim.Probability())
		}
	}
}

func TestExecute_bitRegisterAssignmentCopies(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "declaration then write destination",
			text: `bit[2] a = "10"; bit[2] b = a; b[0] = false;`,
			want: "map[a:[true false] b:[false false]]",
		},
		{
			name: "declaration then write source",
			text: `bit[2] a = "10"; bit[2] b = a; a[0] = false;`,
			want: "map[a:[false false] b:[true false]]",
		},
		{
			name: "assignment then write destination",
			text: `bit[2] a = "10"; bit[2] b = "00"; b = a; b[0] = false;`,
			want: "map[a:[true false] b:[false false]]",
		},
		{
			name: "assignment then write source",
			text: `bit[2] a = "10"; bit[2] b = "00"; b = a; a[0] = false;`,
			want: "map[a:[false false] b:[true false]]",
		},
		{
			name: "assignment from nested scope",
			text: `bit[2] a = "10"; bit[2] b = "00"; if (true) { b = a; b[0] = false; }`,
			want: "map[a:[true false] b:[false false]]",
		},
		{
			name: "measurement into destination",
			text: `qubit q; reset q; bit[2] a = "10"; bit[2] b = a; measure q -> b[0];`,
			want: "map[a:[true false] b:[false false]]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := fmt.Sprint(env.Clbits); got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_bitwiseDoesNotMutateOperands(t *testing.T) {
	cases := []struct {
		expr string
	}{
		{
			expr: `a & b`,
		},
		{
			expr: `a | b`,
		},
		{
			expr: `a ^ b`,
		},
		{
			expr: `~a`,
		},
		{
			expr: `a << 0`,
		},
		{
			expr: `a << 1`,
		},
		{
			expr: `a >> 1`,
		},
	}

	for _, c := range cases {
		_, env, err := runSource(`bit[4] a = "1010"; bit[4] b = "1100"; bit[4] c = ` + c.expr + `; c[0] = false;`)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.expr, err)
			continue
		}

		if !reflect.DeepEqual(env.Clbits["a"], []bool{
			true,
			false,
			true,
			false,
		}) {
			t.Errorf("%s: operands changed: %v", c.expr, env.Clbits)
		}

		if !reflect.DeepEqual(env.Clbits["b"], []bool{
			true,
			true,
			false,
			false,
		}) {
			t.Errorf("%s: operands changed: %v", c.expr, env.Clbits)
		}
	}
}

func TestExecute_casts(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "int a = 42; float b = float(a); float c = b + 0.1;",
			want: "map[a:42 b:42 c:42.1]",
		},
		{
			text: "int a = 42; float b = float(a+0.1);",
			want: "map[a:42 b:42.1]",
		},
		{
			text: "int a = int(42);",
			want: "map[a:42]",
		},
		{
			text: "int a = int(42.123);",
			want: "map[a:42]",
		},
		{
			text: "uint a = uint(42);",
			want: "map[a:42]",
		},
		{
			text: "uint a = uint(42.123);",
			want: "map[a:42]",
		},
		{
			text: "int[32] a = 42;",
			want: "map[a:42]",
		},
		{
			text: "int[64] a = 42;",
			want: "map[a:42]",
		},
		{
			text: "int[64] a = 42;",
			want: "map[a:42]",
		},
	}

	for _, c := range cases {
		_, env, err := runSource(c.text)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if fmt.Sprintf("%v", env.Variables) != c.want {
			t.Errorf("got=%v, want=%v", env.Variables, c.want)
		}
	}
}

func TestExecute_invalidConstDeclarationStatement(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: "const int a = 42; const int a = 43;",
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidAliasDeclarationStatement(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: "qubit[5] q; let q = q[1:4];",
		},
		{
			text: "qubit q; let q = q;",
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidMeasureArrowAssignmentStatement(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `
				qubit[3] q;
				bit c;
				measure q -> c;
			`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidUserDefinedGateCallStatement(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `
				gate u q { }
				gate u q { }
			`,
		},
		{
			text: `qubit[2] q; myg(pi, 0, pi) q;`,
		},
		{
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; }
				qubit q;
				u(a, 0, pi) q;
			`,
		},
		{
			text: `
				gate myg q { }
				int a = 1;
				myg a;
			`,
		},
		{
			text: `
				gate myg q { myx q; }
				qubit q;
				myg q;
			`,
		},
		{
			text: `gate g a { barrier a; missing a; } qubit q; g q;`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidDefStatement(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `
				qubit q;
				xm(q);
			`,
		},
		{
			text: "def f(qubit q) -> bit { return 1; } def f(qubit q) -> bit { return 0; }",
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidForStatement(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `for int i in [0:0:3] { break; }`,
		},
		{
			text: `for int i in [3:0:0] { break; }`,
		},
		{
			text: `for int i in [0:] { break; }`,
		},
		{
			text: `for int i in [:3] { break; }`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidReturn(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `def f() -> int { return missing; } int result = f();`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidBroadcast(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `qubit[2] c; qubit[3] t; ctrl @ U(pi,0,pi) c,t;`,
		},
		{
			text: `qubit[1] c; qubit[2] t; ctrl @ U(pi,0,pi) c,t;`,
		},
		{
			text: `qubit[2] c; qubit[1] t; ctrl @ U(pi,0,pi) c,t;`,
		},
		{
			text: `qubit[1] c; qubit[2] t; negctrl @ U(pi,0,pi) c,t;`,
		},
		{
			text: `qubit[1] a; qubit[2] b; qubit t; ctrl(2) @ U(pi,0,pi) a,b,t;`,
		},
		{
			text: `qreg c[1]; qreg t[2]; ctrl @ U(pi,0,pi) c,t;`,
		},
		{
			text: `qubit[1] c; qubit[2] t; let a=c; ctrl @ U(pi,0,pi) a,t;`,
		},
		{
			text: `qubit a; qubit b; let c=a++b; qubit[1] t; ctrl @ U(pi,0,pi) c,t;`,
		},
		{
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; cx c,t;`,
		},
		{
			text: `gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; } qubit[1] a; qubit[2] b; g a,b;`,
		},
		{
			text: `gate g a,b {} qubit[1] a; qubit[2] b; g a,b;`,
		},
		{
			text: `def f(qubit[1] c, qubit[2] t) { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; f(c,t);`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidBitwiseOperand(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `true & 1;`,
		},
		{
			text: `1 | true;`,
		},
		{
			text: `1 ^ false;`,
		},
		{
			text: `1.5 & 2;`,
		},
		{
			text: `1 | 2.5;`,
		},
		{
			text: `1.5 ^ 2.5;`,
		},
		{
			text: `"10" & "1";`,
		},
		{
			text: `"1" | "10";`,
		},
		{
			text: `"10" ^ "1";`,
		},
		{
			text: `true & "1";`,
		},
		{
			text: `"1" | true;`,
		},
		{
			text: `"1" ^ 1;`,
		},
		{
			text: `~1.5;`,
		},
		{
			text: `1.5 << 1;`,
		},
		{
			text: `1 >> 1.5;`,
		},
		{
			text: `1 << true;`,
		},
		{
			text: `1 << -1;`,
		},
		{
			text: `1 >> -1;`,
		},
		{
			text: `"10" << -1;`,
		},
		{
			text: `true >> -1;`,
		},
		{
			text: `1 << int(-1);`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_invalidUndefinedBitwiseOperand(t *testing.T) {
	cases := []struct {
		text string
	}{
		{
			text: `missing & true;`,
		},
		{
			text: `true | missing;`,
		},
		{
			text: `true ^ missing;`,
		},
		{
			text: `true << missing;`,
		},
	}

	for _, c := range cases {
		if _, _, err := runSource(c.text); err == nil {
			t.Errorf("%s: expected error", c.text)
		}
	}
}

func TestExecute_endPropagation(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "statement",
			text: `end;`,
		},
		{
			name: "nested scope",
			text: `{ { end; } touch(q); }`,
		},
		{
			name: "if",
			text: `if (true) { end; }`,
		},
		{
			name: "else",
			text: `if (false) {} else { end; }`,
		},
		{
			name: "for body",
			text: `for int i in [0:1] { end; }`,
		},
		{
			name: "while body",
			text: `while (true) { end; }`,
		},
		{
			name: "switch body",
			text: `switch (1) { case 1 { end; } }`,
		},
		{
			name: "function",
			text: `stop();`,
		},
		{
			name: "nested return",
			text: `def f() -> int { return stop(); } f();`,
		},
		{
			name: "initializer",
			text: `int result=stop();`,
		},
		{
			name: "constant",
			text: `const int result=stop();`,
		},
		{
			name: "array literal",
			text: `array[int[64], 2] result={stop(),touch(q)};`,
		},
		{
			name: "cast",
			text: `int(stop());`,
		},
		{
			name: "additive left",
			text: `stop()+touch(q);`,
		},
		{
			name: "additive right",
			text: `1+stop();`,
		},
		{
			name: "multiplicative",
			text: `stop()*touch(q);`,
		},
		{
			name: "unary",
			text: `-stop();`,
		},
		{
			name: "power",
			text: `stop()**touch(q);`,
		},
		{
			name: "equality",
			text: `stop()==touch(q);`,
		},
		{
			name: "comparison",
			text: `stop()<touch(q);`,
		},
		{
			name: "logical and",
			text: `true && stop();`,
		},
		{
			name: "logical or",
			text: `false || stop();`,
		},
		{
			name: "bitwise",
			text: `1 & stop();`,
		},
		{
			name: "shift",
			text: `1 << stop();`,
		},
		{
			name: "argument",
			text: `mod(stop(),touch(q));`,
		},
		{
			name: "if condition",
			text: `if (stop()) { touch(q); }`,
		},
		{
			name: "while condition",
			text: `while (stop()) { touch(q); }`,
		},
		{
			name: "for range",
			text: `for int i in [0:stop()] { touch(q); }`,
		},
		{
			name: "switch expression",
			text: `switch (stop()) { default { touch(q); } }`,
		},
		{
			name: "switch case",
			text: `switch (1) { case stop(),touch(q) {} }`,
		},
		{
			name: "gate argument",
			text: `U(stop(),touch(q),0) q;`,
		},
		{
			name: "global phase",
			text: `gphase(stop());`,
		},
		{
			name: "gate power",
			text: `pow(stop()) @ U(0,0,0) q;`,
		},
		{
			name: "gate control",
			text: `ctrl(stop()) @ U(0,0,0) q;`,
		},
		{
			name: "user gate argument",
			text: `gate g(theta) a { U(theta,0,0) a; } g(stop()) q;`,
		},
		{
			name: "nested gate",
			text: `gate g a { U(stop(),0,0) a; } gate h a { g a; } h q;`,
		},
		{
			name: "index",
			text: `q[stop()];`,
		},
		{
			name: "index range",
			text: `q[0:stop()];`,
		},
		{
			name: "bit index",
			text: `bit[1] m; m[stop()];`,
		},
		{
			name: "bit index range",
			text: `bit[1] m; m[0:stop()];`,
		},
		{
			name: "reset operand",
			text: `reset q[stop()];`,
		},
		{
			name: "measurement operand",
			text: `measure q[stop()];`,
		},
		{
			name: "assignment index",
			text: `bit[1] result; result[stop()]=touch(q);`,
		},
		{
			name: "measurement target",
			text: `bit[1] result; measure q -> result[stop()];`,
		},
		{
			name: "qubit size",
			text: `qubit[stop()] result;`,
		},
		{
			name: "array size",
			text: `array[int[64], stop()] result;`,
		},
		{
			name: "array element size",
			text: `array[int[stop()], 1] result;`,
		},
	}

	for _, c := range cases {
		text := `
				int touched=0; qubit q;
				def stop() -> int { end; }
				def touch(qubit arg) -> int { U(pi,0,pi) arg; return 1; }
			` + c.text + ` touched=1; U(pi,0,pi) q;`

		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Fatalf("%s: compile: %v", c.name, err)
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if got := result.Variables["touched"]; got != int64(0) {
			t.Errorf("%s: statement after end executed: %v", c.name, got)
		}

		if !result.Q.
			Qubit().
			IsZero() {
			t.Errorf("%s: gate after end executed", c.name)
		}
	}
}

func TestExecute_additiveExpression(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "1 + 3;",
			want: "4",
		},
		{
			text: "1.1 + 3;",
			want: "4.1",
		},
		{
			text: "1.0 - 3;",
			want: "-2",
		},
		{
			text: "1 - 3.1;",
			want: "-2.1",
		},
		{
			text: "1.3 - 3.1;",
			want: "-1.8",
		},
		{
			text: "int(1.5)+int(2.5);",
			want: "3",
		},
		{
			text: "int(1.5)-int(2.5);",
			want: "-1",
		},
		{
			text: "int(2.5)+1;",
			want: "3",
		},
		{
			text: "int(2.5)+1.5;",
			want: "3.5",
		},
		{
			text: "1+int(2.5);",
			want: "3",
		},
		{
			text: "1.5+int(2.5);",
			want: "3.5",
		},
		{
			text: "int(2.5)-1;",
			want: "1",
		},
		{
			text: "int(2.5)-1.5;",
			want: "0.5",
		},
		{
			text: "1-int(2.5);",
			want: "-1",
		},
		{
			text: "1.5-int(2.5);",
			want: "-0.5",
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "float",
		})
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if fmt.Sprintf("%v", result) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_multiplicativeExpression(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "1 * 3;",
			want: "3",
		},
		{
			text: "1.0 * 3;",
			want: "3",
		},
		{
			text: "2 * 3.1;",
			want: "6.2",
		},
		{
			text: "2.5 * 3.1;",
			want: "7.75",
		},
		{
			text: "4 / 2;",
			want: "2",
		},
		{
			text: "10 % 3;",
			want: "1",
		},
		{
			text: "int(1) * int(3);",
			want: "3",
		},
		{
			text: "int(9) / int(3);",
			want: "3",
		},
		{
			text: "int(9) % int(3);",
			want: "0",
		},
		{
			text: "int(1) * 3;",
			want: "3",
		},
		{
			text: "int(9) / 3;",
			want: "3",
		},
		{
			text: "int(9) % 3;",
			want: "0",
		},
		{
			text: "int(1) * 3.0;",
			want: "3",
		},
		{
			text: "int(9) / 3.0;",
			want: "3",
		},
		{
			text: "9 % int(3);",
			want: "0",
		},
		{
			text: "1 * int(3);",
			want: "3",
		},
		{
			text: "9 / int(3);",
			want: "3",
		},
		{
			text: "1.0 * int(3);",
			want: "3",
		},
		{
			text: "9.0 / int(3);",
			want: "3",
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "float",
		})
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if fmt.Sprintf("%v", result) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_parenthesisExpression(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "(1 + 3) * 4;",
			want: "16",
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "float",
		})
		if err != nil {
			t.Fail()
		}

		if fmt.Sprintf("%v", result) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_callExpression(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "sin(1.0);",
			want: "0.8414709848078965",
		},
		{
			text: "cos(1.0);",
			want: "0.5403023058681398",
		},
		{
			text: "tan(1.0);",
			want: "1.557407724654902",
		},
		{
			text: "arcsin(0.5);",
			want: "0.5235987755982989",
		},
		{
			text: "arccos(0.5);",
			want: "1.0471975511965976",
		},
		{
			text: "arctan(1.0);",
			want: "0.7853981633974483",
		},
		{
			text: "ceiling(1.1);",
			want: "2",
		},
		{
			text: "floor(1.1);",
			want: "1",
		},
		{
			text: "sqrt(2.0);",
			want: "1.4142135623730951",
		},
		{
			text: "exp(1.0);",
			want: "2.718281828459045",
		},
		{
			text: "log(2.0);",
			want: "0.6931471805599453",
		},
		{
			text: "mod(10.0, 3.0);",
			want: "1",
		},
		{
			text: "sin(0);",
			want: "0",
		},
		{
			text: "cos(0);",
			want: "1",
		},
		{
			text: "tan(0);",
			want: "0",
		},
		{
			text: "arcsin(0);",
			want: "0",
		},
		{
			text: "arccos(1);",
			want: "0",
		},
		{
			text: "arctan(0);",
			want: "0",
		},
		{
			text: "ceiling(1);",
			want: "1",
		},
		{
			text: "floor(1);",
			want: "1",
		},
		{
			text: "sqrt(4);",
			want: "2",
		},
		{
			text: "exp(0);",
			want: "1",
		},
		{
			text: "log(1);",
			want: "0",
		},
		{
			text: "mod(5,2);",
			want: "1",
		},
		{
			text: "sqrt(uint(4));",
			want: "2",
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "float",
		})
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if fmt.Sprintf("%v", result) != c.want {
			t.Errorf("%s: got=%v, want=%v", c.text, result, c.want)
		}
	}
}

func TestExecute_powerExpression(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: "2**3;",
			want: "8",
		},
		{
			text: "2**0.5;",
			want: "1.4142135623730951",
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "float",
		})
		if err != nil {
			t.Errorf("unexpected error: %v", err)
			continue
		}

		if fmt.Sprintf("%v", result) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_logicalOrExpression(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{
			text: "false || false;",
			want: false,
		},
		{
			text: "true || false;",
			want: true,
		},
		{
			text: "false || true;",
			want: true,
		},
		{
			text: "true || true;",
			want: true,
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "bool",
		})
		if err != nil {
			t.Fail()
		}

		if result.(bool) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_logicalAndExpression(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{
			text: "false && false;",
			want: false,
		},
		{
			text: "true && false;",
			want: false,
		},
		{
			text: "false && true;",
			want: false,
		},
		{
			text: "true && true;",
			want: true,
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "bool",
		})
		if err != nil {
			t.Fail()
		}

		if result.(bool) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_bitwiseAndExpression(t *testing.T) {
	cases := []struct {
		text string
		want int64
	}{
		{
			text: "10 & 12;",
			want: 8,
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "int",
		})
		if err != nil {
			t.Fail()
		}

		if result.(int64) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_bitwiseOrExpression(t *testing.T) {
	cases := []struct {
		text string
		want int64
	}{
		{
			text: "10 | 12;",
			want: 14,
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "int",
		})
		if err != nil {
			t.Fail()
		}

		if result.(int64) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_bitwiseXorExpression(t *testing.T) {
	cases := []struct {
		text string
		want int64
	}{
		{
			text: "10 ^ 12;",
			want: 6,
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "int",
		})
		if err != nil {
			t.Fail()
		}

		if result.(int64) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_bitshiftExpression(t *testing.T) {
	cases := []struct {
		text string
		want int64
	}{
		{
			text: "11 << 2;",
			want: 44,
		},
		{
			text: "11 >> 1;",
			want: 5,
		},
		{
			text: "11 >> 1 << 1;",
			want: 10,
		},
	}

	for _, c := range cases {
		result, err := evaluateSource(c.text, ir.Type{
			Kind: "int",
		})
		if err != nil {
			t.Fail()
		}

		if result.(int64) != c.want {
			t.Errorf("got=%v, want=%v", result, c.want)
		}
	}
}

func TestExecute_classicalBitOperators(t *testing.T) {
	cases := []struct {
		op   string
		a    bool
		b    bool
		want bool
	}{
		{
			op:   "&",
			a:    false,
			b:    false,
			want: false,
		},
		{
			op:   "&",
			a:    false,
			b:    true,
			want: false,
		},
		{
			op:   "&",
			a:    true,
			b:    false,
			want: false,
		},
		{
			op:   "&",
			a:    true,
			b:    true,
			want: true,
		},
		{
			op:   "|",
			a:    false,
			b:    false,
			want: false,
		},
		{
			op:   "|",
			a:    false,
			b:    true,
			want: true,
		},
		{
			op:   "|",
			a:    true,
			b:    false,
			want: true,
		},
		{
			op:   "|",
			a:    true,
			b:    true,
			want: true,
		},
		{
			op:   "^",
			a:    false,
			b:    false,
			want: false,
		},
		{
			op:   "^",
			a:    false,
			b:    true,
			want: true,
		},
		{
			op:   "^",
			a:    true,
			b:    false,
			want: true,
		},
		{
			op:   "^",
			a:    true,
			b:    true,
			want: false,
		},
	}

	for _, c := range cases {
		texts := []string{
			fmt.Sprintf(`bit a = %t; bit b = %t; bit s = a %s b; s;`, c.a, c.b, c.op),
			fmt.Sprintf(`bit[2] m; m[0] = %t; m[1] = %t; bit s = m[0] %s m[1]; s;`, c.a, c.b, c.op),
		}

		for _, text := range texts {
			got, err := evaluateSource(text, ir.Type{
				Kind: "bool",
			})
			if err != nil {
				t.Errorf("%s: unexpected error: %v", text, err)
				continue
			}

			if got != c.want {
				t.Errorf("%s: got=%v (%T), want=%v", text, got, got, c.want)
			}
		}
	}
}

func TestExecute_bitwiseExpressions(t *testing.T) {
	cases := []struct {
		name string
		text string
		typ  ir.Type
		want any
	}{
		{
			name: "issue 52",
			text: `OPENQASM 3.0; bit[2] m; bit s; m[0] = 1; m[1] = 0; s = m[0] ^ m[1]; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "assign one to bit",
			text: `bit s; s = 1; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "assign zero to bit",
			text: `bit s = true; s = 0; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "clear indexed bit",
			text: `bit[2] m = "11"; m[0] = 0; m[0];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "syndrome",
			text: `bit[7] m = "1010101"; bit s = m[0] ^ m[2] ^ m[4] ^ m[6]; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "syndrome odd parity",
			text: `bit[7] m = "1010100"; bit s = m[0] ^ m[2] ^ m[4] ^ m[6]; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit not true",
			text: `bit a = true; bit s = ~a; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "bit not false",
			text: `bit a; bit s = ~a; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "indexed not",
			text: `bit[2] m = "10"; ~m[1];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit left shift zero",
			text: `bit a = true; a << 0;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit left shift",
			text: `bit a = true; a << 1;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "bit right shift zero",
			text: `bit a = true; a >> 0;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit right shift",
			text: `bit a = true; a >> 1;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "register and",
			text: `bit[4] a = "1010"; bit[4] b = "1100"; bit[4] c = a & b; c;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				true,
				false,
				false,
				false,
			},
		},
		{
			name: "register or",
			text: `"1010" | "1100";`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				true,
				true,
				true,
				false,
			},
		},
		{
			name: "register xor",
			text: `"1010" ^ "1100";`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				true,
				true,
				false,
			},
		},
		{
			name: "register not",
			text: `~"1010";`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				true,
				false,
				true,
			},
		},
		{
			name: "register left shift",
			text: `"10001111" << 1;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(8),
				},
			},
			want: []bool{
				false,
				false,
				false,
				true,
				true,
				true,
				true,
				false,
			},
		},
		{
			name: "register right shift",
			text: `"10001111" >> 2;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(8),
				},
			},
			want: []bool{
				false,
				false,
				true,
				false,
				false,
				false,
				true,
				true,
			},
		},
		{
			name: "register shift zero",
			text: `"1010" << 0;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				true,
				false,
				true,
				false,
			},
		},
		{
			name: "register shift width",
			text: `"1010" << 4;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				false,
				false,
				false,
			},
		},
		{
			name: "register shift beyond width",
			text: `"1010" >> 9223372036854775807;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				false,
				false,
				false,
			},
		},
		{
			name: "register chained shift",
			text: `"1001" << 1 >> 1;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				false,
				false,
				true,
			},
		},
		{
			name: "precedence",
			text: `bit[3] m = "101"; m[0] | m[1] ^ m[2] & ~m[0];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "cast integer and",
			text: `int(10) & 12;`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(8),
		},
		{
			name: "cast integer or",
			text: `10 | int(12);`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(14),
		},
		{
			name: "cast integer xor",
			text: `int(10) ^ int(12);`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(6),
		},
		{
			name: "unsigned and",
			text: `uint(10) & uint(12);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(8),
		},
		{
			name: "unsigned or",
			text: `uint(10) | uint(12);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(14),
		},
		{
			name: "unsigned xor",
			text: `uint(10) ^ uint(12);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(6),
		},
		{
			name: "unsigned not",
			text: `~uint(5);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: ^uint(5),
		},
		{
			name: "cast integer shift",
			text: `int(11) << 2;`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(44),
		},
		{
			name: "unsigned shift",
			text: `uint(11) >> uint(1);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(5),
		},
		{
			name: "bit logical and",
			text: `bit[2] m = "10"; m[0] && m[1];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "bit logical or",
			text: `bit[2] m = "10"; m[0] || m[1];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
	}

	for _, c := range cases {
		got, err := evaluateSource(c.text, c.typ)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v (%T), want=%v (%T)", c.name, got, got, c.want, c.want)
		}
	}
}

// Regression cases carried over from the AST interpreter.
func runSource(text string) (*q.Q, *executor.Result, error) {
	circuit, err := compiler.Compile(text)
	if err != nil {
		return nil, nil, err
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		return nil, nil, err
	}

	return result.Q, result, nil
}

// Evaluate the final expression through a typed declaration and the public API.
func evaluateSource(text string, typ ir.Type) (any, error) {
	circuit, err := compiler.Compile(text)
	if err != nil {
		return nil, err
	}

	if len(circuit.Ops) == 0 {
		return nil, fmt.Errorf("source has no expression")
	}

	n := len(circuit.Ops) - 1
	expression, ok := circuit.Ops[n].(*ir.ExpressionStatement)
	if !ok {
		return nil, fmt.Errorf("source does not end with an expression")
	}

	const name = "__test_expression_result"
	circuit.Ops[n] = &ir.Declaration{
		Name:  name,
		Type:  typ,
		Value: expression.Expression,
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		return nil, err
	}

	if typ.Kind == "bit" {
		return result.Clbits[name], nil
	}

	return result.Variables[name], nil
}

func TestExecute_numericAngleToBit(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "halfTurn",
			text: `angle[4] a = pi; bit[4] b = bit[4](a);`,
			want: "1000",
		},
		{
			name: "negative",
			text: `angle[4] a = -pi/2; bit[4] b = bit[4](a);`,
			want: "1100",
		},
		{
			name: "wrapped",
			text: `angle[4] a = 5*pi/2; bit[4] b = bit[4](a);`,
			want: "0100",
		},
		{
			name: "zero",
			text: `angle[4] a; bit[4] b = bit[4](a);`,
			want: "0000",
		},
		{
			name: "explicitCast",
			text: `bit[4] b = bit[4](angle[4](pi));`,
			want: "1000",
		},
		{
			name: "assignment",
			text: `angle[4] a; a = pi/2; bit[4] b = bit[4](a);`,
			want: "0100",
		},
		{
			name: "arithmetic",
			text: `angle[4] a = pi/2; a += pi/2; bit[4] b = bit[4](a);`,
			want: "1000",
		},
		{
			name: "subroutine",
			text: `def echo(angle[4] a) -> angle[4] { return a; } bit[4] b = bit[4](echo(pi));`,
			want: "1000",
		},
		{
			name: "singleBit",
			text: `angle[1] a = pi; bit[1] b = bit[1](a);`,
			want: "1",
		},
		{
			name: "fullWidth",
			text: `angle[64] a = pi; bit[64] b = bit[64](a);`,
			want: "1000000000000000000000000000000000000000000000000000000000000000",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		var got strings.Builder
		for _, bit := range result.Clbits["b"] {
			if bit {
				got.WriteByte('1')
			} else {
				got.WriteByte('0')
			}
		}

		if got.String() != c.want {
			t.Errorf("%s: got=%s, want=%s", c.name, got.String(), c.want)
		}
	}
}

func TestExecute_invalidNumericAngleToBit(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{
			text: `angle[4] a = pi; bit[8] b = bit[8](a);`,
			want: "angle to bit width mismatch",
		},
		{
			text: `angle[4] a = pi; bit[2] b = bit[2](a);`,
			want: "angle to bit width mismatch",
		},
		{
			text: `angle[1] a = pi; bit b = bit(a);`,
			want: "angle to bit requires an explicit width",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("compile(%q): %v", c.text, err)
			continue
		}

		if _, err := executor.Execute(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("execute(%q): got=%v, want=%q", c.text, err, c.want)
		}
	}
}

func TestExecute_nopAndUnaryPlus(t *testing.T) {
	const text = `
        include "stdgates.inc";
        gate flip(a) q { nop; nop q, q; rx(+a) q; }
        qubit[+2] q; qubit[0] empty;
        let a = q[0:1];
        nop; nop a, q[0], empty; nop $7, $7;
        x q[0]; ctrl @ flip(+pi) q[0], q[1];
        nop q, $7;
    `
	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		want    []float64
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			want: []float64{0, 0, 0, 0, 0, 0, 1, 0},
		},
		{
			name:    "optimized",
			prepare: optimizer.Optimize,
			want:    []float64{0, 0, 0, 0, 0, 0, 1, 0},
		},
		{
			name: "resolved",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				optimized, err := optimizer.Optimize(circuit)
				if err != nil {
					return nil, err
				}

				return lowering.Lower(optimized)
			},
			want: []float64{0, 0, 0, 0, 0, 0, 1, 0},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		input, err := c.prepare(circuit)
		if err != nil {
			t.Errorf("%s: prepare: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(input)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		probabilities := result.Q.Probability()
		if len(probabilities) != len(c.want) {
			t.Errorf("%s: probabilities=%v, want=%v", c.name, probabilities, c.want)
			continue
		}

		for i, probability := range probabilities {
			if math.Abs(probability-c.want[i]) > 1e-12 {
				t.Errorf("%s: probability[%d]=%v, want=%v", c.name, i, probability, c.want[i])
			}
		}
	}
}

func TestExecute_unaryPlusValues(t *testing.T) {
	const text = `
        int calls;
        def next() -> int { calls += 1; return -3; }
        int n = +next();
        uint[8] u = +uint[8](5);
        float f = +(-1.5);
        angle[4] a = pi;
        bit[4] b = bit[4](+a);
        qubit[+uint[4](bit[4](+a))] q;
    `
	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		want    map[string]any
		bits    []bool
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			want: map[string]any{
				"calls": int64(1),
				"n":     int64(-3),
				"u":     uint(5),
				"f":     -1.5,
			},
			bits: []bool{true, false, false, false},
		},
		{
			name:    "optimized",
			prepare: optimizer.Optimize,
			want: map[string]any{
				"calls": int64(1),
				"n":     int64(-3),
				"u":     uint(5),
				"f":     -1.5,
			},
			bits: []bool{true, false, false, false},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		input, err := c.prepare(circuit)
		if err != nil {
			t.Errorf("%s: prepare: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(input)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		for name, want := range c.want {
			if !reflect.DeepEqual(result.Variables[name], want) {
				t.Errorf("%s: %s=%v, want=%v", c.name, name, result.Variables[name], want)
			}
		}

		if !reflect.DeepEqual(result.Clbits["b"], c.bits) {
			t.Errorf("%s: bits=%v, want=%v", c.name, result.Clbits["b"], c.bits)
		}
	}
}

func TestExecute_invalidNewSyntaxValues(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "nopIndex",
			text: `qubit[2] q; nop q[2];`,
		},
		{
			name: "unaryPlusBoolean",
			text: `bool b = +true;`,
		},
		{
			name: "unaryPlusQubit",
			text: `qubit q; int n = +q;`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit); err == nil {
			t.Errorf("%s: expected execution error", c.name)
		}

		if _, err := lowering.Lower(circuit); err == nil {
			t.Errorf("%s: expected lowering error", c.name)
		}
	}
}
