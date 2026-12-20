package parser_test

import (
	"fmt"
	"testing"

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
