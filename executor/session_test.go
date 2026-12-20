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
	cases := []struct {
		name          string
		texts         []string
		wantVariables map[string]any
		wantClbits    map[string][]bool
	}{
		{
			name: "global state and definitions",
			texts: []string{
				`include "stdgates.inc"; int n = 1; qubit[2] q; h q[0];`,
				`gate bell a,b { cx a,b; } bell q[0],q[1]; bit[2] b = measure q;`,
				`def add(int x) -> int { n += x; return n; } int result = add(2);`,
				`result = add(3);`,
			},
			wantVariables: map[string]any{
				"n":      int64(6),
				"result": int64(6),
			},
			wantClbits: map[string][]bool{
				"b": {
					false,
					false,
				},
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(executor.WithRand(func() float64 { return 0.4 }))

		for _, text := range c.texts {
			if _, err := executeFragment(&compiled, session, text); err != nil {
				t.Fatalf("%s: %s: %v", c.name, text, err)
			}
		}

		result := session.Result()
		if got := result.Variables; !reflect.DeepEqual(got, c.wantVariables) {
			t.Errorf("%s: variables=%v, want=%v", c.name, got, c.wantVariables)
		}

		if got := result.Clbits; !reflect.DeepEqual(got, c.wantClbits) {
			t.Errorf("%s: clbits=%v, want=%v", c.name, got, c.wantClbits)
		}
	}
}

func TestSession_snapshot(t *testing.T) {
	cases := []struct {
		name           string
		first          string
		second         string
		wantVariables  map[string]any
		wantAmplitudes []complex128
	}{
		{
			name:   "earlier result survives later execution",
			first:  `include "stdgates.inc"; int n=1; qubit[2] q; h q[0];`,
			second: `cx q[0],q[1]; bit[2] b = measure q; n=2;`,
			wantVariables: map[string]any{
				"n": int64(1),
			},
			wantAmplitudes: []complex128{
				complex(1/math.Sqrt2, 0),
				0,
				complex(1/math.Sqrt2, 0),
				0,
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(executor.WithRand(func() float64 { return 0.4 }))
		first, err := executeFragment(&compiled, session, c.first)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := executeFragment(&compiled, session, c.second); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := first.Q.Amplitude(); len(got) != len(c.wantAmplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.wantAmplitudes))
		} else {
			for i, v := range c.wantAmplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		if got := first.Variables; !reflect.DeepEqual(got, c.wantVariables) {
			t.Errorf("%s: variables=%v, want=%v", c.name, got, c.wantVariables)
		}
	}
}

func TestSession_invalidFragment(t *testing.T) {
	cases := []fragmentCase{
		prepareFragmentCase(fragmentCase{
			name: "function side effects",
			text: `f(a); int fail = 1/0;`,
		}),
		prepareFragmentCase(fragmentCase{
			name: "qubit limit",
			text: `let alias = q; qubit[3] tooMany;`,
		}),
		prepareFragmentCase(fragmentCase{
			name: "gate and register declarations",
			text: `gate temporary a { x a; } qubit temporaryQ; int fail = 1/0;`,
		}),
		prepareFragmentCase(fragmentCase{
			name: "function declaration",
			text: `def temporary() -> int { return 1; } n = 1/0;`,
		}),
	}

	for _, c := range cases {
		var compiled compiler.Session
		session := executor.NewSession(executor.WithMaxQubits(3))
		if _, err := executeFragment(&compiled, session, `
   include "stdgates.inc"; qubit q; bit[2] b = "10";
   array[int,2] a = {1,2}; int n = 1;
   def f(mutable array[int,2] data) { data[0] += 1; b[0] = false; n += 1; x q; }
  `); err != nil {
			t.Fatal(err)
		}

		if _, err := executeFragment(&compiled, session, c.text); err == nil {
			t.Errorf("%s: expected error", c.name)
		}

		result := session.Result()
		if got := result.Q.NumQubits(); got != 1 {
			t.Errorf("%s: qubits=%d, want=1", c.name, got)
		}

		if got := result.Q.Amplitude(); len(got) != len(c.wantAmplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.wantAmplitudes))
		} else {
			for i, v := range c.wantAmplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		if got := result.Variables; !reflect.DeepEqual(got, c.wantVariables) {
			t.Errorf("%s: variables=%v, want=%v", c.name, got, c.wantVariables)
		}

		if got := result.Clbits; !reflect.DeepEqual(got, c.wantClbits) {
			t.Errorf("%s: clbits=%v, want=%v", c.name, got, c.wantClbits)
		}

		if _, err := executeFragment(&compiled, session, `
   let alias = q; gate temporary a { x a; } qubit temporaryQ;
   def temporaryFunction() -> int { return 1; } f(a); temporary alias;
  `); err != nil {
			t.Errorf("%s: recovery failed: %v", c.name, err)
			continue
		}

		recovered := session.Result()
		if got := recovered.Q.Amplitude(); len(got) != len(c.wantRecoveredAmplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.wantRecoveredAmplitudes))
		} else {
			for i, v := range c.wantRecoveredAmplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		if got := recovered.Variables; !reflect.DeepEqual(got, c.wantRecoveredVariables) {
			t.Errorf("%s: recovered variables=%v, want=%v", c.name, got, c.wantRecoveredVariables)
		}

		if got := recovered.Clbits; !reflect.DeepEqual(got, c.wantRecoveredClbits) {
			t.Errorf("%s: recovered clbits=%v, want=%v", c.name, got, c.wantRecoveredClbits)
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
			_, err := executeFragment(&compiled, session, text)
			if i < len(c.texts)-1 {
				if err != nil {
					t.Fatalf("%s: setup: %v", c.name, err)
				}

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

func TestResultIndex(t *testing.T) {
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
		_, result, err := runSource(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Index(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestResultIndex_resolved(t *testing.T) {
	cases := []struct {
		name       string
		wires      []ir.Wire
		want       [][]int
		wantStates []string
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
			want: [][]int{
				{
					0,
				},
				{
					1,
				},
			},
			wantStates: []string{"0", "0"},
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
			want: [][]int{
				{
					0,
					2,
				},
				{
					1,
				},
			},
			wantStates: []string{"00", "0"},
		},
		{
			name: "unnamed wires",
			wires: []ir.Wire{
				{},
				{},
			},
			want: [][]int{
				{
					0,
					1,
				},
			},
			wantStates: []string{"00"},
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

		if got := result.Index(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}

		states := result.Q.Qubit().
			State(result.Index()...)

		if len(states) != 1 {
			t.Errorf("%s: got %d states, want 1", c.name, len(states))
			continue
		}

		if got := states[0].BinaryString(); !reflect.DeepEqual(got, c.wantStates) {
			t.Errorf("%s: state groups: got=%v, want=%v", c.name, got, c.wantStates)
		}
	}
}

func executeFragment(compiled *compiler.Session, session *executor.Session, text string) (*executor.Result, error) {
	next := *compiled
	circuit, err := next.Compile(text)
	if err != nil {
		return nil, err
	}

	result, err := session.Execute(circuit)
	if err != nil {
		return nil, err
	}

	next.Retain(result.Names)
	*compiled = next
	return result, nil
}

type fragmentCase struct {
	name                    string
	text                    string
	wantVariables           map[string]any
	wantClbits              map[string][]bool
	wantAmplitudes          []complex128
	wantRecoveredVariables  map[string]any
	wantRecoveredClbits     map[string][]bool
	wantRecoveredAmplitudes []complex128
}

func prepareFragmentCase(c fragmentCase) fragmentCase {
	c.wantVariables = map[string]any{
		"a": []any{int64(1), int64(2)},
		"n": int64(1),
	}
	c.wantClbits = map[string][]bool{"b": {true, false}}
	c.wantAmplitudes = []complex128{1, 0}
	c.wantRecoveredVariables = map[string]any{
		"a": []any{int64(2), int64(2)},
		"n": int64(2),
	}
	c.wantRecoveredClbits = map[string][]bool{"b": {false, false}}
	c.wantRecoveredAmplitudes = []complex128{1, 0, 0, 0}

	return c
}
