package executor_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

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

func TestWithMaxQubits_enclosed(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
		want  int
	}{
		{
			name:  "negative limit",
			text:  `qubit a; { qubit[2] b; }`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit",
			text:  `qubit a; { qubit[2] b; }`,
			limit: 0,
			want:  3,
		},
		{
			name:  "at limit",
			text:  `qubit a; { qubit[2] b; }`,
			limit: 3,
			want:  3,
		},
		{
			name:  "nested scope",
			text:  `qubit a; { { qubit[2] b; } }`,
			limit: 3,
			want:  3,
		},
		{
			name:  "old style declaration",
			text:  `qubit a; { qreg b[2]; }`,
			limit: 3,
			want:  3,
		},
		{
			name:  "nested old style declaration",
			text:  `qubit a; { { qreg b[2]; } }`,
			limit: 3,
			want:  3,
		},
		{
			name:  "negative limit nested quantum declaration",
			text:  `qubit a; { { qubit[2] b; } }`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit nested quantum declaration",
			text:  `qubit a; { { qubit[2] b; } }`,
			limit: 0,
			want:  3,
		},
		{
			name:  "negative limit old style declaration",
			text:  `qubit a; { qreg b[2]; }`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit old style declaration",
			text:  `qubit a; { qreg b[2]; }`,
			limit: 0,
			want:  3,
		},
		{
			name:  "negative limit nested old style declaration",
			text:  `qubit a; { { qreg b[2]; } }`,
			limit: -1,
			want:  3,
		},
		{
			name:  "zero limit nested old style declaration",
			text:  `qubit a; { { qreg b[2]; } }`,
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

func TestWithMaxQubits_invalid(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
		want  error
	}{
		{
			name:  "quantum declaration",
			text:  `qubit a; { qubit[2] b; }`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
		{
			name:  "nested quantum declaration",
			text:  `qubit a; { { qubit[2] b; } }`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
		{
			name:  "old style declaration",
			text:  `qubit a; { qreg b[2]; }`,
			limit: 2,
			want:  executor.ErrTooManyQubits,
		},
		{
			name:  "nested old style declaration",
			text:  `qubit a; { { qreg b[2]; } }`,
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
	}

	for _, c := range cases {
		// Only two of the three allocated qubits participate in the power.
		circuit, err := compiler.Compile(fmt.Sprintf(`gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; }
			qubit[3] q; pow(%s) @ g q[0],q[1];`, c.power))
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit, c.options...); err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
		}

		if _, err := executor.NewSession(c.options...).Execute(circuit); err != nil {
			t.Errorf("%s: session: %v", c.name, err)
		}
	}
}

func TestWithMaxFractionalPowerQubits_invalid(t *testing.T) {
	cases := []struct {
		name    string
		options []executor.Option
		want    string
	}{
		{
			name: "over limit",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(1),
			},
			want: "at most 1 local qubits",
		},
		{
			name: "last option wins",
			options: []executor.Option{
				executor.WithMaxFractionalPowerQubits(0),
				executor.WithMaxFractionalPowerQubits(1),
			},
			want: "at most 1 local qubits",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; }
			qubit[3] q; pow(0.5) @ g q[0],q[1];`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit, c.options...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: execute: got=%v, want=%q", c.name, err, c.want)
		}

		if _, err := executor.NewSession(c.options...).Execute(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: session: got=%v, want=%q", c.name, err, c.want)
		}
	}
}
