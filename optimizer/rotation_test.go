package optimizer_test

import (
	"fmt"
	"math"
	"math/cmplx"
	"reflect"
	"slices"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func ExampleOptimize_staticRotations() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		qubit q;
		rx(0.25) q;
		rx(0.5) q;
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	optimized, err := optimizer.Optimize(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	for _, op := range optimized.Ops {
		if call, ok := op.(*ir.GateCall); ok {
			fmt.Println(call.Name, call.Params[0].(*ir.Literal).Value)
		}
	}

	// Output:
	// rx 0.75
}

func TestOptimize_mergeStaticRotations(t *testing.T) {
	type want struct {
		Calls  int
		Angle  float64
		Merged bool
	}

	cases := []struct {
		name   string
		source string
		want   want
	}{
		{
			name:   "large merged phase",
			source: `include "stdgates.inc"; qubit q; h q; p(5e15) q; p(5e15) q; h q;`,
			want: want{
				Calls: 3,
			},
		},
		{
			name:   "rounded intermediate in custom gate",
			source: `include "stdgates.inc"; gate f(a) b { U(0,0,(a+1e17)-1e17) b; } qubit q; h q; f(5.0) q; f(5.0) q; h q;`,
			want: want{
				Calls: 4,
			},
		},
		{
			name:   "preserve small rotation between large angles",
			source: `include "stdgates.inc"; qubit q; ry(1e17) q; ry(pi) q; ry(-1e17) q;`,
			want: want{
				Calls: 3,
			},
		},
		{
			name:   "rx",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; rx(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "ry",
			source: `include "stdgates.inc"; qubit q; ry(0.25) q; ry(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "rz",
			source: `include "stdgates.inc"; qubit q; rz(0.25) q; rz(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "phaseAlias",
			source: `include "stdgates.inc"; qubit q; phase(0.25) q; phase(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "u1Alias",
			source: `include "stdgates.inc"; qubit q; u1(0.25) q; u1(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "renamedDefinition",
			source: `gate custom(a) q { U(a, 0, 0) q; gphase(-a/2); } qubit q; custom(0.25) q; custom(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "parameterAlias",
			source: `include "stdgates.inc"; gate custom(b) q { rx(b) q; } qubit q; custom(0.25) q; custom(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "constantAngle",
			source: `include "stdgates.inc"; const float a = 0.25; qubit q; rx(a) q; rx(0.5) q;`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "chain",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; rx(0.5) q; rx(0.25) q;`,
			want: want{
				Calls:  1,
				Angle:  1,
				Merged: true,
			},
		},
		{
			name:   "phasePreserved",
			source: `include "stdgates.inc"; qubit q; rx(pi) q; rx(pi) q;`,
			want: want{
				Calls:  1,
				Angle:  2 * math.Pi,
				Merged: true,
			},
		},
		{
			name:   "superposition",
			source: `include "stdgates.inc"; qubit q; h q; rz(0.25) q; rz(0.5) q;`,
			want: want{
				Calls:  2,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "differentAxes",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; ry(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "indexedQubit",
			source: `include "stdgates.inc"; qubit[2] q; rx(0.25) q[1]; rx(0.5) q[1];`,
			want: want{
				Calls:  1,
				Angle:  0.75,
				Merged: true,
			},
		},
		{
			name:   "differentQubits",
			source: `include "stdgates.inc"; qubit[2] q; rx(0.25) q[0]; rx(0.5) q[1];`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "angleOverflow",
			source: `include "stdgates.inc"; qubit q; rx(1e308) q; rx(1e308) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "parameterIndependentDefinition",
			source: `include "stdgates.inc"; gate custom(a) q { rx(0.25) q; } qubit q; custom(0.25) q; custom(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "nonlinearDefinition",
			source: `gate rx(a) q { U(a*a, 0, 0) q; gphase(-a*a/2); } qubit q; rx(0.25) q; rx(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "extraPhase",
			source: `gate custom(a) q { U(a, 0, 0) q; gphase(-a/2+0.1); } qubit q; custom(0.25) q; custom(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "dynamicInput",
			source: `include "stdgates.inc"; input float a; qubit q; rx(a) q; rx(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "sideEffects",
			source: `include "stdgates.inc"; int n = 0; def f() -> float { n += 1; return 0.25; } qubit q; rx(f()) q; rx(f()) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "barrier",
			source: `include "stdgates.inc"; qubit q; rx(0.25) q; barrier q; rx(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "broadcast",
			source: `include "stdgates.inc"; qubit[2] q; rx(0.25) q; rx(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
		{
			name:   "fractionalPower",
			source: `include "stdgates.inc"; qubit q; pow(0.5) @ rx(0.25) q; pow(0.5) @ rx(0.5) q;`,
			want: want{
				Calls: 2,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(c.source)
			if err != nil {
				t.Fatalf("compiler.Compile: %v", err)
			}

			before, err := ir.Clone(circuit)
			if err != nil {
				t.Fatalf("ir.Clone: %v", err)
			}

			optimized, err := optimizer.Optimize(circuit)
			if err != nil {
				t.Fatalf("optimizer.Optimize: %v", err)
			}

			var calls int
			var last *ir.GateCall
			for _, op := range optimized.Ops {
				if call, ok := op.(*ir.GateCall); ok {
					calls++
					last = call
				}
			}

			if calls != c.want.Calls {
				t.Errorf("calls=%d, want=%d", calls, c.want.Calls)
			}

			if c.want.Merged {
				if last == nil || len(last.Params) != 1 {
					t.Fatal("missing merged call")
				}

				if angle, ok := last.Params[0].(*ir.Literal); !ok || angle.Value != c.want.Angle {
					t.Errorf("angle=%v, want=%v", angle, c.want.Angle)
				}
			}

			if !ir.Equal(circuit, before) {
				t.Error("input changed")
			}

			// Optimize the already optimized circuit again and check that it remains unchanged.
			again, err := optimizer.Optimize(optimized)
			if err != nil {
				t.Fatalf("optimizer.Optimize: %v", err)
			}

			if !ir.Equal(optimized, again) {
				t.Error("not idempotent")
			}

			// Check both basis inputs, preserving global phase as well as probability.
			for basis := range 2 {
				original, err := ir.Clone(before)
				if err != nil {
					t.Fatalf("ir.Clone: %v", err)
				}

				updated, err := ir.Clone(optimized)
				if err != nil {
					t.Fatalf("ir.Clone: %v", err)
				}

				if basis == 1 {
					for _, circuit := range []*ir.Circuit{original, updated} {
						for i, op := range circuit.Ops {
							if declaration, ok := op.(*ir.Declaration); !ok || declaration.Name != "q" {
								continue
							}

							// U(pi, 0, pi) changes the basis; its phase is identical on both paths.
							prepare := &ir.GateCall{
								Name: "U",
								Params: []ir.Expr{
									&ir.Literal{
										Value: math.Pi,
									},
									&ir.Literal{
										Value: int64(0),
									},
									&ir.Literal{
										Value: math.Pi,
									},
								},
								Operands: []ir.Expr{
									&ir.Identifier{
										Name: "q",
									},
								},
							}

							circuit.Ops = slices.Insert(circuit.Ops, i+1, ir.Op(prepare))
							break
						}
					}
				}

				direct, err := executor.Execute(original, executor.WithInputs(map[string]any{
					"a": 0.25,
				}))
				if err != nil {
					t.Fatalf("original: %v", err)
				}

				got, err := executor.Execute(updated, executor.WithInputs(map[string]any{
					"a": 0.25,
				}))
				if err != nil {
					t.Fatalf("optimized: %v", err)
				}

				if !reflect.DeepEqual(got.Variables, direct.Variables) || !reflect.DeepEqual(got.Qubits, direct.Qubits) {
					t.Error("bindings changed")
				}

				if len(got.Q.Amplitude()) != len(direct.Q.Amplitude()) {
					t.Fatal("state dimensions changed")
				}

				for i, amplitude := range got.Q.Amplitude() {
					if cmplx.Abs(amplitude-direct.Q.Amplitude()[i]) > 1e-12 {
						t.Errorf("amplitude[%d]=%v, want=%v", i, amplitude, direct.Q.Amplitude()[i])
					}
				}
			}
		})
	}
}
