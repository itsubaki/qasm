package parser_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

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
			name: "undefinedGate",
			text: `qubit q; not_a_gate q;`,
		},
		{
			name: "versioned declaration",
			text: `OPENQASM 3.0; qubit q;`,
		},
		{
			name: "bitwiseNotAssignment",
			text: "uint[8] n; n ~= 1;",
		},
	}

	for _, c := range cases {
		program, err := parser.Parse(c.text)
		if err != nil {
			t.Errorf("%s: Parse(%q): %v", c.name, c.text, err)
			continue
		}

		if program == nil {
			t.Errorf("%s: Parse(%q) returned a nil program", c.name, c.text)
		}
	}
}

func TestStringTree(t *testing.T) {
	const text = `OPENQASM 3.0; qubit q;`
	const want = `(program (version OPENQASM 3.0 ;) (statementOrScope (statement (quantumDeclarationStatement (qubitType qubit) q ;))) <EOF>)`

	got, err := parser.StringTree(text)
	if err != nil {
		t.Fatalf("StringTree(%q): %v", text, err)
	}

	if got != want {
		t.Errorf("StringTree(%q) = %q, want %q", text, got, want)
	}
}

func TestParse_syntaxError(t *testing.T) {
	type want struct {
		Line    int
		Column  int
		Message string
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "missingBracket",
			text: `qubit[ q;`,
			want: want{
				Line:    1,
				Column:  8,
				Message: "expecting ']'",
			},
		},
		{
			name: "unaryPlus",
			text: `int n = +1;`,
			want: want{
				Line:    1,
				Column:  8,
				Message: "extraneous input",
			},
		},
		{
			name: "invalidToken",
			text: "qubit q;\n$ U(pi, 0, pi) q;",
			want: want{
				Line:    2,
				Column:  0,
				Message: "token recognition error",
			},
		},
	}

	for _, c := range cases {
		got, err := parser.Parse(c.text)
		if got != nil {
			t.Errorf("%s: Parse(%q) returned a partial result: %v", c.name, c.text, got)
		}

		var syntaxErr *parser.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Errorf("%s: Parse(%q) error = %v, want *parser.SyntaxError", c.name, c.text, err)
			continue
		}

		if syntaxErr.Line != c.want.Line || syntaxErr.Column != c.want.Column || !strings.Contains(syntaxErr.Message, c.want.Message) {
			t.Errorf("%s: Parse(%q) error = %v, want %d:%d containing %q", c.name, c.text, err, c.want.Line, c.want.Column, c.want.Message)
		}
	}
}

func TestStringTree_syntaxError(t *testing.T) {
	type want struct {
		Line    int
		Column  int
		Message string
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "missingBracket",
			text: `qubit[ q;`,
			want: want{
				Line:    1,
				Column:  8,
				Message: "expecting ']'",
			},
		},
		{
			name: "unaryPlus",
			text: `int n = +1;`,
			want: want{
				Line:    1,
				Column:  8,
				Message: "extraneous input",
			},
		},
		{
			name: "invalidToken",
			text: "qubit q;\n$ U(pi, 0, pi) q;",
			want: want{
				Line:    2,
				Column:  0,
				Message: "token recognition error",
			},
		},
	}

	for _, c := range cases {
		got, err := parser.StringTree(c.text)
		if got != "" {
			t.Errorf("%s: StringTree(%q) returned a partial result: %v", c.name, c.text, got)
		}

		var syntaxErr *parser.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Errorf("%s: StringTree(%q) error = %v, want *parser.SyntaxError", c.name, c.text, err)
			continue
		}

		if syntaxErr.Line != c.want.Line || syntaxErr.Column != c.want.Column || !strings.Contains(syntaxErr.Message, c.want.Message) {
			t.Errorf("%s: StringTree(%q) error = %v, want %d:%d containing %q", c.name, c.text, err, c.want.Line, c.want.Column, c.want.Message)
		}
	}
}

func TestParse_unsupportedExpressions(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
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
		_, err := parser.Parse(c.text)
		var syntaxErr *parser.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Errorf("%s: Parse(%q) error = %v, want *parser.SyntaxError", c.name, c.text, err)
		}
	}
}
