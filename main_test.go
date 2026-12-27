package main_test

import (
	"errors"
	"strings"
	"testing"

	qasm "github.com/itsubaki/qasm"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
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
	}

	for _, c := range cases {
		var out strings.Builder
		qasm.RunREPL(strings.NewReader(c.input), &out, nil, c.includeStdgates)
		if got := out.String(); got != c.want {
			t.Errorf("%s: got=%q, want=%q", c.name, got, c.want)
		}
	}
}

func TestPrepare(t *testing.T) {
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

func TestPrepare_dynamic(t *testing.T) {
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

func TestVerbose_measurements(t *testing.T) {
	const source = `
		include "stdgates.inc";
		qubit q; x q;
		bit m = measure q;
		bit[1] a;
		a[0] = measure q;
	`

	cases := []struct {
		name  string
		lower bool
	}{
		{
			name:  "direct",
			lower: false,
		},
		{
			name:  "lowered",
			lower: true,
		},
	}
	want := []string{
		"bit       : map[m:true]",
		"bit[]     : map[a:[true]]",
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(source)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}

			input, err := qasm.Transpile(circuit, false, c.lower)
			if err != nil {
				t.Fatalf("Transpile(lower=%v): %v", c.lower, err)
			}

			result, err := executor.Execute(input)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}

			var out strings.Builder
			qasm.Verbose(&out, result, input.Ops)
			got := out.String()
			for _, line := range want {
				if !strings.Contains(got, line) {
					t.Errorf("Verbose() = %q, want substring %q", got, line)
				}
			}
		})
	}
}
