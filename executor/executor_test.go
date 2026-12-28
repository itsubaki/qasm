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
	"github.com/itsubaki/q/math/epsilon"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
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
	type want struct {
		Variables map[string]any
		Clbits    map[string][]bool
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "feedback",
			text: `include "stdgates.inc"; qubit q; x q;
				bit m = measure q; int count = 0;
				while (m) { count += 1; if (count == 2) { reset q; }
					m = measure q; if (!m) { break; } continue; }
				if (!m) { count += 1; } else { count = 100; }`,
			want: want{
				Variables: map[string]any{
					"count": int64(3),
				},
				Clbits: map[string][]bool{
					"m": {
						false,
					},
				},
			},
		},
		{
			name: "loops and end",
			text: `int total; for int i in [4:-1:0] {
				if (i == 3) { continue; } if (i == 1) { break; } total += i; }
				for int j in {2, 3} { total += j; } end; total = -1;`,
			want: want{
				Variables: map[string]any{
					"total": int64(11),
				},
			},
		},
		{
			name: "lexical scope and recursion",
			text: `const int n = 2;
				def f(int x) -> int { if (x == 0) { return n; } return f(x-1) + 1; }
				int result; { int n = 100; result = f(3); }`,
			want: want{
				Variables: map[string]any{
					"n":      int64(2),
					"result": int64(5),
				},
			},
		},
		{
			name: "return measurement",
			text: `include "stdgates.inc";
				def readout(qubit q) -> bit { x q; return measure q; }
				qubit q; bit m = readout(q);`,
			want: want{
				Clbits: map[string][]bool{
					"m": {
						true,
					},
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
			want: want{
				Variables: map[string]any{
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
				Clbits: map[string][]bool{
					"m": {
						true,
						false,
						true,
					},
				},
			},
		},
		{
			name: "array reference parameters",
			text: `def f(readonly array[int[32], #dim=2] a, mutable array[float, 2] b) -> int {
					b[1] = a[1, 0]; return a[0, 1]; }
				array[int[32], 2, 2] a = {{1, 2}, {3, 4}};
				array[float, 2] b = {0.0, 0.0}; int result = f(a, b);`,
			want: want{
				Variables: map[string]any{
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
		},
		{
			name: "switch matching before default",
			text: `bit[2] m = "10"; int result;
				switch (int(m)) { default { result = 100; } case 1, 2 { result = 7; } }`,
			want: want{
				Variables: map[string]any{
					"result": int64(7),
				},
				Clbits: map[string][]bool{
					"m": {
						true,
						false,
					},
				},
			},
		},
		{
			name: "bitwise and casts",
			text: `bit[4] a = "1010"; bit[4] b = ~a;
				b ^= "0011"; b <<= 1; a[0:2] = "011";
				uint[4] u = 15; u += 1; int[4] i = 15;
				float f = sqrt(4) + sin(pi/2) + mod(5, 2);`,
			want: want{
				Variables: map[string]any{
					"u": uint(0),
					"i": int64(-1),
					"f": 4.0,
				},
				Clbits: map[string][]bool{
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
		},
		{
			name: "short circuit",
			text: `bool a = false && (1/0 == 0); bool b = true || (1/0 == 0);`,
			want: want{
				Variables: map[string]any{
					"a": false,
					"b": true,
				},
			},
		},
		{
			name: "for loop reads integer array before mutation",
			text: `
				array[int, 2] a = {1, 2};
				int result = 0;
				for int v in a {
					result = result * 10 + v;
					a[1] = 3;
				}
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(1),
						int64(3),
					},
					"result": int64(12),
				},
			},
		},
		{
			name: "for loop reads bit register array before mutation",
			text: `
				array[bit[2], 2] a = {"01", "10"};
				int result = 0;
				for int v in a {
					result = result * 10 + v;
					a[1] = "11";
				}
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							true,
						},
						[]bool{
							true,
							true,
						},
					},
					"result": int64(12),
				},
			},
		},
		{
			name: "for loop reads scalar bit array before mutation",
			text: `
				array[bit, 2] a = {true, false};
				int result = 0;
				for int v in a {
					result = result * 10 + v;
					a[1] = true;
				}
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						true,
						true,
					},
					"result": int64(10),
				},
			},
		},
		{
			name: "sliced arrays and overlapping assignment",
			text: `array[int, 3] a = {1, 2, 3}; a[2:-2:0] = a[0:2:2];
				int sum; for int i in a { sum += i; }`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(3),
						int64(2),
						int64(1),
					},
					"sum": int64(6),
				},
			},
		},
		{
			name: "classical register parameters",
			text: `def f(bit[2] bits) -> bit[2] { bits[0] = true; return bits; }
                bit[2] b = "00"; bit[2] out = f(b); bool eq = out == 2;`,
			want: want{
				Variables: map[string]any{
					"eq": true,
				},
				Clbits: map[string][]bool{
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
		},
		{
			name: "array of bit registers",
			text: `array[bit[2], 2] a = {"00", "10"}; a[0][1] = true; bit[2] out = a[0];`,
			want: want{
				Variables: map[string]any{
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
				Clbits: map[string][]bool{
					"out": {
						false,
						true,
					},
				},
			},
		},
		{
			name: "empty multidimensional array references",
			text: `def f(mutable array[int, 0, 2] a) {} array[int, 0, 2] a; f(a);`,
			want: want{
				Variables: map[string]any{
					"a": []any{},
				},
			},
		},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(7),
					},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						false,
					},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							true,
							true,
						},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						false,
					},
				},
				Clbits: map[string][]bool{
					"result": {
						false,
					},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							false,
						},
					},
				},
				Clbits: map[string][]bool{
					"result": {
						true,
						true,
					},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						false,
					},
				},
				Clbits: map[string][]bool{
					"result": {
						false,
					},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							false,
						},
					},
				},
				Clbits: map[string][]bool{
					"result": {
						true,
						true,
					},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(0),
					},
					"conjunction": false,
					"disjunction": true,
				},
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
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(7),
						int64(1),
					},
				},
			},
		},
		{
			name: "column read",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1, 0];
			`,
			want: want{
				Variables: map[string]any{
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
		},
		{
			name: "column assignment",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				array[int[64], 3, 2] b = {{7, 8}, {9, 10}, {11, 12}};
				a[1:2, 0] = b[0:1, 1];
			`,
			want: want{
				Variables: map[string]any{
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
		},
		{
			name: "reversed column",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				array[int[64], 3] result = a[2:-1:0, 1];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(6),
						int64(4),
						int64(2),
					},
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
			want: want{
				Variables: map[string]any{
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
		},
		{
			name: "three dimensions",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2, 2] a = {{{1, 2}, {3, 4}}, {{5, 6}, {7, 8}}};
				array[int[64], 2] result = a[0:1, 1, 0];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(3),
						int64(7),
					},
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
			want: want{
				Variables: map[string]any{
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
		},
		{
			name: "overlapping column assignment",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				a[1:2, 0] = a[0:1, 0];
			`,
			want: want{
				Variables: map[string]any{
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
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(1),
						int64(3),
					},
					"calls": []any{
						int64(1),
					},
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
			want: want{
				Variables: map[string]any{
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
		},
		{
			name: "empty return",
			text: `
				array[int, 1] state;
				def f(mutable array[int, 1] a) { if (true) { return; } a[0] = 1; }
				f(state);
				int touched = state[0];
				int after = 2;
			`,
			want: want{
				Variables: map[string]any{
					"touched": int64(0),
					"after":   int64(2),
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

		result, err := executor.Execute(circuit, executor.WithMaxSteps(10000))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		for name, expected := range c.want.Variables {
			if got := result.Variables[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: %s: got=%v (%T), want=%v (%T)", c.name, name, got, got, expected, expected)
			}
		}

		for name, expected := range c.want.Clbits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, expected)
			}
		}
	}
}

func TestExecute_clbits(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "reorderedMeasurementTargets",
			text: `qubit[2] q; U(pi, 0, pi) q[0]; bit[2] b; b[{1, 0}] = measure q;`,
			want: "01",
		},
		{
			name: "physicalQubitArgument",
			text: `gate flip a { U(pi, 0, pi) a; } def f(qubit a) { flip a; } reset $0; f($0); bit b = measure $0;`,
			want: "1",
		},
		{
			name: "concatenateDisjointSlices",
			text: `qubit[3] q; let a = q[2:2] ++ q[0:1]; U(pi, 0, pi) a[0]; bit[3] b = measure q;`,
			want: "001",
		},
		{
			name: "indexRegisterSlice",
			text: `qubit[3] q; U(pi, 0, pi) q[0:1][1]; bit[3] b = measure q;`,
			want: "010",
		},
		{
			name: "singleQubitRegisterIndex",
			text: `qubit[1] q; U(pi, 0, pi) q[0]; bit b = measure q[0];`,
			want: "1",
		},
		{
			name: "rangeStepSkipsValidStop",
			text: `qubit[4] q; U(pi, 0, pi) q[-2:3:3]; bit[4] b = measure q;`,
			want: "0010",
		},
		{
			name: "negativeRegisterRange",
			text: `qubit[3] q; let last = q[-2:-1]; U(pi, 0, pi) last; bit[3] b = measure q;`,
			want: "011",
		},
		{
			name: "reverseRegisterRange",
			text: `qubit[3] q; U(pi, 0, pi) q[2]; let last = q[-1:-1:-2]; bit[2] b = measure last;`,
			want: "10",
		},
		{
			name: "leftShiftAngle",
			text: `angle[4] a = 9*(pi/8); bit[4] b = bit[4](a << 2);`,
			want: "0100",
		},
		{
			name: "rightShiftAngle",
			text: `angle[4] a = 9*(pi/8); bit[4] b = bit[4](a >> 2);`,
			want: "0010",
		},
		{
			name: "castBoolToBitRegister",
			text: `bit[1] b = bit[1](true);`,
			want: "1",
		},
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
			want: "0",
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
			want: "0",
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
			want: "1",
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
			want: "01",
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
			want: "10",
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
			want: "11",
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
			want: "10",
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
			want: "101",
		},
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

func TestExecute_options(t *testing.T) {
	type want struct {
		Err   error
		Value any
	}

	cases := []struct {
		name    string
		text    string
		options []executor.Option
		want    want
	}{
		{
			name: "qubit limit",
			text: `qubit[30] q;`,
			options: []executor.Option{
				executor.WithMaxQubits(2),
			},
			want: want{
				Err: executor.ErrTooManyQubits,
			},
		},
		{
			name: "step limit",
			text: `while (true) {}`,
			options: []executor.Option{
				executor.WithMaxSteps(10),
			},
			want: want{
				Err: executor.ErrStepLimit,
			},
		},
		{
			name: "gate repetition limit",
			text: `qubit q; pow(1000) @ U(0,0,0) q;`,
			options: []executor.Option{
				executor.WithMaxSteps(10),
			},
			want: want{
				Err: executor.ErrStepLimit,
			},
		},
		{
			name: "input",
			text: `input int n; int result = n*2;`,
			options: []executor.Option{
				executor.WithInputs(map[string]any{
					"n": int64(3),
				}),
			},
			want: want{
				Value: int64(6),
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, c.options...)
		if !errors.Is(err, c.want.Err) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want.Err)
			continue
		}

		if c.want.Value != nil && !reflect.DeepEqual(result.Variables["result"], c.want.Value) {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables["result"], c.want.Value)
		}
	}
}

func TestExecute_resolved(t *testing.T) {
	type want struct {
		Amplitudes []complex128
		Clbits     map[string][]bool
	}

	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    want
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
			want: want{
				Amplitudes: []complex128{
					1,
					0,
				},
				Clbits: map[string][]bool{
					"m": {
						true,
					},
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
			want: want{
				Amplitudes: []complex128{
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
			want: want{
				Amplitudes: []complex128{
					0,
					1,
					0,
					0,
				},
				Clbits: map[string][]bool{
					"wire": {
						false,
						true,
					},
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

		if got := result.Q.Amplitude(); len(got) != len(c.want.Amplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want.Amplitudes))
		} else {
			for i, v := range c.want.Amplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		for name, expected := range c.want.Clbits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, expected)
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

		before, err := ir.Clone(circuit)
		if err != nil {
			t.Errorf("%s: clone: %v", c.name, err)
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

		if !ir.Equal(circuit, before) {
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
	text := `U(pi,0,pi) $1000000000; U(pi,0,pi) $2; U(pi,0,pi) $1000000000;`
	want := struct {
		HardwareQubits map[int64]q.Qubit
		Amplitudes     []complex128
	}{
		HardwareQubits: map[int64]q.Qubit{
			1000000000: 0,
			2:          1,
		},
		Amplitudes: []complex128{
			0,
			-1i,
			0,
			0,
		},
	}

	circuit, err := compiler.Compile(text)
	if err != nil {
		t.Fatalf("compiler.Compile: %v", err)
	}

	result, err := executor.Execute(circuit, executor.WithMaxQubits(2))
	if err != nil {
		t.Fatalf("executor.Execute: %v", err)
	}

	if !reflect.DeepEqual(result.HardwareQubits, want.HardwareQubits) {
		t.Errorf("got=%v, want=%v", result.HardwareQubits, want.HardwareQubits)
	}

	if got := result.Q.Amplitude(); len(got) != len(want.Amplitudes) {
		t.Errorf("amplitudes length=%d, want=%d", len(got), len(want.Amplitudes))
	} else {
		for i, v := range want.Amplitudes {
			if cmplx.Abs(got[i]-v) > 1e-8 {
				t.Errorf("amplitude[%d]=%v, want=%v", i, got[i], v)
			}
		}
	}
}

func TestExecute_duplicateMeasurementTarget(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "assignment",
			text: `b[{0, 0}] = measure q;`,
		},
		{
			name: "arrow",
			text: `measure q -> b[{1, 1}];`,
		},
		{
			name: "compoundAssignment",
			text: `b[{0, 0}] ^= measure q;`,
		},
		{
			name: "nestedSlice",
			text: `b[0:1][{1, 1}] = measure q;`,
		},
	}

	for _, c := range cases {
		text := `qubit[2] q; U(pi/2, 0, pi) q; bit[2] b; ` + c.text
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, text, err)
			continue
		}

		var calls int
		_, err = executor.Execute(circuit, executor.WithRand(func() float64 {
			calls++
			return 0.5
		}))
		if err == nil || !strings.Contains(err.Error(), "duplicate measurement target") {
			t.Errorf("%s: Execute(%q) error = %v, want duplicate measurement target", c.name, text, err)
		}

		if calls != 0 {
			t.Errorf("%s: Execute(%q) called the random source %d times, want 0", c.name, text, calls)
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
			name: "concatenateRegisterWithItself",
			text: `qubit[2] q; let a = q ++ q[0];`,
			want: "duplicate qubit",
		},
		{
			name: "concatenateOverlappingAliases",
			text: `qubit[3] q; let a = q[0:1]; let b = q[-2:-1]; let c = a ++ b;`,
			want: "duplicate qubit",
		},
		{
			name: "emptyQubitRange",
			text: `qubit[2] q; let a = q[1:0];`,
			want: "empty index set",
		},
		{
			name: "emptyBitRange",
			text: `bit[2] b; b[0:-1:1] = b;`,
			want: "empty index set",
		},
		{
			name: "multipleQubitIndices",
			text: `qubit[3] q; let a = q[0:1, 1];`,
			want: "one register index",
		},
		{
			name: "multipleBitIndices",
			text: `bit[3] b; bit c = b[0:1, 1];`,
			want: "one register index",
		},
		{
			name: "arraySetRead",
			text: `array[int, 3] a = {1, 2, 3}; array[int, 2] b = a[{0, 2}];`,
			want: "set indexing",
		},
		{
			name: "arraySetWrite",
			text: `array[int, 3] a = {1, 2, 3}; a[{2, 0}] = a[{0, 2}];`,
			want: "set indexing",
		},
		{
			name: "scalarQubitIndex",
			text: `qubit q; U(pi, 0, pi) q[0];`,
			want: "cannot index scalar qubit",
		},
		{
			name: "scalarQubitAliasRange",
			text: `qubit[2] q; let a = q[1]; reset a[0:0];`,
			want: "cannot index scalar qubit",
		},
		{
			name: "scalarQubitParameter",
			text: `def f(qubit a) { reset a[0]; } qubit q; f(q);`,
			want: "cannot index scalar qubit",
		},
		{
			name: "rangeStepSkipsInvalidStop",
			text: `qubit[4] q; let a = q[-2:3:4];`,
			want: "out of range",
		},
		{
			name: "emptyRangeWithInvalidStart",
			text: `qubit[4] q; let a = q[4:2];`,
			want: "out of range",
		},
		{
			name: "descendingRangeWithInvalidStop",
			text: `qubit[4] q; let a = q[3:-1:4];`,
			want: "out of range",
		},
		{
			name: "negativeRegisterRangeBeforeStart",
			text: `qubit[2] q; let a = q[-3:-1];`,
			want: "out of range",
		},
		{
			name: "truncateUnsignedToBits",
			text: `bit[8] b = bit[8]((uint[64](1) << 63) | uint[64](5));`,
			want: "width mismatch",
		},
		{
			name: "extendUnsignedToBits",
			text: `bit[65] b = bit[65](uint[64](1) << 63);`,
			want: "width mismatch",
		},
		{
			name: "arrayAssignmentWidthMismatch",
			text: `array[uint[8], 1] a = {3}; array[bit[4], 1] b; b = a;`,
			want: "width mismatch",
		},
		{
			name: "signedToBits",
			text: `int[8] a = -1; bit[4] b = bit[4](a);`,
			want: "width mismatch",
		},
		{
			name: "bitsToUnsigned",
			text: `bit[4] b = "1100"; uint[8] n = uint[8](b);`,
			want: "width mismatch",
		},
		{
			name: "bitsToSigned",
			text: `bit[4] b = "1100"; int[2] n = int[2](b);`,
			want: "width mismatch",
		},
		{
			name: "overlappingQubitArguments",
			text: `def f(qubit[2] a, qubit b) { nop a, b; } qubit[2] q; let last = q[1]; f(q, last);`,
			want: "duplicate qubit",
		},
		{
			name: "measureScalarIntoRegister",
			text: `qubit q; bit[1] b = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "measureRegisterIntoScalar",
			text: `qubit[1] q; bit b; b = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "negativeIndexBeforeStart",
			text: `array[int, 2] a = {1, 2}; int x = a[-3];`,
			want: "out of range",
		},
		{
			name: "castBoolToWideRegister",
			text: `bit[2] b = bit[2](true);`,
			want: "width 1",
		},
		{
			name: "compareDifferentBitWidths",
			text: `bit[2] a; bit[3] b; bool result = a < b;`,
			want: "equal widths",
		},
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
			text: `qubit[1] q; U(0,0,0) q[1];`,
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
			name: "void call in initializer",
			text: `def noop() {} angle[4] a = noop();`,
			want: "void function",
		},
		{
			name: "void call in assignment",
			text: `def noop() { return; } int n = 9; n = noop();`,
			want: "void function",
		},
		{
			name: "void call as argument",
			text: `def noop() {} def f(int n) {} f(noop());`,
			want: "void function",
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
		{
			name: "widerAngleRegister",
			text: `angle[4] a = pi; bit[8] b = bit[8](a);`,
			want: "angle to bit width mismatch",
		},
		{
			name: "narrowerAngleRegister",
			text: `angle[4] a = pi; bit[2] b = bit[2](a);`,
			want: "angle to bit width mismatch",
		},
		{
			name: "implicitAngleWidth",
			text: `angle[1] a = pi; bit b = bit(a);`,
			want: "angle to bit requires an explicit width",
		},
		{
			name: "measurementSizeMismatch",
			text: `
				qubit[3] q;
				bit c;
				measure q -> c;
			`,
			want: "expected scalar bit",
		},
		{
			name: "zeroStepAscending",
			text: `for int i in [0:0:3] { break; }`,
			want: "step must not be zero",
		},
		{
			name: "zeroStepDescending",
			text: `for int i in [3:0:0] { break; }`,
			want: "step must not be zero",
		},
		{
			name: "missingEnd",
			text: `for int i in [0:] { break; }`,
			want: "requires both endpoints",
		},
		{
			name: "missingStart",
			text: `for int i in [:3] { break; }`,
			want: "requires both endpoints",
		},
		{
			name: "unequalRegisters",
			text: `qubit[2] c; qubit[3] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortControl",
			text: `qubit[1] c; qubit[2] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortTarget",
			text: `qubit[2] c; qubit[1] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortNegativeControl",
			text: `qubit[1] c; qubit[2] t; negctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "unequalControls",
			text: `qubit[1] a; qubit[2] b; qubit t; ctrl(2) @ U(pi,0,pi) a,b,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "unequalLegacyRegisters",
			text: `qreg c[1]; qreg t[2]; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortAlias",
			text: `qubit[1] c; qubit[2] t; let a=c; ctrl @ U(pi,0,pi) a,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "concatenatedAlias",
			text: `qubit a; qubit b; let c=a++b; qubit[1] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "customControlledGate",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; cx c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "customTwoQubitGate",
			text: `gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; } qubit[1] a; qubit[2] b; g a,b;`,
			want: "broadcast size mismatch",
		},
		{
			name: "emptyGate",
			text: `gate g a,b {} qubit[1] a; qubit[2] b; g a,b;`,
			want: "broadcast size mismatch",
		},
		{
			name: "functionRegisters",
			text: `def f(qubit[1] c, qubit[2] t) { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; f(c,t);`,
			want: "broadcast size mismatch",
		},
		{
			name: "true & 1",
			text: `true & 1;`,
			want: "unexpected bool and int64",
		},
		{
			name: "1 | true",
			text: `1 | true;`,
			want: "unexpected int64 and bool",
		},
		{
			name: "1 ^ false",
			text: `1 ^ false;`,
			want: "unexpected int64 and bool",
		},
		{
			name: "1.5 & 2",
			text: `1.5 & 2;`,
			want: "unexpected float64 &",
		},
		{
			name: "1 | 2.5",
			text: `1 | 2.5;`,
			want: "unexpected float64 |",
		},
		{
			name: "1.5 ^ 2.5",
			text: `1.5 ^ 2.5;`,
			want: "unexpected float64 ^",
		},
		{
			name: `"10" & "1"`,
			text: `"10" & "1";`,
			want: "operands have different sizes",
		},
		{
			name: `"1" | "10"`,
			text: `"1" | "10";`,
			want: "operands have different sizes",
		},
		{
			name: `"10" ^ "1"`,
			text: `"10" ^ "1";`,
			want: "operands have different sizes",
		},
		{
			name: `true & "1"`,
			text: `true & "1";`,
			want: "unexpected bool and []bool",
		},
		{
			name: `"1" | true`,
			text: `"1" | true;`,
			want: "unexpected []bool and bool",
		},
		{
			name: `"1" ^ 1`,
			text: `"1" ^ 1;`,
			want: "unexpected []bool and int64",
		},
		{
			name: "~1.5",
			text: `~1.5;`,
			want: "unexpected type: float64",
		},
		{
			name: "1.5 << 1",
			text: `1.5 << 1;`,
			want: "shift operand type",
		},
		{
			name: "1 >> 1.5",
			text: `1 >> 1.5;`,
			want: "shift count type",
		},
		{
			name: "1 << true",
			text: `1 << true;`,
			want: "shift count type",
		},
		{
			name: "1 << -1",
			text: `1 << -1;`,
			want: "negative shift count",
		},
		{
			name: "1 >> -1",
			text: `1 >> -1;`,
			want: "negative shift count",
		},
		{
			name: `"10" << -1`,
			text: `"10" << -1;`,
			want: "negative shift count",
		},
		{
			name: "true >> -1",
			text: `true >> -1;`,
			want: "negative shift count",
		},
		{
			name: "1 << int(-1)",
			text: `1 << int(-1);`,
			want: "negative shift count",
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
			want: "unexpected type: executor.register",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Execute after compiling %q: error=%v, want containing %q", c.name, c.text, err, c.want)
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

func TestExecute_variables(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "integerConstant",
			text: "const int a = 42;",
			want: "map[a:42]",
		},
		{
			name: "unsignedProduct",
			text: "const uint N = 3 * 5;",
			want: "map[N:15]",
		},
		{
			name: "floatArithmetic",
			text: "int a = 42; float b = float(a); float c = b + 0.1;",
			want: "map[a:42 b:42 c:42.1]",
		},
		{
			name: "castExpression",
			text: "int a = 42; float b = float(a+0.1);",
			want: "map[a:42 b:42.1]",
		},
		{
			name: "intIdentity",
			text: "int a = int(42);",
			want: "map[a:42]",
		},
		{
			name: "truncateToInt",
			text: "int a = int(42.123);",
			want: "map[a:42]",
		},
		{
			name: "unsignedInteger",
			text: "uint a = uint(42);",
			want: "map[a:42]",
		},
		{
			name: "truncateToUint",
			text: "uint a = uint(42.123);",
			want: "map[a:42]",
		},
		{
			name: "int32Declaration",
			text: "int[32] a = 42;",
			want: "map[a:42]",
		},
		{
			name: "int64Declaration",
			text: "int[64] a = 42;",
			want: "map[a:42]",
		},
		{
			name: "countIterations",
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + 1;
				}
			`,
			want: "map[a:10]",
		},
		{
			name: "sumIndices",
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + i;
				}
			`,
			want: "map[a:45]",
		},
		{
			name: "computedStart",
			text: `
				int a = 0;
				for int i in [(1-1):9] {
					a = a + i;
				}
			`,
			want: "map[a:45]",
		},
		{
			name: "computedEnd",
			text: `
				int R = 10;
				int a = 0;
				for int i in [0:R-1] {
					a = a + i;
				}
			`,
			want: "map[R:10 a:45]",
		},
		{
			name: "forBreak",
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
		{
			name: "forContinue",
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
		{
			name: "whileCondition",
			text: `
				int a = 0;
				while (a < 10) {
					a = a + 1;
				}
			`,
			want: "map[a:10]",
		},
		{
			name: "whileBreak",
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
			name: "whileContinue",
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
			name: "nestedBreak",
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
			name: "nestedContinue",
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
		{
			name: "switchReadsRegisterBeforeCase",
			text: `
				array[bit[1], 1] b = {"0"};
				def change(mutable array[bit[1], 1] a) -> int { a[0] = "1"; return 1; }
				int result = 0;
				switch (b[0]) {
					case change(b) { result = 1; }
					default { result = 2; }
				}
			`,
			want: "map[b:[[true]] result:2]",
		},
		{
			name: "voidCallStatement",
			text: `
				array[int, 1] result;
				def update(mutable array[int, 1] a) { a[0] = 1; }
				update(result);
			`,
			want: "map[result:[1]]",
		},
		{
			name: "matchingCase",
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
			name: "defaultCase",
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
			name: "multipleCases",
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
			name: "emptySwitch",
			text: `
				int a = 20;
				int b = 0;
				switch (a) { }
			`,
			want: "map[a:20 b:0]",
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
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if fmt.Sprintf("%v", result.Variables) != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables, c.want)
		}
	}
}

func TestExecute_gateCallStatement(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "pauliX",
			text: "qubit q; U(pi, 0, pi) q; gphase(-pi/2);",
			want: []string{
				"[1] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "hadamard",
			text: `qubit q; U(pi/2, 0, pi) q; gphase(-pi/4);`,
			want: []string{
				"[0] ( 0.7071 0.0000i): 0.5000",
				"[1] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "globalPhase",
			text: `qubit q; gphase(-π/2);`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			name: "entangledPair",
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
			name: "inversePair",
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
			name: "squaredGate",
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
			name: "fractionalPower",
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
			name: "cubedGate",
			text: `qubit[2] q; pow(3) @ U(pi/2, 0, pi) q[0]; gphase(-3*pi/4);`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[10] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "customHadamard",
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
			name: "customPauliGates",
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
			name: "nestedGates",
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
			name: "parameterizedGate",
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
			name: "broadcastParameterizedGate",
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; gphase(-p0/2); }
				qubit[2] q;
				u(pi, 0, pi) q;
			`,
			want: []string{
				"[11] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "positiveControl",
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
			name: "chainedControls",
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
			name: "doubleControl",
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
			name: "negativeControl",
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
			name: "inverseWithConstants",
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
			name: "powerWithConstant",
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
			name: "inversePower",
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
			name: "inverseSquareRoot",
			text: `qubit q; inv @ pow(0.5) @ U(0.3, 1.1, 2.7) q; gphase(0.3/4);`,
			want: []string{
				"[0] ( 0.9958 0.0040i): 0.9915",
				"[1] ( 0.0905-0.0164i): 0.0085",
			},
		},
		{
			name: "squareRootInverse",
			text: `qubit q; pow(0.5) @ inv @ U(0.3, 1.1, 2.7) q; gphase(0.3/4);`,
			want: []string{
				"[0] ( 0.9958 0.0040i): 0.9915",
				"[1] ( 0.0905-0.0164i): 0.0085",
			},
		},
		{
			name: "mixedControls",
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
			name: "squaredRotation",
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
			name: "successiveRotations",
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
			name: "inverseControlled",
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
			name: "controlledInverse",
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
			name: "controlledPower",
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
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		states := q.Trunc(result.Q.State(), epsilon.AbsTol*epsilon.AbsTol)
		if got := len(states); got != len(c.want) {
			t.Errorf("%s: %s: got %d states, want %d", c.name, c.text, got, len(c.want))
			continue
		}

		for i, s := range states {
			if s.String() == c.want[i] {
				continue
			}

			t.Errorf("%s: got=%v, want=%v", c.name, s.String(), c.want[i])
		}
	}
}

func TestExecute_forStatementStep(t *testing.T) {
	type want struct {
		Count  int64
		Result int64
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "positive step",
			text: `for int i in [0:2:6] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  4,
				Result: 246,
			},
		},
		{
			name: "negative step",
			text: `for int i in [6:-2:0] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  4,
				Result: 6420,
			},
		},
		{
			name: "positive step past end",
			text: `for int i in [1:3:8] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 147,
			},
		},
		{
			name: "negative step past end",
			text: `for int i in [5:-2:0] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 531,
			},
		},
		{
			name: "equal bounds positive step",
			text: `for int i in [3:2:3] { count = count + 1; result = i; }`,
			want: want{
				Count:  1,
				Result: 3,
			},
		},
		{
			name: "equal bounds negative step",
			text: `for int i in [3:-2:3] { count = count + 1; result = i; }`,
			want: want{
				Count:  1,
				Result: 3,
			},
		},
		{
			name: "empty positive range",
			text: `for int i in [3:2:0] { count = count + 1; result = i; }`,
			want: want{
				Count:  0,
				Result: 0,
			},
		},
		{
			name: "empty negative range",
			text: `for int i in [0:-2:3] { count = count + 1; result = i; }`,
			want: want{
				Count:  0,
				Result: 0,
			},
		},
		{
			name: "step expression",
			text: `const int stride = 2; for int i in [1:stride:5] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 135,
			},
		},
		{
			name: "break",
			text: `for int i in [6:-2:0] { count = count + 1; result = result * 10 + i; if (i == 4) { break; } }`,
			want: want{
				Count:  2,
				Result: 64,
			},
		},
		{
			name: "continue",
			text: `for int i in [0:2:6] { if (i == 2) { continue; } count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 46,
			},
		},
		{
			name: "maximum integer default step",
			text: `for int i in [9223372036854775807:9223372036854775807] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MaxInt64,
			},
		},
		{
			name: "minimum integer negative step",
			text: `for int i in [(-9223372036854775807-1):-1:(-9223372036854775807-1)] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MinInt64,
			},
		},
		{
			name: "positive step overflow",
			text: `for int i in [9223372036854775806:2:9223372036854775807] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MaxInt64 - 1,
			},
		},
		{
			name: "negative step overflow",
			text: `for int i in [-9223372036854775807:-2:(-9223372036854775807-1)] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MinInt64 + 1,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`int count = 0; int result = 0; ` + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := result.Variables["count"]; got != c.want.Count {
			t.Errorf("%s: count=%v, want=%v", c.name, got, c.want.Count)
		}

		if got := result.Variables["result"]; got != c.want.Result {
			t.Errorf("%s: result=%v, want=%v", c.name, got, c.want.Result)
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
		circuit, err := compiler.Compile(`int n = 0; ` + c.body + ` n = n + 10;`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Variables["n"]; got != c.want {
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
			body: `if (true) { return 1; state[0] = 1; }`,
		},
		{
			name: "else",
			body: `if (false) {} else { return 1; state[0] = 1; }`,
		},
		{
			name: "nested scope",
			body: `{ { return 1; } state[0] = 1; }`,
		},
		{
			name: "for",
			body: `for int i in [0:2] { return 1; state[0] = 1; }`,
		},
		{
			name: "while",
			body: `while (true) { return 1; state[0] = 1; break; }`,
		},
		{
			name: "switch case",
			body: `switch (1) { case 1 { return 1; state[0] = 1; } }`,
		},
		{
			name: "switch default",
			body: `switch (1) { default { return 1; state[0] = 1; } }`,
		},
		{
			name: "function call",
			body: `return g(state);`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
				array[int, 1] state;
				def g(mutable array[int, 1] state) -> int { return 1; state[0] = 1; }
				qubit q;
				def f(qubit arg, mutable array[int, 1] state) -> int { ` + c.body + ` U(pi, 0, pi) arg; return 2; }
				int result = f(q, state);
				int touched = state[0];
				int after = 3;
		`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; got != int64(1) {
			t.Errorf("%s: result=%v, want 1", c.name, got)
		}

		if got := result.Variables["touched"]; got != int64(0) {
			t.Errorf("%s: executed statements after return: touched=%v", c.name, got)
		}

		if got := result.Variables["after"]; got != int64(3) {
			t.Errorf("%s: caller did not continue: after=%v", c.name, got)
		}

		if got := result.Q.Probability()[0]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: executed gate after return: P(0)=%v", c.name, got)
		}
	}
}

func TestExecute_localBindings(t *testing.T) {
	type want struct {
		Variables     string
		Probabilities []float64
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "loop variable",
			text: `int i=100; int sum=0; for int i in [0:2] { sum=sum+i; }`,
			want: want{
				Variables: "map[i:100 sum:3]",
			},
		},
		{
			name: "nested loop variables",
			text: `int i=100; int sum=0; for int i in [0:1] { for int i in [0:1] { sum=sum+i; } sum=sum+i; }`,
			want: want{
				Variables: "map[i:100 sum:3]",
			},
		},
		{
			name: "gate parameter",
			text: `float theta=0.0; gate g(theta) a { U(theta,0,0) a; } qubit q; g(pi) q;`,
			want: want{
				Variables: "map[theta:0]",
				Probabilities: []float64{
					0,
					1,
				},
			},
		},
		{
			name: "nested gate parameters",
			text: `float theta=0.0;
				gate inner(theta) a { U(theta,0,0) a; }
				gate outer(theta) a { inner(2*theta) a; U(theta,0,0) a; }
				qubit q; outer(pi/2) q;`,
			want: want{
				Variables: "map[theta:0]",
				Probabilities: []float64{
					0.5,
					0.5,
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
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := fmt.Sprint(result.Variables); got != c.want.Variables {
			t.Errorf("%s: got=%s, want=%s", c.name, got, c.want.Variables)
		}

		if got := result.Q.Probability(); len(c.want.Probabilities) > 0 && !slices.EqualFunc(got, c.want.Probabilities, func(a, b float64) bool {
			return math.Abs(a-b) <= 1e-8
		}) {
			t.Errorf("%s: probabilities=%v, want=%v", c.name, got, c.want.Probabilities)
		}
	}
}

func TestExecute_endInInclude(t *testing.T) {
	cases := []struct {
		name string
		code string
		want int64
	}{
		{
			name: "endInFile",
			code: "end;",
			want: 0,
		},
		{
			name: "normalInclude",
			code: "int inside=1;",
			want: 1,
		},
		{
			name: "endInFunction",
			code: "def stop() -> int { end; } int inside=stop();",
			want: 0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "included.qasm")
			if err := os.WriteFile(path, []byte(c.code), 0600); err != nil {
				t.Fatalf("os.WriteFile: %v", err)
			}

			circuit, err := compiler.Compile(fmt.Sprintf(`int touched=0; include %q; touched=1;`, path))
			if err != nil {
				t.Fatalf("compile: %v", err)
			}

			result, err := executor.Execute(circuit)
			if err != nil {
				t.Fatalf("%s: %v", c.code, err)
			}

			if got := result.Variables["touched"]; got != c.want {
				t.Errorf("%s: touched=%v, want=%v", c.code, got, c.want)
			}
		})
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
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Probability()[c.want]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: P(%b)=%v, want 1; probabilities=%v", c.name, c.want, got, result.Q.Probability())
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
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := fmt.Sprint(result.Clbits); got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_bitwiseDoesNotMutateOperands(t *testing.T) {
	cases := []struct {
		name string
		expr string
	}{
		{
			name: "a & b",
			expr: `a & b`,
		},
		{
			name: "a | b",
			expr: `a | b`,
		},
		{
			name: "a ^ b",
			expr: `a ^ b`,
		},
		{
			name: "~a",
			expr: `~a`,
		},
		{
			name: "a << 0",
			expr: `a << 0`,
		},
		{
			name: "a << 1",
			expr: `a << 1`,
		},
		{
			name: "a >> 1",
			expr: `a >> 1`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`bit[4] a = "1010"; bit[4] b = "1100"; bit[4] c = ` + c.expr + `; c[0] = false;`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(result.Clbits["a"], []bool{
			true,
			false,
			true,
			false,
		}) {
			t.Errorf("%s: operands changed: %v", c.name, result.Clbits)
		}

		if !reflect.DeepEqual(result.Clbits["b"], []bool{
			true,
			true,
			false,
			false,
		}) {
			t.Errorf("%s: operands changed: %v", c.name, result.Clbits)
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
			text: `reg[stop()];`,
		},
		{
			name: "index range",
			text: `reg[0:stop()];`,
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
			text: `reset reg[stop()];`,
		},
		{
			name: "measurement operand",
			text: `measure reg[stop()];`,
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
				int touched=0; qubit[1] reg; let q = reg[0];
				def stop() -> int { end; }
				def touch(qubit arg) -> int { U(pi,0,pi) arg; return 1; }
			` + c.text + ` touched=1; U(pi,0,pi) q;`

		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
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

func TestExecute_floatExpression(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "1 + 3",
			text: "1 + 3;",
			want: "4",
		},
		{
			name: "1.1 + 3",
			text: "1.1 + 3;",
			want: "4.1",
		},
		{
			name: "1.0 - 3",
			text: "1.0 - 3;",
			want: "-2",
		},
		{
			name: "1 - 3.1",
			text: "1 - 3.1;",
			want: "-2.1",
		},
		{
			name: "1.3 - 3.1",
			text: "1.3 - 3.1;",
			want: "-1.8",
		},
		{
			name: "int(1.5)+int(2.5)",
			text: "int(1.5)+int(2.5);",
			want: "3",
		},
		{
			name: "int(1.5)-int(2.5)",
			text: "int(1.5)-int(2.5);",
			want: "-1",
		},
		{
			name: "int(2.5)+1",
			text: "int(2.5)+1;",
			want: "3",
		},
		{
			name: "int(2.5)+1.5",
			text: "int(2.5)+1.5;",
			want: "3.5",
		},
		{
			name: "1+int(2.5)",
			text: "1+int(2.5);",
			want: "3",
		},
		{
			name: "1.5+int(2.5)",
			text: "1.5+int(2.5);",
			want: "3.5",
		},
		{
			name: "int(2.5)-1",
			text: "int(2.5)-1;",
			want: "1",
		},
		{
			name: "int(2.5)-1.5",
			text: "int(2.5)-1.5;",
			want: "0.5",
		},
		{
			name: "1-int(2.5)",
			text: "1-int(2.5);",
			want: "-1",
		},
		{
			name: "1.5-int(2.5)",
			text: "1.5-int(2.5);",
			want: "-0.5",
		},
		{
			name: "1 * 3",
			text: "1 * 3;",
			want: "3",
		},
		{
			name: "1.0 * 3",
			text: "1.0 * 3;",
			want: "3",
		},
		{
			name: "2 * 3.1",
			text: "2 * 3.1;",
			want: "6.2",
		},
		{
			name: "2.5 * 3.1",
			text: "2.5 * 3.1;",
			want: "7.75",
		},
		{
			name: "4 / 2",
			text: "4 / 2;",
			want: "2",
		},
		{
			name: "10 % 3",
			text: "10 % 3;",
			want: "1",
		},
		{
			name: "int(1) * int(3)",
			text: "int(1) * int(3);",
			want: "3",
		},
		{
			name: "int(9) / int(3)",
			text: "int(9) / int(3);",
			want: "3",
		},
		{
			name: "int(9) % int(3)",
			text: "int(9) % int(3);",
			want: "0",
		},
		{
			name: "int(1) * 3",
			text: "int(1) * 3;",
			want: "3",
		},
		{
			name: "int(9) / 3",
			text: "int(9) / 3;",
			want: "3",
		},
		{
			name: "int(9) % 3",
			text: "int(9) % 3;",
			want: "0",
		},
		{
			name: "int(1) * 3.0",
			text: "int(1) * 3.0;",
			want: "3",
		},
		{
			name: "int(9) / 3.0",
			text: "int(9) / 3.0;",
			want: "3",
		},
		{
			name: "9 % int(3)",
			text: "9 % int(3);",
			want: "0",
		},
		{
			name: "1 * int(3)",
			text: "1 * int(3);",
			want: "3",
		},
		{
			name: "9 / int(3)",
			text: "9 / int(3);",
			want: "3",
		},
		{
			name: "1.0 * int(3)",
			text: "1.0 * int(3);",
			want: "3",
		},
		{
			name: "9.0 / int(3)",
			text: "9.0 / int(3);",
			want: "3",
		},
		{
			name: "(1 + 3) * 4",
			text: "(1 + 3) * 4;",
			want: "16",
		},
		{
			name: "sin(1.0)",
			text: "sin(1.0);",
			want: "0.8414709848078965",
		},
		{
			name: "cos(1.0)",
			text: "cos(1.0);",
			want: "0.5403023058681398",
		},
		{
			name: "tan(1.0)",
			text: "tan(1.0);",
			want: "1.557407724654902",
		},
		{
			name: "arcsin(0.5)",
			text: "arcsin(0.5);",
			want: "0.5235987755982989",
		},
		{
			name: "arccos(0.5)",
			text: "arccos(0.5);",
			want: "1.0471975511965976",
		},
		{
			name: "arctan(1.0)",
			text: "arctan(1.0);",
			want: "0.7853981633974483",
		},
		{
			name: "ceiling(1.1)",
			text: "ceiling(1.1);",
			want: "2",
		},
		{
			name: "floor(1.1)",
			text: "floor(1.1);",
			want: "1",
		},
		{
			name: "sqrt(2.0)",
			text: "sqrt(2.0);",
			want: "1.4142135623730951",
		},
		{
			name: "exp(1.0)",
			text: "exp(1.0);",
			want: "2.718281828459045",
		},
		{
			name: "log(2.0)",
			text: "log(2.0);",
			want: "0.6931471805599453",
		},
		{
			name: "mod(angle, int)",
			text: "mod(angle[4](pi), 2);",
			want: "1.1415926535897931",
		},
		{
			name: "mod(int, angle)",
			text: "mod(4, angle[4](pi));",
			want: "0.8584073464102069",
		},
		{
			name: "mod(angle, angle)",
			text: "mod(angle[4](pi), angle[4](pi));",
			want: "0",
		},
		{
			name: "mod(10.0, 3.0)",
			text: "mod(10.0, 3.0);",
			want: "1",
		},
		{
			name: "sin(0)",
			text: "sin(0);",
			want: "0",
		},
		{
			name: "cos(0)",
			text: "cos(0);",
			want: "1",
		},
		{
			name: "tan(0)",
			text: "tan(0);",
			want: "0",
		},
		{
			name: "arcsin(0)",
			text: "arcsin(0);",
			want: "0",
		},
		{
			name: "arccos(1)",
			text: "arccos(1);",
			want: "0",
		},
		{
			name: "arctan(0)",
			text: "arctan(0);",
			want: "0",
		},
		{
			name: "ceiling(1)",
			text: "ceiling(1);",
			want: "1",
		},
		{
			name: "floor(1)",
			text: "floor(1);",
			want: "1",
		},
		{
			name: "sqrt(4)",
			text: "sqrt(4);",
			want: "2",
		},
		{
			name: "exp(0)",
			text: "exp(0);",
			want: "1",
		},
		{
			name: "log(1)",
			text: "log(1);",
			want: "0",
		},
		{
			name: "mod(5,2)",
			text: "mod(5,2);",
			want: "1",
		},
		{
			name: "sqrt(uint(4))",
			text: "sqrt(uint(4));",
			want: "2",
		},
		{
			name: "2**3",
			text: "2**3;",
			want: "8",
		},
		{
			name: "2**0.5",
			text: "2**0.5;",
			want: "1.4142135623730951",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile("float result = " + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; fmt.Sprint(got) != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_scalarExpression(t *testing.T) {
	cases := []struct {
		name string
		text string
		want any
	}{
		{
			name: "equalBitAndIntegerWidths",
			text: `bit[4] b = "1100"; uint[4] n = uint[4](b); uint result = n;`,
			want: uint(12),
		},
		{
			name: "returnWidthBeforeLocalShadow",
			text: `const uint w = 4; def f() -> uint[w] { const uint w = 1; return uint[4](13); } uint result = f();`,
			want: uint(13),
		},
		{
			name: "widerSignedSum",
			text: `uint[8] a = 2; int[32] b = -1; int result = a + b;`,
			want: int64(1),
		},
		{
			name: "widerSignedComparison",
			text: `uint[8] a = 2; int[32] b = -1; bool result = b < a;`,
			want: true,
		},
		{
			name: "equalWidthsPromoteToUnsigned",
			text: `uint[8] a = 2; int[8] b = -1; bool result = a < b;`,
			want: true,
		},
		{
			name: "unsignedCompoundAssignment",
			text: `uint[4] a = 2; a += -1; uint result = a;`,
			want: uint(1),
		},
		{
			name: "unsignedPowerWithMask",
			text: `uint[32] a = 2; uint[32] b = 3; uint[32] mask = 15; uint result = (a ** b) & mask;`,
			want: uint(8),
		},
		{
			name: "negativeArrayIndex",
			text: `array[int, 3] a = {1, 2, 3}; int result = a[-3] + a[-1];`,
			want: int64(4),
		},
		{
			name: "negativeArrayWrite",
			text: `array[int, 2, 2] a = {{1, 2}, {3, 4}}; a[-1, -2] = 7; int result = a[1, 0];`,
			want: int64(7),
		},
		{
			name: "negativeRangeEndpoints",
			text: `array[int, 3] a = {1, 2, 3}; array[int, 2] b = a[-1:-1:-2]; int result = 10*b[0] + b[1];`,
			want: int64(32),
		},
		{
			name: "compareBitRegisters",
			text: `bit[3] a = "011"; bit[3] b = "100"; bool result = a < b && b > a && a <= a && b >= b;`,
			want: true,
		},
		{
			name: "disjointQubitArguments",
			text: `def f(qubit a, qubit b) -> int { return 1; } qubit[2] q; int result = f(q[0], q[1]);`,
			want: int64(1),
		},
		{
			name: "false || false",
			text: "bool result = false || false;",
			want: false,
		},
		{
			name: "true || false",
			text: "bool result = true || false;",
			want: true,
		},
		{
			name: "false || true",
			text: "bool result = false || true;",
			want: true,
		},
		{
			name: "true || true",
			text: "bool result = true || true;",
			want: true,
		},
		{
			name: "false && false",
			text: "bool result = false && false;",
			want: false,
		},
		{
			name: "true && false",
			text: "bool result = true && false;",
			want: false,
		},
		{
			name: "false && true",
			text: "bool result = false && true;",
			want: false,
		},
		{
			name: "true && true",
			text: "bool result = true && true;",
			want: true,
		},
		{
			name: "10 & 12",
			text: "int result = 10 & 12;",
			want: int64(8),
		},
		{
			name: "10 | 12",
			text: "int result = 10 | 12;",
			want: int64(14),
		},
		{
			name: "10 ^ 12",
			text: "int result = 10 ^ 12;",
			want: int64(6),
		},
		{
			name: "11 << 2",
			text: "int result = 11 << 2;",
			want: int64(44),
		},
		{
			name: "11 >> 1",
			text: "int result = 11 >> 1;",
			want: int64(5),
		},
		{
			name: "11 >> 1 << 1",
			text: "int result = 11 >> 1 << 1;",
			want: int64(10),
		},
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

func TestExecute_classicalBitOperators(t *testing.T) {
	cases := []struct {
		name string
		op   string
		a    bool
		b    bool
		want bool
	}{
		{
			name: "false & false",
			op:   "&",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false & true",
			op:   "&",
			a:    false,
			b:    true,
			want: false,
		},
		{
			name: "true & false",
			op:   "&",
			a:    true,
			b:    false,
			want: false,
		},
		{
			name: "true & true",
			op:   "&",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "false | false",
			op:   "|",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false | true",
			op:   "|",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true | false",
			op:   "|",
			a:    true,
			b:    false,
			want: true,
		},
		{
			name: "true | true",
			op:   "|",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "false ^ false",
			op:   "^",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false ^ true",
			op:   "^",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true ^ false",
			op:   "^",
			a:    true,
			b:    false,
			want: true,
		},
		{
			name: "true ^ true",
			op:   "^",
			a:    true,
			b:    true,
			want: false,
		},
	}

	for _, c := range cases {
		texts := []string{
			fmt.Sprintf(`bit a = %t; bit b = %t; bit s = a %s b; bool result = s;`, c.a, c.b, c.op),
			fmt.Sprintf(`bit[2] m; m[0] = %t; m[1] = %t; bit s = m[0] %s m[1]; bool result = s;`, c.a, c.b, c.op),
		}

		for _, text := range texts {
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

			if got := result.Variables["result"]; got != c.want {
				t.Errorf("%s: %s: got=%v (%T), want=%v", c.name, text, got, got, c.want)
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
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		// Bind the final expression to a typed variable so its value is observable.
		if len(circuit.Ops) == 0 {
			t.Errorf("%s: missing expression", c.name)
			continue
		}

		last := len(circuit.Ops) - 1
		expr, ok := circuit.Ops[last].(*ir.ExpressionStatement)
		if !ok {
			t.Errorf("%s: expected final expression, got %T", c.name, circuit.Ops[last])
			continue
		}

		circuit.Ops[last] = &ir.Declaration{
			Name:  "__test_expression_result",
			Type:  c.typ,
			Value: expr.Expression,
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		got := result.Variables["__test_expression_result"]
		if c.typ.Kind == "bit" {
			got = result.Clbits["__test_expression_result"]
		}

		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v (%T), want=%v (%T)", c.name, got, got, c.want, c.want)
		}
	}
}

func TestExecute_nopAndUnaryPlus(t *testing.T) {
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
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
        include "stdgates.inc";
        gate flip(a) q { nop; nop q, q; rx(+a) q; }
        qubit[+2] q; qubit[0] empty;
        let a = q[0:1];
        nop; nop a, q[0], empty; nop $7, $7;
        x q[0]; ctrl @ flip(+pi) q[0], q[1];
        nop q, $7;
    `)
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
	type want struct {
		Variables map[string]any
		Bits      []bool
	}

	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		want    want
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			want: want{
				Variables: map[string]any{
					"calls": int64(1),
					"n":     int64(-3),
					"u":     uint(5),
					"f":     -1.5,
				},
				Bits: []bool{true, false, false, false},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
        array[int, 1] counter;
        def next(mutable array[int, 1] a) -> int { a[0] += 1; return -3; }
        int n = +next(counter);
        int calls = counter[0];
        uint[8] u = +uint[8](5);
        float f = +(-1.5);
        angle[4] a = pi;
        bit[4] b = bit[4](+a);
        qubit[+uint[4](bit[4](+a))] q;
    `)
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

		for name, expected := range c.want.Variables {
			if !reflect.DeepEqual(result.Variables[name], expected) {
				t.Errorf("%s: %s=%v, want=%v", c.name, name, result.Variables[name], expected)
			}
		}

		if !reflect.DeepEqual(result.Clbits["b"], c.want.Bits) {
			t.Errorf("%s: bits=%v, want=%v", c.name, result.Clbits["b"], c.want.Bits)
		}
	}
}
