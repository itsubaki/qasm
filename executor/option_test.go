package executor_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
)

func ExampleWithMaxQubits() {
	circuit, err := compiler.Compile(`qubit[2] q;`)
	if err != nil {
		fmt.Println(err)
		return
	}

	if _, err := executor.Execute(circuit, executor.WithMaxQubits(1)); err != nil {
		fmt.Println(errors.Is(err, executor.ErrTooManyQubits))
	}

	// Output:
	// true
}

func ExampleWithMaxFractionalPowerQubits() {
	circuit, err := compiler.Compile(`gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; }
		qubit[3] q; pow(0.5) @ g q[0],q[1];`)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit, executor.WithMaxFractionalPowerQubits(2))
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Q.NumQubits())

	// Output:
	// 3
}

func TestWithMaxQubits(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
		want  int
	}{
		{
			name:  "negative limit",
			text:  `qubit a; qubit[2] b;`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit",
			text:  `qubit a; qubit[2] b;`,
			limit: 0,
			want:  3,
		},
		{
			name:  "at limit",
			text:  `qubit a; qubit[2] b;`,
			limit: 3,
			want:  3,
		},
		{
			name:  "nested scope",
			text:  `qubit a; qubit[2] b; { { let local = b; nop local; } }`,
			limit: 3,
			want:  3,
		},
		{
			name:  "old style declaration",
			text:  `qubit a; qreg b[2];`,
			limit: 3,
			want:  3,
		},
		{
			name:  "nested qreg alias",
			text:  `qubit a; qreg b[2]; { { let local = b; nop local; } }`,
			limit: 3,
			want:  3,
		},
		{
			name:  "negative limit nested qubit alias",
			text:  `qubit a; qubit[2] b; { { let local = b; nop local; } }`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit nested qubit alias",
			text:  `qubit a; qubit[2] b; { { let local = b; nop local; } }`,
			limit: 0,
			want:  3,
		},
		{
			name:  "negative limit old style declaration",
			text:  `qubit a; qreg b[2];`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit old style declaration",
			text:  `qubit a; qreg b[2];`,
			limit: 0,
			want:  3,
		},
		{
			name:  "negative limit nested qreg alias",
			text:  `qubit a; qreg b[2]; { { let local = b; nop local; } }`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit nested qreg alias",
			text:  `qubit a; qreg b[2]; { { let local = b; nop local; } }`,
			limit: 0,
			want:  3,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithMaxQubits(c.limit))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.NumQubits(); got != c.want {
			t.Errorf("%s: got=%d qubits, want=%d", c.name, got, c.want)
		}
	}
}

func TestWithMaxQubits_exceeded(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
		want  error
	}{
		{
			name:  "quantum declaration",
			text:  `qubit a; qubit[2] b;`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
		{
			name:  "nested qubit alias",
			text:  `qubit a; qubit[2] b; { { let local = b; nop local; } }`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
		{
			name:  "old style declaration",
			text:  `qubit a; qreg b[2];`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
		{
			name:  "nested qreg alias",
			text:  `qubit a; qreg b[2]; { { let local = b; nop local; } }`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit, executor.WithMaxQubits(c.limit)); !errors.Is(err, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want)
		}
	}
}

func TestWithMaxFractionalPowerQubits(t *testing.T) {
	cases := []struct {
		name    string
		power   string
		options []executor.Option
		wantErr string
	}{
		{
			name:  "default",
			power: "0.5",
		},
		{
			name:  "at limit",
			power: "0.5",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(2),
			},
		},
		{
			name:  "zero limit",
			power: "0.5",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(0),
			},
		},
		{
			name:  "negative limit",
			power: "0.5",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(-1),
			},
		},
		{
			name:  "raised limit",
			power: "0.5",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(1),
				executor.WithMaxFractionalPowerQubits(2),
			},
		},
		{
			name:  "integer power",
			power: "2",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(1),
			},
		},
		{
			name:  "negative integer power",
			power: "-1",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(1),
			},
		},
		{
			name:  "over limit",
			power: "0.5",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(1),
			},
			wantErr: "at most 1 local qubits",
		},
		{
			name:  "last option wins",
			power: "0.5",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(0),
				executor.WithMaxFractionalPowerQubits(1),
			},
			wantErr: "at most 1 local qubits",
		},
	}

	for _, c := range cases {
		// Only two of the three allocated qubits participate in the power.
		circuit, err := compiler.Compile(fmt.Sprintf(`gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; } qubit[3] q; pow(%s) @ g q[0],q[1];`, c.power))
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		check := func(api string, err error) {
			t.Helper()
			if c.wantErr == "" {
				if err != nil {
					t.Errorf("%s: %s: %v", c.name, api, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: %s: got=%v, want containing %q", c.name, api, err, c.wantErr)
			}
		}

		_, err = executor.Execute(circuit, c.options...)
		check("execute", err)

		_, err = executor.NewSession(c.options...).Execute(circuit)
		check("session", err)
	}
}

func TestWithInputs_invalid(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		inputs map[string]any
		want   string
	}{
		{
			name: "readonlyInputAfterEndArgument",
			text: `
				def stop()->int { end; }
				def f(int n, mutable array[int,2] a) { a[0]=n; }
				input array[int,2] v;
				f(stop(),v);
			`,
			inputs: map[string]any{
				"v": []any{int64(1), int64(2)},
			},
			want: "readonly",
		},
		{
			name: "readonlyInputSlice",
			text: `
				def f(mutable array[bit,2] a) { a[0]=1; }
				input bit[2] v;
				if(false){f(v[0:1]);}
			`,
			inputs: map[string]any{
				"v": []bool{false, true},
			},
			want: "readonly",
		},
		{
			name: "nilCell",
			text: `input array[int,2] a;`,
			inputs: map[string]any{
				"a": []any{nil, int64(2)},
			},
			want: "nil array element",
		},
		{
			name: "nilRow",
			text: `input array[int,2,2] a;`,
			inputs: map[string]any{
				"a": []any{
					nil,
					[]any{int64(3), int64(4)},
				},
			},
			want: "nil array element",
		},
		{
			name: "nilNestedCell",
			text: `input array[int,1,2] a;`,
			inputs: map[string]any{
				"a": []any{
					[]any{int64(3), nil},
				},
			},
			want: "nil array element",
		},
		{
			name:   "missingAngle",
			text:   `input angle[4] a;`,
			inputs: map[string]any{},
			want:   "missing input",
		},
		{
			name: "nilValue",
			text: `input angle[4] a;`,
			inputs: map[string]any{
				"a": nil,
			},
			want: "missing input",
		},
		{
			name: "nilAngle",
			text: `input angle[4] a;`,
			inputs: map[string]any{
				"a": (*angle.Angle)(nil),
			},
			want: "nil angle",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Fatalf("%s: compile: %v", c.name, err)
		}

		_, err = executor.Execute(circuit, executor.WithInputs(c.inputs))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Execute error=%v, want containing %q", c.name, err, c.want)
		}
	}
}
