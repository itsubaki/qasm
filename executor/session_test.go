package executor_test

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"reflect"
	"strings"
	"testing"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/epsilon"
	"github.com/itsubaki/qasm/angle"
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

func TestSession_Execute(t *testing.T) {
	texts := []string{
		`include "stdgates.inc"; int n = 1; qubit[2] q; h q[0];`,
		`gate bell a,b { cx a,b; } bell q[0],q[1]; bit[2] b = measure q;`,
		`def add(int n, int x) -> int { n += x; return n; } int result = add(n, 2); n = result;`,
		`result = add(n, 3); n = result;`,
		`let pair = q[:]; let one = q[1:1];`,
		`uint count = sizeof(pair); uint single = sizeof(one);`,
	}

	want := struct {
		Variables map[string]any
		Clbits    map[string][]bool
	}{
		Variables: map[string]any{
			"n":      int64(6),
			"result": int64(6),
			"count":  uint(2),
			"single": uint(1),
		},
		Clbits: map[string][]bool{
			"b": {
				false,
				false,
			},
		},
	}

	session := executor.NewSession(executor.WithRand(func() float64 { return 0.4 }))

	var compiled compiler.Session
	for _, text := range texts {
		circuit, err := compiled.Compile(text)
		if err != nil {
			t.Fatalf("compile %q: %v", text, err)
		}

		fragment, err := session.Execute(circuit)
		if err != nil {
			t.Fatalf("execute %q: %v", text, err)
		}

		compiled.Retain(fragment.Names)
	}

	result := session.Result()
	if got := result.Variables; !reflect.DeepEqual(got, want.Variables) {
		t.Errorf("variables=%v, want=%v", got, want.Variables)
	}

	if got := result.Clbits; !reflect.DeepEqual(got, want.Clbits) {
		t.Errorf("clbits=%v, want=%v", got, want.Clbits)
	}
}

func TestSession_Execute_readonlyInputs(t *testing.T) {
	cases := []struct {
		name  string
		setup string
		input any
	}{
		{
			name:  "bitRegister",
			setup: `def f(mutable array[bit,2] a){} input bit[2] a;`,
			input: []bool{false, true},
		},
		{
			name:  "integerArray",
			setup: `def f(mutable array[int,2] a){} input array[int,2] a;`,
			input: []any{int64(1), int64(2)},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var cp compiler.Session
			session := executor.NewSession(executor.WithInputs(map[string]any{
				"a": c.input,
			}))

			setup, err := cp.Compile(c.setup)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := session.Execute(setup); err != nil {
				t.Fatalf("Execute(%q): %v", c.setup, err)
			}

			const text = `if(false){f(a);}`
			fragment, err := cp.Compile(text)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := session.Execute(fragment); err == nil || !strings.Contains(err.Error(), "readonly") {
				t.Errorf("Execute(%q) error = %v, want readonly error", text, err)
			}
		})
	}
}

func TestSession_Execute_snapshot(t *testing.T) {
	firstText := `include "stdgates.inc"; int n=1; qubit[2] q; h q[0];`
	secondText := `cx q[0],q[1]; bit[2] b = measure q; n=2;`

	want := struct {
		Variables  map[string]any
		Amplitudes []complex128
	}{
		Variables: map[string]any{
			"n": int64(1),
		},
		Amplitudes: []complex128{
			complex(1/math.Sqrt2, 0),
			0,
			complex(1/math.Sqrt2, 0),
			0,
		},
	}

	session := executor.NewSession(executor.WithRand(func() float64 { return 0.4 }))

	var compiled compiler.Session
	setup, err := compiled.Compile(firstText)
	if err != nil {
		t.Fatalf("compile first: %v", err)
	}

	first, err := session.Execute(setup)
	if err != nil {
		t.Fatalf("session.Execute: %v", err)
	}

	compiled.Retain(first.Names)
	next, err := compiled.Compile(secondText)
	if err != nil {
		t.Fatalf("compile second: %v", err)
	}

	if _, err := session.Execute(next); err != nil {
		t.Fatalf("session.Execute: %v", err)
	}

	if got := first.Q.Amplitude(); len(got) != len(want.Amplitudes) {
		t.Errorf("amplitudes length=%d, want=%d", len(got), len(want.Amplitudes))
	} else {
		for i, v := range want.Amplitudes {
			if cmplx.Abs(got[i]-v) > 1e-8 {
				t.Errorf("amplitude[%d]=%v, want=%v", i, got[i], v)
			}
		}
	}

	if got := first.Variables; !reflect.DeepEqual(got, want.Variables) {
		t.Errorf("variables=%v, want=%v", got, want.Variables)
	}
}

