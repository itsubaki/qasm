package parser_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/listener"
	"github.com/itsubaki/qasm/parser"
)

func ExampleParse() {
	program, err := parser.Parse("qubit q;")
	if err != nil {
		panic(err)
	}

	fmt.Println(program.GetText())

	// Output:
	// qubitq;<EOF>
}

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "versioned declaration",
			text: `OPENQASM 3.0; qubit q;`,
		},
		{
			name: "defcal declaration",
			text: `qubit q; bit b = capture q;`,
		},
		{
			name: "defcal assignment",
			text: `qubit q; bit b; b = capture(1) q;`,
		},
		{
			name: "defcal compoundAssignment",
			text: `qubit q; bit b; b ^= capture q;`,
		},
		{
			name: "defcal arrowAssignment",
			text: `qubit q; bit b; capture q -> b;`,
		},
		{
			name: "defcal constant",
			text: `qubit q; const bit b = capture q;`,
		},
		{
			name: "defcal return",
			text: `def f(qubit q) -> bit { return capture q; }`,
		},
	}

	for _, c := range cases {
		if _, err := parser.Parse(c.text); err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}
	}
}

func TestParse_invalid(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		errMsg string
	}{
		{
			name:   "missingBracket",
			text:   `qubit[ q;`,
			errMsg: `1:8: mismatched input ';' expecting ']'`,
		},
		{
			name:   "removedBitwiseNotAssignment",
			text:   `int n; n ~= 1;`,
			errMsg: `1:9: no viable alternative at input 'n~'`,
		},
	}

	for _, c := range cases {
		_, err := parser.Parse(c.text)
		if err == nil {
			t.Errorf("%s: expected an error", c.name)
			continue
		}

		if err.Error() != c.errMsg {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.errMsg)
		}
	}
}

func TestParser_invalidLexicalInput(t *testing.T) {
	cases := []struct {
		name  string
		parse func(string) error
	}{
		{
			name: "Parse",
			parse: func(text string) error {
				_, err := parser.Parse(text)

				return err
			},
		},
		{
			name: "StringTree",
			parse: func(text string) error {
				_, err := parser.StringTree(text)

				return err
			},
		},
	}

	for _, c := range cases {
		err := c.parse("qubit q;\n$ U(pi, 0, pi) q;")

		var syntaxErr *listener.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Errorf("%s: got=%v, want SyntaxError", c.name, err)
			continue
		}

		if syntaxErr.Line != 2 || syntaxErr.Column != 0 || !strings.Contains(syntaxErr.Message, "token recognition error") {
			t.Errorf("%s: unexpected lexical error: %v", c.name, err)
		}
	}
}

func TestStringTree(t *testing.T) {
	cases := []struct {
		name string
		text string
		tree string
	}{
		{
			name: "versionedDeclaration",
			text: `OPENQASM 3.0; qubit q;`,
			tree: `(program (version OPENQASM 3.0 ;) (statementOrScope (statement (quantumDeclarationStatement (qubitType qubit) q ;))) <EOF>)`,
		},
	}

	for _, c := range cases {
		tree, err := parser.StringTree(c.text)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if tree != c.tree {
			t.Errorf("%s: got=%q, want=%q", c.name, tree, c.tree)
		}
	}
}

func TestStringTree_invalid(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		errMsg string
	}{
		{
			name:   "missingBracket",
			text:   `qubit[ q;`,
			errMsg: `1:8: mismatched input ';' expecting ']'`,
		},
	}

	for _, c := range cases {
		_, err := parser.StringTree(c.text)
		if err == nil {
			t.Errorf("%s: expected an error", c.name)
			continue
		}

		if err.Error() != c.errMsg {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.errMsg)
		}
	}
}
