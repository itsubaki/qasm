package resolver_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg/internal/resolver"
)

func ExampleResolve() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		qubit[3] q;
		for int i in [2:-1:0] {
			h q[i];
		}
	`)
	if err != nil {
		panic(err)
	}

	result, err := resolver.Resolve(circuit)
	if err != nil {
		panic(err)
	}

	for _, op := range result.Ops {
		fmt.Println(op.QubitIDs())
	}

	// Output:
	// [2]
	// [1]
	// [0]
}

func TestResolve(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "maskedModBit",
			text: `uint[4] v=5; uint[4] w=2; if((mod(v,w) & uint[4](3))[3]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "nestedAngleShift",
			text: `angle v=pi/2; if(((v/v)<<uint[3](1))[62]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "slicedBitMask",
			text: `bit[4] v="1010"; if(((~v) & "0101")[1:3][0]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "intIntLeftShiftIndex",
			text: `int[64] a=4; int[4] b=1; if((a<<b)[60]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "intIntRightShiftIndex",
			text: `int[64] a=4; int[4] b=1; if((a>>b)[62]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "intUintLeftShiftIndex",
			text: `int[64] a=4; uint[4] b=1; if((a<<b)[60]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "intUintRightShiftIndex",
			text: `int[64] a=4; uint[4] b=1; if((a>>b)[62]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "uintIntLeftShiftIndex",
			text: `uint[64] a=4; int[4] b=1; if((a<<b)[60]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "uintIntRightShiftIndex",
			text: `uint[64] a=4; int[4] b=1; if((a>>b)[62]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "uintUintLeftShiftIndex",
			text: `uint[64] a=4; uint[4] b=1; if((a<<b)[60]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "uintUintRightShiftIndex",
			text: `uint[64] a=4; uint[4] b=1; if((a>>b)[62]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "defaultAngleQuotientIndex",
			text: `angle a=pi/2; if((a/a)[63]){x q;}`,
			want: []string{"x"},
		},
		{
			name: "selectedBranch",
			text: `int i=0; i+=1; if (i==1) { h q; } else { x q; }`,
			want: []string{"h"},
		},
		{
			name: "emptyRange",
			text: `for int i in [1:0] { h q; } x q;`,
			want: []string{"x"},
		},
		{
			name: "nestedShadow",
			text: `int i=1; for int i in [0:0] { if(i==0){ x q; } } if(i==1){ h q; }`,
			want: []string{"x", "h"},
		},
		{
			name: "noMatchingCase",
			text: `switch(2){case 1{ x q; }} h q;`,
			want: []string{"h"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(`include "stdgates.inc"; qubit q; ` + c.text)
			if err != nil {
				t.Fatalf("Compile(%q): %v", c.text, err)
			}

			result, err := resolver.Resolve(circuit)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", c.text, err)
			}

			var got []string
			for i, op := range result.Ops {
				gate, ok := op.(*ir.Gate)
				if !ok {
					t.Fatalf("Resolve(%q).Ops[%d] = %T, want *ir.Gate", c.text, i, op)
				}

				got = append(got, gate.Name)
			}

			if !slices.Equal(got, c.want) {
				t.Errorf("Resolve(%q) gates = %v, want %v", c.text, got, c.want)
			}
		})
	}
}

func TestResolve_invalidAssignment(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		constant bool
		input    bool
		want     string
	}{
		{
			name: "compoundMeasurementInvalidatesBit",
			text: `qubit q; bit b=1; b^=measure q; if(b){reset q;}`,
			want: "not statically known",
		},
		{
			name:     "constantMeasurement",
			constant: true,
			text:     `bit b=0; qubit q; b=measure q;`,
			want:     "cannot assign",
		},
		{
			name:  "inputMeasurement",
			input: true,
			text:  `bit[2] b; qubit q; b[0]=measure q;`,
			want:  "cannot assign",
		},
		{
			name:  "inputAssignment",
			input: true,
			text:  `int n; n+=1;`,
			want:  "cannot assign",
		},
		{
			name: "dynamicCell",
			text: `input int n; array[int,2] a; a[n]=1;`,
			want: "static scalar indices",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(c.text)
			if err != nil {
				t.Fatalf("Compile(%q): %v", c.text, err)
			}

			// The compiler rejects these writes. An IR producer can still supply them.
			if c.constant || c.input {
				decl := circuit.Ops[0].(*ir.Declaration)
				decl.Constant = c.constant
				decl.Input = c.input
			}

			got, err := resolver.Resolve(circuit)
			if got != nil {
				t.Errorf("Resolve(%q) = %v, want nil", c.text, got)
			}

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Resolve(%q) error = %v, want error containing %q", c.text, err, c.want)
			}
		})
	}
}
