package executor_test

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"reflect"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
)

func ExampleSession() {
	var compiled compiler.Session
	circuit, err := compiled.Compile(`int n = 1;`)
	if err != nil {
		fmt.Println(err)
		return
	}

	circuit2, err := compiled.Compile(`n += 2;`)
	if err != nil {
		fmt.Println(err)
		return
	}

	session := executor.NewSession()
	if _, err := session.Execute(circuit); err != nil {
		fmt.Println(err)
		return
	}

	result, err := session.Execute(circuit2)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Variables["n"])

	// Output:
	// 3
}

func TestSession(t *testing.T) {
	type want struct {
		Variables map[string]any
		Clbits    map[string][]bool
	}

	cases := []struct {
		name  string
		texts []string
		want  want
	}{
		{
			name: "global state and definitions",
			texts: []string{
				`include "stdgates.inc"; int n = 1; qubit[2] q; h q[0];`,
				`gate bell a,b { cx a,b; } bell q[0],q[1]; bit[2] b = measure q;`,
				`def add(int x) -> int { n += x; return n; } int result = add(2);`,
				`result = add(3);`,
			},
			want: want{
				Variables: map[string]any{
					"n":      int64(6),
					"result": int64(6),
				},
				Clbits: map[string][]bool{
					"b": {
						false,
						false,
					},
				},
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(executor.WithRand(func() float64 { return 0.4 }))

		for _, text := range c.texts {
			circuit, err := compiled.Compile(text)
			if err != nil {
				t.Fatalf("%s: compile %q: %v", c.name, text, err)
			}

			fragment, err := session.Execute(circuit)
			if err != nil {
				t.Fatalf("%s: execute %q: %v", c.name, text, err)
			}

			compiled.Retain(fragment.Names)
		}

		result := session.Result()
		if got := result.Variables; !reflect.DeepEqual(got, c.want.Variables) {
			t.Errorf("%s: variables=%v, want=%v", c.name, got, c.want.Variables)
		}

		if got := result.Clbits; !reflect.DeepEqual(got, c.want.Clbits) {
			t.Errorf("%s: clbits=%v, want=%v", c.name, got, c.want.Clbits)
		}
	}
}

func TestSession_snapshot(t *testing.T) {
	type want struct {
		Variables  map[string]any
		Amplitudes []complex128
	}

	cases := []struct {
		name   string
		first  string
		second string
		want   want
	}{
		{
			name:   "earlier result survives later execution",
			first:  `include "stdgates.inc"; int n=1; qubit[2] q; h q[0];`,
			second: `cx q[0],q[1]; bit[2] b = measure q; n=2;`,
			want: want{
				Variables: map[string]any{
					"n": int64(1),
				},
				Amplitudes: []complex128{
					complex(1/math.Sqrt2, 0),
					0,
					complex(1/math.Sqrt2, 0),
					0,
				},
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(executor.WithRand(func() float64 { return 0.4 }))

		setup, err := compiled.Compile(c.first)
		if err != nil {
			t.Fatalf("%s: compile first: %v", c.name, err)
		}

		first, err := session.Execute(setup)
		if err != nil {
			t.Fatal(err)
		}

		compiled.Retain(first.Names)
		next, err := compiled.Compile(c.second)
		if err != nil {
			t.Fatalf("%s: compile second: %v", c.name, err)
		}

		if _, err := session.Execute(next); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := first.Q.Amplitude(); len(got) != len(c.want.Amplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want.Amplitudes))
		} else {
			for i, v := range c.want.Amplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		if got := first.Variables; !reflect.DeepEqual(got, c.want.Variables) {
			t.Errorf("%s: variables=%v, want=%v", c.name, got, c.want.Variables)
		}
	}
}

func TestSession_invalidFragment(t *testing.T) {
	type want struct {
		Variables           map[string]any
		Clbits              map[string][]bool
		Amplitudes          []complex128
		RecoveredVariables  map[string]any
		RecoveredClbits     map[string][]bool
		RecoveredAmplitudes []complex128
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "function side effects",
			text: `f(a); int fail = 1/0;`,
			want: want{
				Variables: map[string]any{
					"a": []any{int64(1), int64(2)},
					"n": int64(1),
				},
				Clbits:     map[string][]bool{"b": {true, false}},
				Amplitudes: []complex128{1, 0},
				RecoveredVariables: map[string]any{
					"a": []any{int64(2), int64(2)},
					"n": int64(2),
				},
				RecoveredClbits:     map[string][]bool{"b": {false, false}},
				RecoveredAmplitudes: []complex128{1, 0, 0, 0},
			},
		},
		{
			name: "qubit limit",
			text: `let alias = q; qubit[3] tooMany;`,
			want: want{
				Variables: map[string]any{
					"a": []any{int64(1), int64(2)},
					"n": int64(1),
				},
				Clbits:     map[string][]bool{"b": {true, false}},
				Amplitudes: []complex128{1, 0},
				RecoveredVariables: map[string]any{
					"a": []any{int64(2), int64(2)},
					"n": int64(2),
				},
				RecoveredClbits:     map[string][]bool{"b": {false, false}},
				RecoveredAmplitudes: []complex128{1, 0, 0, 0},
			},
		},
		{
			name: "gate and register declarations",
			text: `gate temporary a { x a; } qubit temporaryQ; int fail = 1/0;`,
			want: want{
				Variables: map[string]any{
					"a": []any{int64(1), int64(2)},
					"n": int64(1),
				},
				Clbits:     map[string][]bool{"b": {true, false}},
				Amplitudes: []complex128{1, 0},
				RecoveredVariables: map[string]any{
					"a": []any{int64(2), int64(2)},
					"n": int64(2),
				},
				RecoveredClbits:     map[string][]bool{"b": {false, false}},
				RecoveredAmplitudes: []complex128{1, 0, 0, 0},
			},
		},
		{
			name: "function declaration",
			text: `def temporary() -> int { return 1; } n = 1/0;`,
			want: want{
				Variables: map[string]any{
					"a": []any{int64(1), int64(2)},
					"n": int64(1),
				},
				Clbits:     map[string][]bool{"b": {true, false}},
				Amplitudes: []complex128{1, 0},
				RecoveredVariables: map[string]any{
					"a": []any{int64(2), int64(2)},
					"n": int64(2),
				},
				RecoveredClbits:     map[string][]bool{"b": {false, false}},
				RecoveredAmplitudes: []complex128{1, 0, 0, 0},
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(executor.WithMaxQubits(3))

		setup, err := compiled.Compile(`
   include "stdgates.inc"; qubit q; bit[2] b = "10";
   array[int,2] a = {1,2}; int n = 1;
   def f(mutable array[int,2] data) { data[0] += 1; b[0] = false; n += 1; x q; }
  `)
		if err != nil {
			t.Fatalf("%s: compile setup: %v", c.name, err)
		}

		initial, err := session.Execute(setup)
		if err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}

		compiled.Retain(initial.Names)
		next := compiled
		invalid, err := next.Compile(c.text)
		if err != nil {
			t.Fatalf("%s: compile invalid fragment: %v", c.name, err)
		}

		if _, err := session.Execute(invalid); err == nil {
			t.Errorf("%s: expected error", c.name)
		}

		result := session.Result()
		if got := result.Q.NumQubits(); got != 1 {
			t.Errorf("%s: qubits=%d, want=1", c.name, got)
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

		if got := result.Variables; !reflect.DeepEqual(got, c.want.Variables) {
			t.Errorf("%s: variables=%v, want=%v", c.name, got, c.want.Variables)
		}

		if got := result.Clbits; !reflect.DeepEqual(got, c.want.Clbits) {
			t.Errorf("%s: clbits=%v, want=%v", c.name, got, c.want.Clbits)
		}

		recovery, err := compiled.Compile(`
   let alias = q; gate temporary a { x a; } qubit temporaryQ;
   def temporaryFunction() -> int { return 1; } f(a); temporary alias;
  `)
		if err != nil {
			t.Fatalf("%s: compile recovery: %v", c.name, err)
		}

		if _, err := session.Execute(recovery); err != nil {
			t.Errorf("%s: recovery failed: %v", c.name, err)
			continue
		}

		recovered := session.Result()
		if got := recovered.Q.Amplitude(); len(got) != len(c.want.RecoveredAmplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want.RecoveredAmplitudes))
		} else {
			for i, v := range c.want.RecoveredAmplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		if got := recovered.Variables; !reflect.DeepEqual(got, c.want.RecoveredVariables) {
			t.Errorf("%s: recovered variables=%v, want=%v", c.name, got, c.want.RecoveredVariables)
		}

		if got := recovered.Clbits; !reflect.DeepEqual(got, c.want.RecoveredClbits) {
			t.Errorf("%s: recovered clbits=%v, want=%v", c.name, got, c.want.RecoveredClbits)
		}
	}
}

func TestSession_invalidLimits(t *testing.T) {
	cases := []struct {
		name    string
		texts   []string
		options []executor.Option
		want    error
	}{
		{
			name: "cumulative qubit limit",
			texts: []string{
				`qubit a;`,
				`qubit b;`,
			},
			options: []executor.Option{
				executor.WithMaxQubits(1),
			},
			want: executor.ErrTooManyQubits,
		},
		{
			name: "cumulative step limit",
			texts: []string{
				`1;`,
				`1;`,
				`1;`,
			},
			options: []executor.Option{
				executor.WithMaxSteps(2),
			},
			want: executor.ErrStepLimit,
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(c.options...)

		for i, text := range c.texts {
			circuit, err := compiled.Compile(text)
			if err != nil {
				t.Fatalf("%s: compile %q: %v", c.name, text, err)
			}

			result, err := session.Execute(circuit)
			if i < len(c.texts)-1 {
				if err != nil {
					t.Fatalf("%s: setup: %v", c.name, err)
				}

				compiled.Retain(result.Names)
				continue
			}

			if !errors.Is(err, c.want) {
				t.Errorf("%s: got=%v, want=%v", c.name, err, c.want)
			}
		}
	}
}

func TestSession_invalidCircuit(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name:    "nil circuit",
			circuit: nil,
			want:    "nil circuit",
		},
		{
			name: "resolved quantum wires",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
			},
			want: "sessions require structured circuits",
		},
		{
			name: "resolved classical wires",
			circuit: &ir.Circuit{
				Clbits: []ir.Wire{
					{
						Name: "b",
					},
				},
			},
			want: "sessions require structured circuits",
		},
	}

	for _, c := range cases {
		session := executor.NewSession()
		if _, err := session.Execute(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%s", c.name, err, c.want)
		}
	}
}

func TestExecute_resultIndex(t *testing.T) {
	cases := []struct {
		name string
		text string
		want [][]int
	}{
		{
			name: "declaration order excluding aliases",
			text: `qubit[2] z; qubit a; let alias = z[0]; qubit[1] m;`,
			want: [][]int{
				{
					0,
					1,
				},
				{
					2,
				},
				{
					3,
				},
			},
		},
		{
			name: "logical and hardware qubits excluding aliases",
			text: `U(0,0,0) $7; qubit q; U(0,0,0) $2; let alias = $7;`,
			want: [][]int{{1}, {2}, {0}},
		},
		{
			name: "hardware qubits excluding aliases",
			text: `U(0,0,0) $7; U(0,0,0) $2; let alias = $7;`,
			want: [][]int{{1}, {0}},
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

		if got := result.Index(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_resultIndexResolved(t *testing.T) {
	type want struct {
		Index  [][]int
		States []string
	}

	cases := []struct {
		name  string
		wires []ir.Wire
		want  want
	}{
		{
			name: "two registers",
			wires: []ir.Wire{
				{
					Name: "a",
				},
				{
					Name: "b",
				},
			},
			want: want{
				Index: [][]int{
					{
						0,
					},
					{
						1,
					},
				},
				States: []string{"0", "0"},
			},
		},
		{
			name: "first appearance order",
			wires: []ir.Wire{
				{
					Name: "z",
				},
				{
					Name: "a",
				},
				{
					Name: "z",
				},
			},
			want: want{
				Index: [][]int{
					{
						0,
						2,
					},
					{
						1,
					},
				},
				States: []string{"00", "0"},
			},
		},
		{
			name: "unnamed wires",
			wires: []ir.Wire{
				{},
				{},
			},
			want: want{
				Index: [][]int{
					{
						0,
						1,
					},
				},
				States: []string{"00"},
			},
		},
	}

	for _, c := range cases {
		result, err := executor.Execute(&ir.Circuit{
			Qubits: c.wires,
		})
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Index(); !reflect.DeepEqual(got, c.want.Index) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want.Index)
		}

		states := result.Q.Qubit().
			State(result.Index()...)

		if len(states) != 1 {
			t.Errorf("%s: got %d states, want 1", c.name, len(states))
			continue
		}

		if got := states[0].BinaryString(); !reflect.DeepEqual(got, c.want.States) {
			t.Errorf("%s: state groups: got=%v, want=%v", c.name, got, c.want.States)
		}
	}
}
