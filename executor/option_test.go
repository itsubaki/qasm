package executor_test

import (
	"errors"
	"fmt"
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