func TestSession_Execute_detachedResults(t *testing.T) {
	type want struct {
		Amplitudes []complex128
		Order      []string
		Index      [][]int
	}

	cases := []struct {
		name     string
		snapshot func(*executor.Session, *executor.Result) *executor.Result
		want     want
	}{
		{
			name:     "execute",
			snapshot: func(_ *executor.Session, r *executor.Result) *executor.Result { return r },
			want: want{
				Amplitudes: []complex128{1, 0},
				Order:      []string{"q"},
				Index:      [][]int{{0}},
			},
		},
		{
			name:     "result",
			snapshot: func(s *executor.Session, _ *executor.Result) *executor.Result { return s.Result() },
			want: want{
				Amplitudes: []complex128{1, 0},
				Order:      []string{"q"},
				Index:      [][]int{{0}},
			},
		},
	}

	for _, c := range cases {
		var compiled compiler.Session
		circuit, err := compiled.Compile(`qubit q;`)
		if err != nil {
			t.Fatalf("%s: compile: %v", c.name, err)
		}
		nextCircuit, err := compiled.Compile(`bit b = measure q;`)
		if err != nil {
			t.Fatalf("%s: compile measurement: %v", c.name, err)
		}

		var calls int
		session := executor.NewSession(executor.WithRand(func() float64 {
			calls++
			return 0.5
		}))
		first, err := session.Execute(circuit)
		if err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}

		snapshot := c.snapshot(session, first)
		snapshot.Q.X(0)
		snapshot.Q.Measure(0)
		snapshot.QubitOrder[0] = "changed"
		snapshot.HardwareQubits[3] = 0

		if calls != 0 {
			t.Errorf("%s: session RNG calls after snapshot measurement=%d, want=0", c.name, calls)
		}

		next, err := session.Execute(nextCircuit)
		if err != nil {
			t.Fatalf("%s: execute: %v", c.name, err)
		}
		if calls != 1 {
			t.Errorf("%s: session RNG calls after session measurement=%d, want=1", c.name, calls)
		}
		if got := next.Q.Amplitude(); !reflect.DeepEqual(got, c.want.Amplitudes) {
			t.Errorf("%s: amplitudes=%v, want=%v", c.name, got, c.want.Amplitudes)
		}
		if got := next.QubitOrder; !reflect.DeepEqual(got, c.want.Order) {
			t.Errorf("%s: order=%v, want=%v", c.name, got, c.want.Order)
		}
		if got := next.Index(); !reflect.DeepEqual(got, c.want.Index) {
			t.Errorf("%s: index=%v, want=%v", c.name, got, c.want.Index)
		}
	}
}

func TestSession_Execute_retainedValues(t *testing.T) {
	var compiled compiler.Session
	setup, err := compiled.Compile(`input angle[4] a; qubit q; gate flip t { U(pi,0,0) t; } def f() -> int { return 7; }`)
	if err != nil {
		t.Fatalf("compile setup: %v", err)
	}
	next, err := compiled.Compile(`flip q; bit b = measure q; float phase = a; int n = f();`)
	if err != nil {
		t.Fatalf("compile next: %v", err)
	}
	input := angle.New(4, math.Pi)
	session := executor.NewSession(executor.WithInputs(map[string]any{
		"a": input,
	}), executor.WithRand(func() float64 { return 0.5 }))
	if _, err := session.Execute(setup); err != nil {
		t.Fatalf("setup: %v", err)
	}

	input.K = 0
	setup.Ops[2].(*ir.GateDefinition).Body = nil
	setup.Ops[3].(*ir.FunctionDefinition).Body[0].(*ir.Return).Value = &ir.Literal{Value: int64(9)}

	result, err := session.Execute(next)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := result.Clbits["b"]; !reflect.DeepEqual(got, []bool{true}) {
		t.Errorf("b=%v, want=[true]", got)
	}
	if got := result.Variables["phase"]; got != math.Pi {
		t.Errorf("phase=%v, want=%v", got, math.Pi)
	}
	if got := result.Variables["n"]; got != int64(7) {
		t.Errorf("n=%v, want=7", got)
	}
}

