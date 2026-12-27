package parser_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/listener"
	"github.com/itsubaki/qasm/parser"
)

func ExampleLex() {
	for _, token := range parser.Lex("qubit q;") {
		fmt.Println(token.GetText())
	}

	// Output:
	// qubit
	// q
	// ;
}

func ExampleLexWithError() {
	tokens, err := parser.LexWithError("qubit q;")
	if err != nil {
		panic(err)
	}

	for _, token := range tokens {
		fmt.Println(token.GetText())
	}

	// Output:
	// qubit
	// q
	// ;
}

func TestLex(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		tokens []string
	}{
		{
			name: "versionedDeclaration",
			text: `OPENQASM 3.0; qubit q;`,
			tokens: []string{
				"OPENQASM", "3.0", ";",
				"qubit", "q", ";",
			},
		},
		{
			name: "incompleteRegister",
			text: `qubit[ q;`,
			tokens: []string{
				"qubit", "[", "q", ";",
			},
		},
	}

	for _, c := range cases {
		tokens := parser.Lex(c.text)
		if len(tokens) != len(c.tokens) {
			t.Errorf("%s: got=%d, want=%d", c.name, len(tokens), len(c.tokens))
			continue
		}

		for i, token := range tokens {
			if token.GetText() != c.tokens[i] {
				t.Errorf("%s: got=%q, want=%q", c.name, token.GetText(), c.tokens[i])
			}
		}
	}
}

func TestLexWithError(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "declaration",
			text: "qubit q;",
			want: []string{"qubit", "q", ";"},
		},
		{
			name: "incompleteRegister",
			text: "qubit[ q;",
			want: []string{"qubit", "[", "q", ";"},
		},
	}

	for _, c := range cases {
		tokens, err := parser.LexWithError(c.text)
		if err != nil {
			t.Errorf("%s: LexWithError(%q): %v", c.name, c.text, err)
			continue
		}

		var got []string
		for _, token := range tokens {
			got = append(got, token.GetText())
		}

		if !slices.Equal(got, c.want) {
			t.Errorf("%s: LexWithError(%q) = %q, want %q", c.name, c.text, got, c.want)
		}
	}
}

func TestLexWithError_syntaxError(t *testing.T) {
	type want struct {
		Line   int
		Column int
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "invalidTokenAfterDeclaration",
			text: "qubit q; ?",
			want: want{
				Line:   1,
				Column: 9,
			},
		},
		{
			name: "firstOfMultipleErrors",
			text: "qubit q;\n? ?",
			want: want{
				Line:   2,
				Column: 0,
			},
		},
	}

	for _, c := range cases {
		tokens, err := parser.LexWithError(c.text)
		var syntaxErr *listener.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Errorf("%s: LexWithError(%q) error = %v, want *listener.SyntaxError", c.name, c.text, err)
			continue
		}

		if syntaxErr.Line != c.want.Line || syntaxErr.Column != c.want.Column {
			t.Errorf("%s: LexWithError(%q) position = %d:%d, want %d:%d", c.name, c.text, syntaxErr.Line, syntaxErr.Column, c.want.Line, c.want.Column)
		}

		if tokens != nil {
			t.Errorf("%s: LexWithError(%q) returned %d tokens, want nil", c.name, c.text, len(tokens))
		}
	}
}
