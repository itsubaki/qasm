package emitter_test

import (
	"fmt"
	"math/cmplx"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/emitter"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/lowering"
	"github.com/itsubaki/qasm/optimizer"
)

func ExampleEmit() {
	circuit, err := compiler.Compile(
		`include "stdgates.inc"; qubit q; h q; h q; x q;`,
		compiler.WithFileIncludes(false),
	)
	if err != nil {
		fmt.Println(err)
		return
	}

	optimized, err := optimizer.Optimize(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	source, err := emitter.Emit(optimized)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Print(source)

	// Output:
	// OPENQASM 3.0;
	// include "stdgates.inc";
	// qubit q;
	// x q;
}

func TestEmit(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name:    "empty",
			circuit: &ir.Circuit{},
			want:    "OPENQASM 3.0;\n",
		},
		{
			name: "primitive on second wire",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{}, {}},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "x",
						Qubits: []ir.Qubit{1},
					},
				},
			},
			want: `OPENQASM 3.0;
include "stdgates.inc";
qubit[2] q;
x q[1];
`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := emitter.Emit(c.circuit)
			if err != nil {
				t.Fatalf("emitter.Emit: %v", err)
			}

			if got != c.want {
				t.Errorf("emitter.Emit = %q, want %q", got, c.want)
			}

			if _, err := compiler.Compile(got, compiler.WithFileIncludes(false)); err != nil {
				t.Errorf("compiler.Compile(output): %v\n%s", err, got)
			}
		})
	}
}

func TestEmit_roundTrip(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{
			name: "64-bit integer boundaries",
			source: `OPENQASM 3.0; int[64] low = -9223372036854775808;
				uint[64] high = 0xffff_ffff_ffff_ffff;`,
		},
		{
			name:   "standard gates and controls",
			source: `OPENQASM 3.1; include "stdgates.inc"; qubit[2] q; h q; ctrl @ x q[0], q[1];`,
		},
		{
			name:   "custom gate and measurement feedback",
			source: `OPENQASM 3.0; gate x a { U(0,0,0) a; } qubit q; x q; bit b = measure q; if (b) { reset q; } else { barrier q; }`,
		},
		{
			name: "array parameter and control flow",
			source: `OPENQASM 3.0; def f(readonly array[int, #dim=1] a) -> int { return a[0]; }
				array[int, 2] v = {1,2}; int n = f(v); while (n < 3) { n += 1; }
				switch (n) { case 1, 2 { n = 0; } default { n = 1; } }`,
		},
		{
			name: "aliases and slices",
			source: `OPENQASM 3.0; qubit[4] q; let a = q[0:1] ++ q[2:3]; bit[2] b = "01";
				for int i in [0:2:3] { U(float(i), 1.0, -pi/2) a[i]; } b = measure q[0:1];`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			original, err := compiler.Compile(c.source, compiler.WithFileIncludes(false))
			if err != nil {
				t.Fatalf("compiler.Compile(input): %v", err)
			}

			source, err := emitter.Emit(original)
			if err != nil {
				t.Fatalf("emitter.Emit: %v", err)
			}

			got, err := compiler.Compile(source, compiler.WithFileIncludes(false))
			if err != nil {
				t.Fatalf("compiler.Compile(output): %v\n%s", err, source)
			}

			if !ir.Equal(got, original) {
				t.Errorf("emitter.Emit changed IR after recompilation\noutput: %s\ninput: %s", source, c.source)
			}
		})
	}
}

func TestEmit_lowered(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{
			name:   "Bell state",
			source: `include "stdgates.inc"; qubit[2] q; h q[0]; cx q[0],q[1]; barrier q;`,
		},
		{
			name: "controlled and inverse specialized gates",
			source: `gate custom(t) a { U(t,0,0) a; gphase(t/3); }
				qubit[2] q; U(pi/2,0,0) q[0]; ctrl @ custom(1.25) q[0], q[1];
				inv @ custom(0.75) q[1]; custom(1.25) q[0];`,
		},
		{
			name:   "measurement and reset",
			source: `qubit[2] q; bit[2] c; U(pi,0,pi) q[0]; c = measure q; reset q; measure q;`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			original, err := compiler.Compile(c.source, compiler.WithFileIncludes(false))
			if err != nil {
				t.Fatalf("compiler.Compile(input): %v", err)
			}

			want, err := executor.Execute(original)
			if err != nil {
				t.Fatalf("executor.Execute(input): %v", err)
			}

			resolved, err := lowering.Lower(original)
			if err != nil {
				t.Fatalf("lowering.Lower: %v", err)
			}

			source, err := emitter.Emit(resolved)
			if err != nil {
				t.Fatalf("emitter.Emit: %v", err)
			}

			circuit, err := compiler.Compile(source, compiler.WithFileIncludes(false))
			if err != nil {
				t.Fatalf("compiler.Compile(output): %v\n%s", err, source)
			}

			got, err := executor.Execute(circuit)
			if err != nil {
				t.Fatalf("executor.Execute(output): %v\n%s", err, source)
			}

			if !slices.EqualFunc(got.Q.Amplitude(), want.Q.Amplitude(), func(a, b complex128) bool {
				return cmplx.Abs(a-b) < 1e-12
			}) {
				t.Errorf("amplitudes after emitter.Emit = %v, want %v\n%s", got.Q.Amplitude(), want.Q.Amplitude(), source)
			}

			if !slices.Equal(got.Clbits["c"], want.Clbits["c"]) {
				t.Errorf("c after emitter.Emit = %v, want %v\n%s", got.Clbits["c"], want.Clbits["c"], source)
			}
		})
	}
}

func TestEmit_nilCircuit(t *testing.T) {
	got, err := emitter.Emit(nil)
	if err == nil || got != "" {
		t.Errorf("emitter.Emit(nil) = %q, %v, want empty source and an error", got, err)
	}
}
