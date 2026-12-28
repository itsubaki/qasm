package main_test

import (
	"strings"
	"testing"

	qasm "github.com/itsubaki/qasm"
)

func TestRunREPL(t *testing.T) {
	cases := []struct {
		name            string
		input           string
		includeStdgates bool
		want            string
	}{
		{
			name:  "longLineThenDeclaration",
			input: "//" + strings.Repeat("a", 66000) + "\nint n;\n:q\n",
			want:  "qasm> OPENQASM 3.0;\nqasm> qasm> qasm> ",
		},
		{
			name: "end of input",
			want: "qasm> OPENQASM 3.0;\nqasm> ",
		},
		{
			name:  "quit ignores remaining input",
			input: ":quit\ninvalid\n",
			want:  "qasm> OPENQASM 3.0;\nqasm> ",
		},
		{
			name:  "reset allows redeclaration",
			input: "int n;\n:reset\nint n;\n",
			want:  "qasm> OPENQASM 3.0;\nqasm> qasm> qasm> qasm> ",
		},
		{
			name:            "standard gates survive reset",
			includeStdgates: true,
			input:           ":r\nqubit q;\nh q;\n:q\n",
			want:            "qasm> OPENQASM 3.0;\nqasm> include \"stdgates.inc\";\nqasm> qasm> qasm> qasm> ",
		},
	}

	for _, c := range cases {
		var out strings.Builder
		qasm.RunREPL(strings.NewReader(c.input), &out, nil, c.includeStdgates)
		if got := out.String(); got != c.want {
			t.Errorf("%s: got=%q, want=%q", c.name, got, c.want)
		}
	}
}
