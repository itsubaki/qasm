package compiler_test

import (
	"fmt"
	"testing"

	"github.com/itsubaki/qasm/compiler"
)

func ExampleSession() {
	var session compiler.Session
	if _, err := session.Compile(`const int n = 2;`); err != nil {
		fmt.Println(err)
		return
	}

	circuit, err := session.Compile(`qubit[n] q;`)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Printf("%T\n", circuit.Ops[0])

	// Output:
	// *ir.Declaration
}

func TestSession(t *testing.T) {
	cases := []struct {
		name  string
		texts []string
	}{
		{
			name: "global scope",
			texts: []string{
				`OPENQASM 3.0; include "stdgates.inc"; const int n = 2;`,
				`qubit[n] q; gate bell a,b { h a; cx a,b; }`,
				`bell q[0], q[1];`,
				`def f(int a) -> int { return g(a); } def g(int a) -> int { return a+1; }`,
				`int result = f(n);`,
			},
		},
	}

	for _, c := range cases {
		var session compiler.Session

		for _, text := range c.texts {
			if _, err := session.Compile(text); err != nil {
				t.Errorf("%s: %s: %v", c.name, text, err)
				break
			}
		}
	}
}

func TestSession_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "undefined assignment",
			text: `int temporary; missing = 1;`,
		},
		{
			name: "unsupported version",
			text: `OPENQASM 2.0;`,
		},
		{
			name: "syntax error",
			text: `int malformed = ;`,
		},
		{
			name: "redeclared register",
			text: `qubit q;`,
		},
		{
			name: "redeclared function",
			text: `def f(int x) -> int { return x; }`,
		},
	}

	for _, c := range cases {
		var session compiler.Session
		if _, err := session.Compile(`int result; qubit q; def f(int x) -> int { return x; }`); err != nil {
			t.Fatal(err)
		}

		if _, err := session.Compile(c.text); err == nil {
			t.Errorf("%s: expected error", c.name)
		}

		if _, err := session.Compile(`int temporary; result = f(1); U(0,0,0) q;`); err != nil {
			t.Errorf("%s: failed fragment changed the scope: %v", c.name, err)
		}
	}
}

func TestSession_checkpoint(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "register declaration",
			text: `qubit q;`,
		},
	}

	for _, c := range cases {
		var session compiler.Session
		if _, err := session.Compile(`int n = 1;`); err != nil {
			t.Fatal(err)
		}

		next := session
		if _, err := next.Compile(c.text); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if _, err := session.Compile(c.text + `n = 2;`); err != nil {
			t.Errorf("%s: copy changed the original scope: %v", c.name, err)
		}
	}
}

func TestSession_retain(t *testing.T) {
	cases := []struct {
		name  string
		names []string
		text  string
	}{
		{
			name: "executed globals and built-ins",
			names: []string{
				"n",
				"g",
			},
			text: `int unexecuted; qubit q; g q; float f = sin(pi/2); n = 2;`,
		},
	}

	for _, c := range cases {
		var session compiler.Session
		session.Retain(nil)
		if _, err := session.Compile(`int n = 1; gate g q { U(0,0,0) q; } int unexecuted;`); err != nil {
			t.Fatal(err)
		}

		checkpoint := session
		session.Retain(c.names)
		if _, err := session.Compile(c.text); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}

		if _, err := checkpoint.Compile(`int unexecuted;`); err == nil {
			t.Errorf("%s: Retain changed the checkpoint", c.name)
		}
	}
}
