package optimizer_test

import (
	"math/cmplx"
	"reflect"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestCancelStaticCalls(t *testing.T) {
	cases := []callCase{
		prepareCallCase(t, callCase{
			name:   "standardHadamard",
			source: `include "stdgates.inc"; qubit q; h q; h q;`,
		}),
		prepareCallCase(t, callCase{
			name:   "standardHadamardOne",
			source: `include "stdgates.inc"; qubit q; x q; h q; h q;`,
			want:   1,
		}),
		prepareCallCase(t, callCase{
			name:   "unknownConstant",
			source: `const float theta = sin(0.5); gate custom a { U(theta, 0, 0) a; } qubit q; custom q; custom q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "nearHadamard",
			source: `gate custom a { U(pi/2+0.01, 0, pi) a; gphase(-pi/4); } qubit q; custom q; custom q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "hardwareAllocation",
			source: `include "stdgates.inc"; h $0; h $0;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "reset",
			source: `include "stdgates.inc"; qubit q; h q; reset q; h q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "standardPaulis",
			source: `include "stdgates.inc"; qubit q; x q; x q; y q; y q;`,
		}),
		prepareCallCase(t, callCase{
			name:   "renamedDefinition",
			source: `gate custom a { U(pi/2, 0, pi) a; gphase(-pi/4); } qubit q; custom q; custom q;`,
		}),
		prepareCallCase(t, callCase{
			name:   "aliasDefinition",
			source: `include "stdgates.inc"; gate custom a { h a; } qubit q; custom q; custom q;`,
		}),
		prepareCallCase(t, callCase{
			name:   "indexedQubit",
			source: `include "stdgates.inc"; qubit[2] q; h q[1]; h q[1];`,
		}),
		prepareCallCase(t, callCase{
			name:   "constantIndex",
			source: `include "stdgates.inc"; const int i = 1; qubit[2] q; h q[i]; h q[i];`,
		}),
		prepareCallCase(t, callCase{
			name:   "customZ",
			source: `gate custom a { U(0, 0, pi) a; } qubit q; custom q; custom q;`,
		}),
		prepareCallCase(t, callCase{
			name:   "differentMeaningSameName",
			source: `gate h a { U(pi/3, 0, 0) a; } qubit q; h q; h q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "globalPhase",
			source: `gate h a { U(pi/2, 0, pi) a; } qubit q; h q; h q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "differentOperands",
			source: `include "stdgates.inc"; qubit[2] q; h q[0]; h q[1];`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "dynamicIndex",
			source: `include "stdgates.inc"; int i = 0; qubit[2] q; h q[i]; h q[i];`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "broadcast",
			source: `include "stdgates.inc"; qubit[2] q; h q; h q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "aliasOperand",
			source: `include "stdgates.inc"; qubit[2] q; let a = q[0]; h a; h a;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "barrier",
			source: `include "stdgates.inc"; qubit q; h q; barrier q; h q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "measurement",
			source: `include "stdgates.inc"; qubit q; h q; bit b = measure q; h q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "modifiedCall",
			source: `include "stdgates.inc"; qubit q; pow(0.5) @ x q; pow(0.5) @ x q;`,
			want:   2,
		}),
		prepareCallCase(t, callCase{
			name:   "nestedScope",
			source: `include "stdgates.inc"; qubit q; { h q; h q; }`,
			want:   0,
		}),
		prepareCallCase(t, callCase{
			name:   "quantumParameterShadowsPi",
			source: `include "stdgates.inc"; gate custom(pi) a { U(pi, 0, 0) a; } qubit q; custom(0.25) q; custom(0.25) q;`,
			want:   2,
		}),
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.source)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		before, err := ir.Clone(circuit)
		if err != nil {
			t.Fatal(err)
		}

		optimized, err := optimizer.Optimize(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		var calls int
		for _, op := range optimized.Ops {
			if _, ok := op.(*ir.GateCall); ok {
				calls++
			}
		}

		if calls != c.want {
			t.Errorf("%s: calls=%d, want=%d", c.name, calls, c.want)
		}

		if !ir.Equal(circuit, before) {
			t.Errorf("%s: input changed", c.name)
		}

		// Optimize the already optimized circuit again and check that it remains unchanged.
		again, err := optimizer.Optimize(optimized)
		if err != nil {
			t.Fatal(err)
		}

		if !ir.Equal(optimized, again) {
			t.Errorf("%s: not idempotent", c.name)
		}

		got, err := executor.Execute(optimized, executor.WithRand(func() float64 { return 0.25 }))
		if err != nil {
			t.Fatalf("%s: optimized: %v", c.name, err)
		}

		if !reflect.DeepEqual(got.Variables, c.wantResult.Variables) || !reflect.DeepEqual(got.Clbits, c.wantResult.Clbits) ||
			!reflect.DeepEqual(got.Qubits, c.wantResult.Qubits) {
			t.Errorf("%s: bindings changed", c.name)
		}

		if len(got.Q.Amplitude()) != len(c.wantResult.Q.Amplitude()) {
			t.Fatalf("%s: state dimensions changed", c.name)
		}

		for i, amplitude := range got.Q.Amplitude() {
			if cmplx.Abs(amplitude-c.wantResult.Q.Amplitude()[i]) > 1e-12 {
				t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, amplitude, c.wantResult.Q.Amplitude()[i])
			}
		}
	}
}

type callCase struct {
	name       string
	source     string
	want       int
	wantResult *executor.Result
}

func prepareCallCase(t *testing.T, c callCase) callCase {
	t.Helper()

	circuit, err := compiler.Compile(c.source)
	if err != nil {
		t.Fatalf("%s: %v", c.name, err)
	}

	result, err := executor.Execute(circuit, executor.WithRand(func() float64 { return 0.25 }))
	if err != nil {
		t.Fatalf("%s: original: %v", c.name, err)
	}

	c.wantResult = result

	return c
}