func TestSession_Execute_rollbackOnError(t *testing.T) {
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
			name: "voidReturnWithEnd",
			text: `def stop(qubit a)->int{x a; end;} def run(qubit a){return stop(a);} run(q);`,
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
			name: "voidCallWithEnd",
			text: `def stop(qubit a){x a; end;} n = stop(q);`,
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
			name: "function side effects",
			text: `n = f(a, q, n); b[0] = false; int fail = 1/0;`,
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
			name: "unreachableDuplicateCase",
			text: `n = 2; if(false){switch(n){case 1 {} case 1 {}}}`,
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
		t.Run(c.name, func(t *testing.T) {
			session := executor.NewSession(executor.WithMaxQubits(3))

			var compiled compiler.Session
			setup, err := compiled.Compile(`
   include "stdgates.inc"; qubit q; bit[2] b = "10";
   array[int,2] a = {1,2}; int n = 1;
   def f(mutable array[int,2] data, qubit q, int n) -> int { data[0] += 1; x q; return n + 1; }
  `)
			if err != nil {
				t.Fatalf("compile setup: %v", err)
			}

			initial, err := session.Execute(setup)
			if err != nil {
				t.Fatalf("setup: %v", err)
			}

			compiled.Retain(initial.Names)
			next := compiled
			invalid, err := next.Compile(c.text)
			if err != nil {
				t.Fatalf("compile invalid fragment: %v", err)
			}

			if _, err := session.Execute(invalid); err == nil {
				t.Error("expected error")
			}

			result := session.Result()
			if got := result.Q.NumQubits(); got != 1 {
				t.Errorf("qubits=%d, want=1", got)
			}

			if got := result.Q.Amplitude(); len(got) != len(c.want.Amplitudes) {
				t.Errorf("amplitudes length=%d, want=%d", len(got), len(c.want.Amplitudes))
			} else {
				for i, v := range c.want.Amplitudes {
					if cmplx.Abs(got[i]-v) > 1e-8 {
						t.Errorf("amplitude[%d]=%v, want=%v", i, got[i], v)
					}
				}
			}

			if got := result.Variables; !reflect.DeepEqual(got, c.want.Variables) {
				t.Errorf("variables=%v, want=%v", got, c.want.Variables)
			}

			if got := result.Clbits; !reflect.DeepEqual(got, c.want.Clbits) {
				t.Errorf("clbits=%v, want=%v", got, c.want.Clbits)
			}

			recovery, err := compiled.Compile(`
   let alias = q; gate temporary a { x a; } qubit temporaryQ;
   def temporaryFunction() -> int { return 1; } n = f(a, q, n); b[0] = false; temporary alias;
  `)
			if err != nil {
				t.Fatalf("compile recovery: %v", err)
			}

			if _, err := session.Execute(recovery); err != nil {
				t.Fatalf("recovery failed: %v", err)
			}

			recovered := session.Result()
			if got := recovered.Q.Amplitude(); len(got) != len(c.want.RecoveredAmplitudes) {
				t.Errorf("amplitudes length=%d, want=%d", len(got), len(c.want.RecoveredAmplitudes))
			} else {
				for i, v := range c.want.RecoveredAmplitudes {
					if cmplx.Abs(got[i]-v) > 1e-8 {
						t.Errorf("amplitude[%d]=%v, want=%v", i, got[i], v)
					}
				}
			}

			if got := recovered.Variables; !reflect.DeepEqual(got, c.want.RecoveredVariables) {
				t.Errorf("recovered variables=%v, want=%v", got, c.want.RecoveredVariables)
			}

			if got := recovered.Clbits; !reflect.DeepEqual(got, c.want.RecoveredClbits) {
				t.Errorf("recovered clbits=%v, want=%v", got, c.want.RecoveredClbits)
			}
		})
	}
}

func TestSession_Execute_cumulativeLimits(t *testing.T) {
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
		t.Run(c.name, func(t *testing.T) {
			session := executor.NewSession(c.options...)

			var compiled compiler.Session
			for i, text := range c.texts {
				circuit, err := compiled.Compile(text)
				if err != nil {
					t.Fatalf("compile %q: %v", text, err)
				}

				result, err := session.Execute(circuit)
				if i < len(c.texts)-1 {
					if err != nil {
						t.Fatalf("setup: %v", err)
					}

					compiled.Retain(result.Names)
					continue
				}

				if !errors.Is(err, c.want) {
					t.Errorf("got=%v, want=%v", err, c.want)
				}
			}
		})
	}
}

func TestSession_Execute_requiresStructuredCircuit(t *testing.T) {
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

func TestResult_Index(t *testing.T) {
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
			text: `U(0,0,0) $7; qubit q; U(0,0,0) $2; let alias = q;`,
			want: [][]int{{1}, {2}, {0}},
		},
		{
			name: "hardware qubits in index order",
			text: `U(0,0,0) $7; U(0,0,0) $2;`,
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

func TestResult_Index_resolved(t *testing.T) {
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

		states := q.Trunc(result.Q.Qubit().State(result.Index()...), epsilon.AbsTol*epsilon.AbsTol)
		if len(states) != 1 {
			t.Errorf("%s: got %d states, want 1", c.name, len(states))
			continue
		}

		if got := states[0].BinaryString(); !reflect.DeepEqual(got, c.want.States) {
			t.Errorf("%s: state groups: got=%v, want=%v", c.name, got, c.want.States)
		}
	}
}

func BenchmarkSession_Execute(b *testing.B) {
	for _, count := range []int{100, 200, 400, 800} {
		b.Run(fmt.Sprintf("definitions%d", count), func(b *testing.B) {
			setup := &ir.Circuit{}
			for i := range count {
				setup.Ops = append(setup.Ops, &ir.FunctionDefinition{
					Name: fmt.Sprintf("f%d", i),
				})
			}

			session := executor.NewSession()
			if _, err := session.Execute(setup); err != nil {
				b.Fatalf("setup: %v", err)
			}

			fragment := &ir.Circuit{}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := session.Execute(fragment); err != nil {
					b.Fatalf("execute: %v", err)
				}
			}
		})
	}
}
