package main_test

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	qasm "github.com/itsubaki/qasm"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
)

func TestRunREPL(t *testing.T) {
	cases := []struct {
		name            string
		input           string
		includeStdgates bool
		want            string
	}{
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
		{
			name:  "empty line",
			input: "  \n:q\n",
			want:  "qasm> OPENQASM 3.0;\nqasm> qasm> ",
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

func TestRunREPL_print(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "state and environment",
			input: "qubit q; int n = 2;\n:print\n:q\n",
			want: []string{
				"--- STATE ---\n[0] ( 1.0000 0.0000i): 1.0000",
				"--- ENVIRONMENT ---",
				"variable  : map[n:2]",
				"qubit     : map[q:0]",
			},
		},
		{
			name:  "reset clears variables",
			input: "int n = 2;\n:reset\n:p\n:q\n",
			want: []string{
				"variable  : map[]",
			},
		},
		{
			name:  "continue after compile error",
			input: "int n = 2;\nmissing = 1;\nn += 1;\n:p\n:q\n",
			want: []string{
				`undefined "missing"`,
				"variable  : map[n:3]",
			},
		},
		{
			name:  "roll back failed execution and reuse declaration",
			input: "int n = 2;\nn = 7; int pending = 1 / 0;\nint pending = 5;\n:p\n:q\n",
			want: []string{
				"division by zero",
				"variable  : map[n:2 pending:5]",
			},
		},
	}

	for _, c := range cases {
		var out strings.Builder
		qasm.RunREPL(strings.NewReader(c.input), &out, nil, false)

		for _, want := range c.want {
			if got := out.String(); !strings.Contains(got, want) {
				t.Errorf("%s: RunREPL(%q) = %q, want containing %q", c.name, c.input, got, want)
			}
		}
	}
}

func TestRunREPL_readError(t *testing.T) {
	var out strings.Builder
	err := errors.New("input unavailable")
	qasm.RunREPL(iotest.ErrReader(err), &out, nil, false)

	if got := out.String(); !strings.Contains(got, err.Error()) {
		t.Errorf("RunREPL output = %q, want read error containing %q", got, err)
	}
}

func TestTranspile(t *testing.T) {
	type want struct {
		calls int
		gates int
		loops int
	}

	// The h calls cancel before lowering. Only after expanding the loop
	// can the optimizer remove U(0, 0, 0).
	cases := []struct {
		name     string
		optimize bool
		lower    bool
		want     want
	}{
		{
			name:     "unchanged",
			optimize: false,
			lower:    false,
			want: want{
				calls: 2,
				gates: 0,
				loops: 1,
			},
		},
		{
			name:     "cancel h calls",
			optimize: true,
			lower:    false,
			want: want{
				calls: 0,
				gates: 0,
				loops: 1,
			},
		},
		{
			name:     "expand loop",
			optimize: false,
			lower:    true,
			want: want{
				calls: 0,
				gates: 4,
				loops: 0,
			},
		},
		{
			name:     "cancel calls and remove expanded identity",
			optimize: true,
			lower:    true,
			want: want{
				calls: 0,
				gates: 1,
				loops: 0,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(`
				include "stdgates.inc";
				qubit q;
				h q;
				h q;
				for int i in [0:1] { U(i, 0, 0) q; }
			`, compiler.WithFileIncludes(false))
			if err != nil {
				t.Fatalf("compiler.Compile: %v", err)
			}

			transpiled, err := qasm.Transpile(circuit, c.optimize, c.lower)
			if err != nil {
				t.Fatalf("Transpile(optimize=%t, lower=%t): %v", c.optimize, c.lower, err)
			}

			var got want
			for _, op := range transpiled.Ops {
				switch op.(type) {
				case *ir.GateCall:
					got.calls++
				case *ir.Gate:
					got.gates++
				case *ir.For:
					got.loops++
				}
			}

			if got != c.want {
				t.Errorf("Transpile(optimize=%t, lower=%t) operations = %+v, want %+v", c.optimize, c.lower, got, c.want)
			}
		})
	}
}

func TestTranspile_dynamic(t *testing.T) {
	cases := []struct {
		name  string
		lower bool
		want  error
	}{
		{
			name:  "preserve measurement feedback",
			lower: false,
			want:  nil,
		},
		{
			name:  "reject static lowering of measurement feedback",
			lower: true,
			want:  lowering.ErrNotStatic,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile("qubit q; bit b; b = measure q; if (b) { reset q; }")
			if err != nil {
				t.Fatalf("compiler.Compile: %v", err)
			}

			if _, err := qasm.Transpile(circuit, true, c.lower); !errors.Is(err, c.want) {
				t.Errorf("Transpile(optimize=true, lower=%t) error = %v, want %v", c.lower, err, c.want)
			}
		})
	}
}

func TestLoweringPass(t *testing.T) {
	cases := []struct {
		name    string
		options []lowering.Option
		want    error
	}{
		{
			name:    "missing input",
			options: nil,
			want:    lowering.ErrNotStatic,
		},
		{
			name: "resolve input",
			options: []lowering.Option{
				lowering.WithInputs(map[string]any{"theta": 1.0}),
			},
			want: nil,
		},
		{
			name: "apply step limit after supplying input",
			options: []lowering.Option{
				lowering.WithInputs(map[string]any{"theta": 1.0}),
				lowering.WithMaxSteps(1),
			},
			want: lowering.ErrStepLimit,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile("input float theta; qubit q; U(theta, 0, 0) q;")
			if err != nil {
				t.Fatalf("compiler.Compile: %v", err)
			}

			pass := qasm.LoweringPass(c.options...)
			if _, err := pass(circuit); !errors.Is(err, c.want) {
				t.Errorf("LoweringPass error = %v, want %v", err, c.want)
			}
		})
	}
}
