// Package qa tests contracts across OpenQASM processing phases.
package qa

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/formatter"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/parser"
	"github.com/itsubaki/qasm/svg"
)

func checkIR(t *testing.T, src string, allowFiles bool) (*ir.Circuit, *ir.Circuit) {
	t.Helper()
	formatted, err := formatter.Format(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}

	again, err := formatter.Format(formatted)
	if err != nil || again != formatted {
		t.Fatalf("unstable: %q -> %q: %v", formatted, again, err)
	}

	compile := func(s string) *ir.Circuit {
		t.Helper()
		c, err := compiler.Compile(s, compiler.WithFileIncludes(allowFiles))
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}

		return c
	}

	c := compile(src)
	copyIR, err := ir.Clone(c)
	if err != nil || !ir.Equal(c, copyIR) || !ir.Equal(c, compile(formatted)) {
		t.Fatalf("IR changed: %s -> %s: %v", src, formatted, err)
	}

	return c, copyIR
}

func checkProgram(t *testing.T, src string, want uint) {
	t.Helper()

	c, copyIR := checkIR(t, src, false)
	opts := []executor.Option{
		executor.WithMaxSteps(512),
		executor.WithMaxQubits(4),
		executor.WithRand(func() float64 { return 0.5 }),
	}

	session := executor.NewSession(opts...)
	for _, run := range []func(*ir.Circuit) (*executor.Result, error){
		func(c *ir.Circuit) (*executor.Result, error) {
			return executor.Execute(c, opts...)
		}, session.Execute,
	} {
		result, err := run(c)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}

		if got := result.Variables["answer"]; got != want {
			t.Fatalf("%s: got %v (%T), want %d", src, got, got, want)
		}

		if !ir.Equal(c, copyIR) {
			t.Fatalf("execution mutated IR: %s", src)
		}
	}
}

func TestConformance(t *testing.T) {
	checkProgram(t, `def f(mutable array[int,2] a){a[0]=7;} array[int,3] v={1,2,3}; f(v[1:2][1:-1:0]); uint answer=uint(v[2]);`, 7)
	checkProgram(t, `def f(mutable array[bit,2] a){a[0]=1;} bit[2] v="00"; f(v[{1,0}]); uint answer=uint(v);`, 1)
	checkProgram(t, `def f(mutable array[bit,2] a){a[0]=1;} array[bit[2],1] v={"00"}; f(v[0][{1,0}]); uint answer=uint(v[0]);`, 1)

	checkProgram(t, `def setFirst(mutable array[bit,2] a){a[0]=1;} bit[3] v="000"; setFirst(v[1:2]); uint answer=uint(v);`, 2)
	checkProgram(t, `def setFirst(mutable array[bit,2] a){a[0]=1;} array[bit[2],1] v={"00"}; setFirst(v[0]); uint answer=uint(v[0]);`, 2)
	checkProgram(t, `def setFirst(mutable array[int,2] a){a[0]=7;} array[int,2,2] v; setFirst(v[1]); uint answer=uint(v[1,0]);`, 7)

	checkProgram(t, `def setFirst(mutable array[int,2] a){a[0]=7;} array[int,3] a={1,2,3}; setFirst(a[1:2]); uint answer=uint(a[1]);`, 7)
	checkProgram(t, `def first(readonly array[int,2] a)->int{return a[0];} array[int,2] a={3,4}; uint answer=uint(first(array[int,2](a)));`, 3)

	checkProgram(t, `include 'stdgates.inc'; qubit q; x q; bit b=measure q; uint answer=uint(b);`, 1)

	for _, version := range []string{"", "OPENQASM 3;", "OPENQASM 3.0;", "OPENQASM 3.1;"} {
		checkProgram(t, version+`bit[2] b="00"; b[0]=true; uint[2] answer=uint[2](b);`, 2)
	}

	checkProgram(t, `include "stdgates.inc"; qubit[3] q; x q; inv @ x q[1]; bit[3] b=measure q; uint[3] answer=uint[3](b);`, 5)
	checkProgram(t, `array[int,3] a={1,2,4}; int n=0; for int i in [2:-1:0] { if(i==1){continue;} n+=a[i]; } uint answer=uint(n);`, 5)
	for _, tc := range []struct {
		src   string
		phase string
	}{
		{"int x = ;", "syntax"}, {"OPENQASM 2.0;", "compile"}, {"int x=y;", "compile"},
		{"bit[2] b; b[-1]=true;", "execute"}, {"bit[2] b; b[2]=true;", "execute"}, {"for int i in [0:0:1] {}", "execute"},
		{"int n=2; uint[n] x;", "execute"},
		{
			src:   "if(true){output int n;}",
			phase: "compile",
		},
		{
			src:   "def f(){input int n;}",
			phase: "compile",
		},
	} {
		phase := "success"
		if _, err := parser.Parse(tc.src); err != nil {
			phase = "syntax"
		} else if c, err := compiler.Compile(tc.src); err != nil {
			phase = "compile"
		} else if _, err := executor.Execute(c, executor.WithMaxSteps(32)); err != nil {
			phase = "execute"
		}

		if phase != tc.phase {
			t.Errorf("%s: got %s, want %s", tc.src, phase, tc.phase)
		}
	}
}

// Generate a bounded statement list. The oracle updates a host integer in
// MSB-first order independently of the interpreter's register representation.
func program(width int, initial uint, operations []byte) (string, uint) {
	mask := uint(1)<<width - 1
	n := initial & mask
	var src strings.Builder
	fmt.Fprintf(&src, "const uint w=%d; bit[w] b=\"%0*b\";", width, width, n)
	for _, op := range operations {
		i := int(op>>3) % width
		if op>>3 == 31 {
			i = width - 1 // Exercise the last bit even for registers wider than 32.
		}

		bit := uint(1) << (width - 1 - i)
		switch op % 8 {
		case 0:
			fmt.Fprintf(&src, "b[%d]=true;", i)
			n |= bit
		case 1:
			fmt.Fprintf(&src, "b[%d]=false;", i)
			n &^= bit
		case 2:
			fmt.Fprintf(&src, "b=b<<%d;", i+1)
			n = n << (i + 1) & mask
		case 3:
			fmt.Fprintf(&src, "b=b>>%d;", i+1)
			n >>= i + 1
		case 4:
			src.WriteString("b=~b;")
			n ^= mask
		case 5:
			fmt.Fprintf(&src, "if(b[%d]){b[0]=true;}", i)
			if n&bit != 0 {
				n |= 1 << (width - 1)
			}
		case 6:
			fmt.Fprintf(&src, "b=b^\"%0*b\";", width, bit)
			n ^= bit
		case 7:
			src.WriteString("/* copy */ b=b[0:w-1];")
		}
	}

	src.WriteString("uint[w] answer=uint[w](b);")
	return src.String(), n
}

func TestRegisterProperties(t *testing.T) {
	for _, w := range []int{1, 2, 3, 7, 8, 16, 31, 32, 63, 64} {
		for first := range 8 {
			for last := range 8 {
				s, n := program(w, ^uint(0)/3, []byte{byte(first), byte(31<<3 | last)})
				checkProgram(t, s, n)
			}
		}
	}
}

func FuzzProgram(f *testing.F) {
	f.Add(uint8(0), uint64(1), []byte{0, 1, 2, 3, 4, 5, 6, 7})
	f.Add(uint8(7), uint64(170), []byte{57, 11, 5})
	f.Fuzz(func(t *testing.T, size uint8, initial uint64, ops []byte) {
		s, n := program(int(size%64)+1, uint(initial), ops[:min(len(ops), 12)])
		checkProgram(t, s, n)
	})
}

func TestFixtureRoundTrip(t *testing.T) {
	// bell.qasm includes a project-relative file. Only trusted fixtures may do so.
	t.Chdir("../..")
	for _, pattern := range []string{"testdata/*.qasm", "testdata/svg/*.qasm"} {
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("%s: no fixtures or invalid pattern: %v", pattern, err)
		}

		for _, path := range paths {
			t.Run(filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), func(t *testing.T) {
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}

				switch filepath.Base(path) {
				case "invalid_syntax.qasm":
					if _, err := formatter.Format(string(src)); err == nil {
						t.Fatal("accepted invalid syntax")
					}
				case "invalid.qasm":
					if _, err := parser.Parse(string(src)); err != nil {
						t.Fatal(err)
					}

					if _, err := compiler.Compile(string(src), compiler.WithFileIncludes(false)); err == nil {
						t.Fatal("accepted undefined name")
					}
				default:
					checkIR(t, string(src), filepath.ToSlash(path) == "testdata/bell.qasm")
				}
			})
		}
	}
}

func TestExecute_invalidDeclarations(t *testing.T) {
	cases := []struct {
		name string
		decl ir.Declaration
		want string
	}{
		{
			name: "initializedQubit",
			decl: ir.Declaration{
				Name: "q",
				Type: ir.Type{
					Kind: "qubit",
				},
				Value: &ir.Literal{
					Value: int64(1),
				},
			},
			want: "qubit declaration",
		},
		{
			name: "missingQuantumInput",
			decl: ir.Declaration{
				Name: "q",
				Type: ir.Type{
					Kind: "qubit",
				},
				Input: true,
			},
			want: "qubit declaration",
		},
		{
			name: "constantInputOverride",
			decl: ir.Declaration{
				Name: "a",
				Type: ir.Type{
					Kind: "int",
				},
				Input:    true,
				Constant: true,
				Value: &ir.Literal{
					Value: int64(1),
				},
			},
			want: "invalid declaration",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit := &ir.Circuit{
				Ops: []ir.Op{&c.decl},
			}

			inputs := map[string]any{
				"a": int64(5),
			}

			if _, err := executor.Execute(circuit, executor.WithInputs(inputs)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Execute(%+v) error = %v, want containing %q", c.decl, err, c.want)
			}

			if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("NewLayout(%+v) error = %v, want containing %q", c.decl, err, c.want)
			}
		})
	}
}

func TestExecute_staticErrors(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "mutableArraySet",
			text: `def f(mutable array[bit,2] a){} array[bit,2] v={0,0}; if(false){f(v[{0,1}]);}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "mutableArraySetAfterRange",
			text: `def f(mutable array[int,2] a){} def g(mutable array[int,2,2] x){f(x[0:1][{0,1}]);}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "mutableExtraArrayAxis",
			text: `def f(mutable array[int,2] a){} array[int,2] v; if(false){f(v[0:1,0:1]);}`,
			want: "too many array indices",
		},
		{
			name: "mutableExtraRegisterAxis",
			text: `def f(mutable array[bit,2] a){} bit[2] v="00"; if(false){f(v[0:1,0:1]);}`,
			want: "expected one register index",
		},
		{
			name: "mutableExtraAxisAfterRow",
			text: `def f(mutable array[int,2] a){} def g(mutable array[int,#dim=2] v){f(v[0][0:1,0:1]);}`,
			want: "too many array indices",
		},
		{
			name: "mutableSetAfterEnd",
			text: `def stop()->int{end;} def f(int n,mutable array[int,2] a){} array[int,2] v; f(stop(),v[{0,1}]);`,
			want: "arrays do not support set indexing",
		},
		{
			name: "mutableExtraAxisAfterEnd",
			text: `def stop()->int{end;} def f(int n,mutable array[int,2] a){} array[int,2] v; f(stop(),v[0:1,0:1]);`,
			want: "too many array indices",
		},
		{
			name: "mutableInputArray",
			text: `def f(mutable array[int,2] a){} input array[int,2] v; if(false){f(v);}`,
			want: "readonly",
		},
		{
			name: "mutableInputRegister",
			text: `def f(mutable array[bit,2] a){} input bit[2] v; if(false){f(v[0:1]);}`,
			want: "readonly",
		},
		{
			name: "mutableAfterTermination",
			text: `def stop()->int{end;} def f(int n,mutable array[int,2] a){} input array[int,2] v; f(stop(),v);`,
			want: "readonly",
		},
		{
			name: "mutableScalarName",
			text: `def f(mutable array[int,2] a){} int v; if(false){f(v);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableScalarCell",
			text: `def f(mutable array[int,2] a){} array[int,2] v; if(false){f(v[0]);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableSlicedCell",
			text: `def f(mutable array[int,2] a){} array[int,2] v; if(false){f(v[0:1][0]);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableWordSlice",
			text: `def f(mutable array[bit,2] a){} uint[2] v=1; if(false){f(v[0:1]);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableWordRowSlice",
			text: `def f(mutable array[bit,2] a){} array[int[2],2] v; if(false){f(v[0][0:1]);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableScalarBit",
			text: `def f(mutable array[bit,1] a){} bit[2] v; if(false){f(v[0]);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableInCastDimension",
			text: `def f(mutable array[int,2] a)->int{return 2;} array[int,2] a; if(false){int n=array[int,f(array[int,2](a))](a)[0];}`,
			want: "requires an array reference",
		},
		{
			name: "mutableSkippedBranch",
			text: `def f(mutable array[int,2] a){a[0]=1;} array[int,2] a; if(false){f(array[int,2](a));}`,
			want: "requires an array reference",
		},
		{
			name: "mutableUncalledFunction",
			text: `def f(mutable array[int,2] a){a[0]=1;} def g(readonly array[int,2] b){f(array[int,2](b)[0:1]);}`,
			want: "requires an array reference",
		},
		{
			name: "mutableAfterEndArgument",
			text: `def stop()->int{end;} def f(int n,mutable array[int,2] a){a[0]=1;} array[int,2] a; f(stop(),array[int,2](a));`,
			want: "requires an array reference",
		},
		{
			name: "mutableInShortCircuit",
			text: `def f(mutable array[int,2] a)->bool{return true;} array[int,2] a; bool b=false && f(array[int,2](a));`,
			want: "requires an array reference",
		},
		{
			name: "readonlySliceForwarded",
			text: `def f(mutable array[int,2] a){a[0]=1;} def g(readonly array[int,2] a){f(a[0:1]);}`,
			want: "readonly",
		},
		{
			name: "temporaryArrayRow",
			text: `include "stdgates.inc";
				def setbit(mutable array[bit,2] a,qubit c)->int{a[1]=1;return 1;}
				def flip(qubit t)->int{x t;return 1;}
				def g(mutable array[bit,2] a,qubit[2] c,qubit[setbit(a,c[0])+flip(c[int(a)])-1] t){}
				qubit[3] q; array[bit[2],1] a; g(array[bit[2],1](a)[0],q[0:1],q[2:2]);`,
			want: "requires an array reference",
		},
		{
			name: "mutableCast",
			text: `def f(mutable array[int,2] a)->int{a[0]=77;return a[0];} array[int,2] a={1,2}; int n=f(array[int,2](a));`,
			want: "requires an array reference",
		},
		{
			name: "mutableCastSlice",
			text: `def f(mutable array[int,2] a){a[0]=77;} array[int,2] a={1,2}; f(array[int,2](a)[0:1]);`,
			want: "requires an array reference",
		},
		{
			name: "mutableBitCast",
			text: `def f(mutable array[bit,2] a){a[0]=1;} bit[2] b="00"; f(array[bit,2](b));`,
			want: "requires an array reference",
		},
		{
			name: "voidReturnWithEnd",
			text: `def stop()->int{end;} def run(){if(true){return stop();}} run();`,
			want: "void function returned a value",
		},
		{
			name: "emptyReturnInTypedFunction",
			text: `def f()->int{if(false){return;} return 1;}`,
			want: "missing return value",
		},
		{
			name: "emptyPackedIntegerWidth",
			text: `array[bit,0,2] a; array[uint[3],0] b=array[uint[3],0](a);`,
			want: "bit to integer width mismatch",
		},
		{
			name: "emptyPackedRegisterWidth",
			text: `array[bit,0,2] a; array[bit[3],0] b=array[bit[3],0](a);`,
			want: "bit array size mismatch",
		},
		{
			name: "emptyRegisterWidth",
			text: `array[bit[2],0] a; array[bit[3],0] b=array[bit[3],0](a);`,
			want: "bit array size mismatch",
		},
		{
			name: "emptyUnpackedWidth",
			text: `array[bit[2],0] a; array[bit,0,3] b=array[bit,0,3](a);`,
			want: "array size mismatch",
		},
		{
			name: "invalidMeasurementOperator",
			text: `qubit q; bit b; b+=measure q;`,
			want: "unsupported measurement assignment",
		},
		{
			name: "voidCallWithEnd",
			text: `def stop(){end;} int n=stop();`,
			want: "void function",
		},
		{
			name: "duplicateAliasIndices",
			text: `qubit[2] q; let a=q[{0,0}];`,
			want: "duplicate qubit",
		},
		{
			name: "emptySliceCastShape",
			text: `array[int,2,2] a; array[int,0,3] b=array[int,0,3](a[1:0]);`,
			want: "array size mismatch",
		},
		{
			name: "unsupportedLocalWidth",
			text: `def f(qubit q){float[16] v;} qubit q; f(q);`,
			want: "unsupported float width",
		},
		{
			name: "uncalledDynamicWidth",
			text: `def f(qubit q){int i=1; int[i] v;}`,
			want: "constant expression",
		},
		{
			name: "uncalledSwitch",
			text: `def f(){switch(1.5){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "plusAfterPower",
			text: `def f(qubit q)->int[3]{return 2;} qubit q; bit[3] b=bit[3]((2**f(q))+1);`,
			want: "integer to bit width mismatch",
		},
		{
			name: "timesAfterPower",
			text: `def f(qubit q)->int[3]{return 2;} qubit q; bit[3] b=bit[3]((2**f(q))*1);`,
			want: "integer to bit width mismatch",
		},
		{
			name: "divideAfterPower",
			text: `def f(qubit q)->int[3]{return 2;} qubit q; bit[3] b=bit[3]((2**f(q))/1);`,
			want: "integer to bit width mismatch",
		},
		{
			name: "andAfterPower",
			text: `def f(qubit q)->int[3]{return 2;} qubit q; bit[3] b=bit[3]((2**f(q))&1);`,
			want: "integer to bit width mismatch",
		},
		{
			name: "angleOrFloatSwitch",
			text: `def g(int i){switch((2**i)*angle[3](pi)){case 0{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "leftShiftAfterPower",
			text: `def f(qubit q)->int{return 1;} qubit q; bit[3] b=bit[3]((2**f(q))<<int[2](1));`,
			want: "integer to bit width mismatch",
		},
		{
			name: "rightShiftAfterPower",
			text: `def f(qubit q)->int{return 1;} qubit q; bit[3] b=bit[3]((2**f(q))>>uint[2](1));`,
			want: "integer to bit width mismatch",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, original := checkIR(t, c.text, false)
			if _, err := executor.Execute(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Execute: got %v, want %q", err, c.want)
			}

			if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("NewLayout: got %v, want %q", err, c.want)
			}

			if !ir.Equal(circuit, original) {
				t.Error("validation changed the circuit")
			}
		})
	}
}

func TestExecute_angleAfterPower(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		wantState int
	}{
		{
			name:      "angleRatioSwitch",
			text:      `def g(int i,qubit q){switch(((2**i)*angle[3](pi/2))/angle[3](pi/2)){case 2{U(pi,0,pi) q;}}} qubit q; g(1,q);`,
			wantState: 1,
		},
		{
			name:      "angleRatioCast",
			text:      `def f(qubit q)->int{return 1;} qubit q; bit[3] n=bit[3](((2**f(q))*angle[3](pi/2))/angle[3](pi/2)); U(pi*int(n)/2,0,pi) q;`,
			wantState: 1,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, _ := checkIR(t, c.text, false)
			result, err := executor.Execute(circuit)
			if err != nil {
				t.Fatal(err)
			}

			if prob := result.Q.Probability(); !(prob[c.wantState] > 1-1e-12) {
				t.Errorf("Probability()=%v, want state %d", prob, c.wantState)
			}

			if _, err := svg.NewLayout(circuit); err != nil {
				t.Errorf("NewLayout: %v", err)
			}
		})
	}
}

func TestNewLayout_bitViews(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		wantState int
		wantOps   [][]ir.Qubit
		wantErr   string
	}{
		{
			name:    "xorUnknown",
			text:    `include "stdgates.inc"; qubit[2] q; bit b=0; b ^= measure q[0]; if(b){x q[1];}`,
			wantErr: "not statically known",
		},
		{
			name:      "andZero",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=0; b &= measure q[0]; if(!b){x q[1];}`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "orOne",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=1; b |= measure q[0]; if(b){x q[1];}`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "mixedMask",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="10"; b &= measure q[0:1]; if(!b[1]){x q[1];}`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:      "reversedSlice",
			text:      `include "stdgates.inc"; qubit[2] q; bit[3] b="100"; b[2:-1:1] &= measure q[0:1]; if(b[0] && !b[2]){x q[1];}`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:      "arrayRow",
			text:      `include "stdgates.inc"; qubit[2] q; array[bit,2,2] b={{0,0},{1,1}}; b[1] |= measure q[0:1]; if(b[1,0]){x q[1];}`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name:      "wordBit",
			text:      `include "stdgates.inc"; qubit[2] q; uint[3] b=0; b[1] &= measure q[0]; if(b==0){x q[1];}`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "independentSelectors",
			text: `include "stdgates.inc"; qubit[2] q; bit b; bit c; array[int,2,3] a={{1,1,0},{1,1,0}};
				x q[1]; b=measure q[0]; c=measure q[1]; x q[a[int(b)][0:1][int(c)]];`,
			wantState: 0,
			wantOps:   [][]ir.Qubit{{1}, {0}, {1}, {1}},
		},
		{
			name: "partialCandidateAfterReverse",
			text: `include "stdgates.inc"; qubit[2] q; bit b; array[uint[2],2] a={1,2};
				x q; b=measure q[0]; a[1:-1:0][0][1]=measure q[1]; x q[int(bool(a[int(b)]))];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {1}, {0}, {1}, {1}},
		},
		{
			name: "partialCandidate",
			text: `include "stdgates.inc"; qubit[2] q; bit b; array[uint[2],2] a={1,2};
				b=measure q[0]; a[0][0]=measure q[1]; x q[int(bool(a[int(b)]))];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}, {1}},
		},
		{
			name: "partialCandidateCanClear",
			text: `include "stdgates.inc"; qubit[2] q; bit b; array[uint[2],2] a={1,2};
				b=measure q[0]; a[0][1]=measure q[1]; x q[int(bool(a[int(b)]))];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name: "nonzeroSkipsCall",
			text: `include "stdgates.inc"; def flip(qubit t)->bool{x t;return true;}
				qubit[2] q; uint[3] b=2; b[0]=measure q[0]; bool c=b||flip(q[1]);`,
			wantState: 0,
			wantOps:   [][]ir.Qubit{{0}},
		},
		{
			name: "nonzeroRunsCallOnce",
			text: `include "stdgates.inc"; def flip(qubit t)->bool{x t;return true;}
				qubit[2] q; uint[3] b=2; b[0]=measure q[0]; bool c=b&&flip(q[1]);`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "mixedTruth",
			text:      `include "stdgates.inc"; qubit[2] q; bit b; array[uint[2],2] a={0,2}; b=measure q[0]; x q[int(bool(a[int(b)]))];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "bitsToUint",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int(uint(b)&1)];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "bitsToUintOne",
			text:      `include "stdgates.inc"; qubit[2] q; x q[0]; bit[2] b="01"; b[0]=measure q[0]; x q[int(uint(b)&1)];`,
			wantState: 3,
			wantOps:   [][]ir.Qubit{{0}, {0}, {1}},
		},
		{
			name:      "uintToBits",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(bit[2](uint(b))[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "uintToBitsOne",
			text:      `include "stdgates.inc"; qubit[2] q; x q[0]; uint[2] b=1; b[0]=measure q[0]; x q[int(bit[2](uint(b))[1])];`,
			wantState: 3,
			wantOps:   [][]ir.Qubit{{0}, {0}, {1}},
		},
		{
			name:      "dynamicCell",
			text:      `include "stdgates.inc"; qubit[2] q; bit b; array[uint[2],2] a={1,2}; b=measure q[0]; x q[int(array[uint[3],2](a)[int(b)][0])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "dynamicCellOne",
			text:      `include "stdgates.inc"; qubit[2] q; x q[0]; bit b; array[uint[2],2] a={1,2}; b=measure q[0]; x q[int(array[uint[3],2](a)[int(b)][0])];`,
			wantState: 0,
			wantOps:   [][]ir.Qubit{{0}, {0}, {0}},
		},
		{
			name:      "positiveWord",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int((+b)[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "positiveWordOne",
			text:      `include "stdgates.inc"; qubit[2] q; x q[0]; uint[2] b=1; b[0]=measure q[0]; x q[int((+b)[1])];`,
			wantState: 3,
			wantOps:   [][]ir.Qubit{{0}, {0}, {1}},
		},
		{
			name:      "nonzeroWord",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(bool(b))];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "nonzeroWordOne",
			text:      `include "stdgates.inc"; qubit[2] q; x q[0]; uint[2] b=1; b[0]=measure q[0]; x q[int(bool(b))];`,
			wantState: 3,
			wantOps:   [][]ir.Qubit{{0}, {0}, {1}},
		},
		{
			name:      "bitsToInt",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int(int(b)>>2)];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "bitsToIntOne",
			text:      `include "stdgates.inc"; qubit[2] q; x q[0]; bit[2] b="01"; b[0]=measure q[0]; x q[int(int(b)>>2)];`,
			wantState: 0,
			wantOps:   [][]ir.Qubit{{0}, {0}, {0}},
		},
		{
			name:      "unknownLow",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="00"; b[1]=measure q[0]; x q[int(uint(b)&1)];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "unknownHigh",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(bit[2](uint(b))[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "differentCells",
			text:      `include "stdgates.inc"; qubit[2] q; bit b; array[uint[2],2] a={1,2}; b=measure q[0]; x q[int(array[uint[3],2](a)[int(b)][1])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "unknownPositive",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int((+b)[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "maybeZero",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=0; b[1]=measure q[0]; x q[int(bool(b))];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name: "disjointConvertedView",
			text: `include "stdgates.inc";
				def change(mutable array[bit,1] b,qubit t)->int{b[0]=1;return 2;}
				def flip(qubit t)->int{x t;return 1;}
				def g(mutable array[bit,2] a,qubit[2] c,qubit[flip(c[int(array[int,change(a[0:0],c[0])](a)[1])])] t){}
				qubit[3] q; bit[2] b="01"; g(b,q[0:1],q[2:2]);`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {1}, {0, 1, 2}},
		},
		{
			name: "wordCopyBeforeCastSize",
			text: `include "stdgates.inc";
				def change(mutable array[uint[2],1] a,qubit t)->int{a[0]=0;return 2;}
				qubit[2] q; array[uint[2],1] a={1}; array[bit,2] b=array[bit,change(a,q[0])](a[0][:]); x q[int(b[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "extendMutableArray",
			text: `include "stdgates.inc";
				def change(mutable array[uint[2],1] a,qubit c){a[0]=3;}
				qubit[2] q; array[uint[2],1] a={1}; change(a,q[0]); x q[int(array[uint[3],1](a)[0][0])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name: "extendMutableArrayUnknown",
			text: `include "stdgates.inc";
				def change(mutable array[uint[2],1] a,qubit c){a[0]=3;}
				qubit[2] q; array[uint[2],1] a={1}; change(a,q[0]); x q[int(array[uint[3],1](a)[0][1])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name:      "literalMask",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(b & 1)];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "wideMask",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(b & uint[3](1))];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "signedMask",
			text:      `include "stdgates.inc"; qubit[2] q; int[2] b=-1; b[1]=measure q[0]; x q[int((b & uint[4](8))[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "signedLiteralMask",
			text:      `include "stdgates.inc"; qubit[2] q; int[2] b=-1; b[1]=measure q[0]; x q[int((b & -1)[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "unknownSignMask",
			text:      `include "stdgates.inc"; qubit[2] q; int[2] b=-1; b[0]=measure q[0]; x q[int((b & uint[4](8))[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "extendUnsigned",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(uint[3](b)[2])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "zeroExtension",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=3; b[1]=measure q[0]; x q[int(int[3](b)[0])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "signExtension",
			text:      `include "stdgates.inc"; qubit[2] q; int[2] b=-1; b[1]=measure q[0]; x q[int(uint[3](b)[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "unknownSignExtension",
			text:      `include "stdgates.inc"; qubit[2] q; int[2] b=-1; b[0]=measure q[0]; x q[int(uint[3](b)[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "truncateUnsigned",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(uint[1](b))];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "truncateUnknown",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[1]=measure q[0]; x q[int(uint[1](b))];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "throughUnsized",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(uint[1](int(b)))];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "arrayTruncate",
			text:      `include "stdgates.inc"; qubit[2] q; array[uint[2],1] b={1}; b[0][0]=measure q[0]; x q[int(array[uint[1],1](b)[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "arrayExtend",
			text:      `include "stdgates.inc"; qubit[2] q; array[int[2],1] b={-1}; b[0][1]=measure q[0]; x q[int(array[uint[3],1](b)[0][0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "disjointIndexWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,1] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; bit[2] b="10"; x q[int(b[int(f(b[1:1],q[0]) & "0")])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "projectedIndexWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				def flip(qubit t)->int{x t;return 1;}
				def g(mutable array[bit,2] a,qubit[2] c,qubit[flip(c[int(a[int(f(a,c[0]) & "0")])])] t){}
				qubit[3] q; bit[2] b="00"; g(b,q[0:1],q[2:2]);`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name: "registerIndexWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; bit[2] b="00"; x q[int(b[int(f(b,q[0]) & "0")])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "rowIndexWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; array[bit[2],1] b={"00"}; x q[int(b[0][int(f(b[0],q[0]) & "0")])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "wordIndexWrite",
			text: `include "stdgates.inc";
				def f(mutable array[uint[2],1] a,qubit c)->bit[1]{a[0]=2;return "0";}
				qubit[2] q; array[uint[2],1] b={0}; x q[int(b[0][int(f(b,q[0]) & "0")])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "rangeStart",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; bit[2] b="00"; x q[int(b[int(f(b,q[0]) & "0"):0])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "rangeStop",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; bit[2] b="00"; x q[int(b[0:int(f(b,q[0]) & "0")])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "rangeStep",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; bit[2] b="00"; x q[int(b[0:int(f(b,q[0]) | "1"):0])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "nestedWordIndex",
			text: `include "stdgates.inc";
				def f(mutable array[uint[2],1] a,qubit c)->bit[1]{a[0]=2;return "0";}
				qubit[2] q; array[uint[2],1] b={0}; x q[int(b[0][1:-1:0][1-int(f(b,q[0]) & "0")])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "measurementSourceAfterWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=1;return "0";}
				qubit[2] q; bit[2] a="00"; bit[2] b; x q[1]; b[int(f(a,q[0]) & "0")]=measure q[int(a[0])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name:      "scalarMask",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=measure q[0]; bit c=0; x q[int(b&c)];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "shiftKnownBit",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b<<1)[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "unsignedNot",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int((~b)[1])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "unsignedMask",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int((b&uint[2](1))[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "scalarOr",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=measure q[0]; bit c=1; x q[int(b|c)];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "scalarUnknown",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=measure q[0]; bit c=1; x q[int(b&c)];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "shiftIntoUnknown",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b>>1)[1])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "shiftZeroFill",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b>>1)[0])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "signedShift",
			text:      `include "stdgates.inc"; qubit[2] q; int[3] b=-1; b[2]=measure q[0]; x q[int((b>>1)[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "signedUnknown",
			text:      `include "stdgates.inc"; qubit[2] q; int[3] b=-1; b[0]=measure q[0]; x q[int((b>>1)[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "angleNot",
			text:      `include "stdgates.inc"; qubit[2] q; angle[2] b=pi/2; b[0]=measure q[0]; x q[int((~b)[1])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "fullWordMask",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(b&uint[2](1))];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "castRegisterAfterWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,1] a,qubit c)->int{a[0]=1;return 2;}
				qubit[2] q; bit[2] b="00";
				array[bit,2] a=array[bit,f(b[1:1],q[0])](b); x q[int(a[1])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "castReverseAfterWrite",
			text: `include "stdgates.inc";
				def f(mutable array[bit,1] a,qubit c)->int{a[0]=1;return 2;}
				qubit[2] q; bit[2] b="00";
				array[bit,2] a=array[bit,f(b[1:1],q[0])](b[1:-1:0]); x q[int(a[0])];`,
			wantState: 1,
			wantErr:   "static number",
		},
		{
			name: "castDisjointBit",
			text: `include "stdgates.inc";
				def f(mutable array[bit,1] a,qubit c)->int{a[0]=1;return 2;}
				qubit[2] q; bit[2] b="00";
				array[bit,2] a=array[bit,f(b[1:1],q[0])](b); x q[int(a[0])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name: "castForwardedSlice",
			text: `include "stdgates.inc";
				def setbit(mutable array[bit,2] a,qubit c)->int{a[1]=1;return 2;}
				def flip(qubit t)->int{x t;return 1;}
				def g(mutable array[bit,2] a,qubit[2] c,qubit[flip(c[int(array[bit,setbit(a,c[0])](a[1:-1:0])[0])])] t){}
				qubit[3] q; bit[2] b="00"; g(b,q[0:1],q[2:2]);`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "scalarBit",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=1; x q[int(b)];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{1}},
		},
		{
			name:      "measuredScalar",
			text:      `include "stdgates.inc"; qubit[2] q; bit b=1; b=measure q[0]; x q[int(b)];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "unsignedWord",
			text:      `include "stdgates.inc"; qubit[2] q; uint[2] b=1; b[0]=measure q[0]; x q[int(b[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "signedWord",
			text:      `include "stdgates.inc"; qubit[2] q; int[2] b=1; b[0]=measure q[0]; x q[int(b[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "angleWord",
			text:      `include "stdgates.inc"; qubit[2] q; angle[2] b=pi/2; b[0]=measure q[0]; x q[int(b[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "scalarCopy",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; bit c=b[1]; x q[int(c)];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "bitNot",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((~b)[1])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "bitAnd",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b & "01")[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "bitOr",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b | "10")[0])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "bitXor",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b ^ "01")[1])];`,
			wantState: 2,
			wantOps:   [][]ir.Qubit{{0}, {0}},
		},
		{
			name:      "bitXorUnknown",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int((b ^ "01")[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "fullMask",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int(b & "01")];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "forwardRegister",
			text: `include "stdgates.inc";
				def setbit(mutable array[bit,2] a,qubit c)->int{a[1]=1;return 1;}
				def flip(qubit t)->int{x t;return 1;}
				def inner(mutable array[bit,2] a,readonly array[bit,2] b,qubit[2] c,qubit[setbit(a,c[0])+flip(c[int(b[1])])-1] t)->int{return 1;}
				def g(mutable array[bit,2] a,readonly array[bit,2] b,qubit[3] c,qubit[inner(a,b,c[0:1],c[2:2])] t){}
				qubit[4] q; array[bit[2],1] a; a[0][0]=measure q[0]; bit[2] b=a[0]; g(b,b,q[0:2],q[3:3]);`,
			wantState: 4,
			wantErr:   "static number",
		},
		{
			name: "forwardRow",
			text: `include "stdgates.inc";
				def setbit(mutable array[bit[2],1] a,qubit c)->int{a[0]="01";return 1;}
				def flip(qubit t)->int{x t;return 1;}
				def inner(mutable array[bit[2],1] a,readonly array[bit,2] b,qubit[2] c,qubit[setbit(a,c[0])+flip(c[int(b)])-1] t)->int{return 1;}
				def g(mutable array[bit[2],1] a,readonly array[bit,2] b,qubit[3] c,qubit[inner(a,b,c[0:1],c[2:2])] t){}
				qubit[4] q; array[bit[2],1] a; g(a,a[0],q[0:2],q[3:3]);`,
			wantState: 4,
			wantErr:   "static number",
		},
		{
			name: "forwardSlice",
			text: `include "stdgates.inc";
				def setbit(mutable array[bit[2],1] a,qubit c)->int{a[0]="01";return 1;}
				def flip(qubit t)->int{x t;return 1;}
				def inner(mutable array[bit[2],1] a,readonly array[bit,2] b,qubit[2] c,qubit[setbit(a,c[0])+flip(c[int(b)])-1] t)->int{return 1;}
				def g(mutable array[bit[2],1] a,readonly array[bit,2] b,qubit[3] c,qubit[inner(a,b[0:1],c[0:1],c[2:2])] t){}
				qubit[4] q; array[bit[2],1] a; g(a,a[0],q[0:2],q[3:3]);`,
			wantState: 4,
			wantErr:   "static number",
		},
		{
			name:      "initializedRegister",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int(b[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "changeSignedness",
			text:      `include "stdgates.inc"; qubit[2] q; array[bit[2],1] a={"01"}; a[0][0]=measure q[0]; int[2] c=int[2](a[0]); uint[2] d=uint[2](c); x q[int(d[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "copyBeforeMeasurement",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; bit[2] c=b; b[1]=measure q[0]; x q[int(c[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "measuredBit",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; b[0]=measure q[0]; x q[int(b[0])];`,
			wantState: 2,
			wantErr:   "static number",
		},
		{
			name:      "bitArrayCast",
			text:      `include "stdgates.inc"; qubit[2] q; array[bit[2],1] a={"01"}; a[0][0]=measure q[0]; array[uint[2],1] b=array[uint[2],1](a); x q[int(b[0][1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "signedArrayCast",
			text:      `include "stdgates.inc"; qubit[2] q; array[int[2],1] a={1}; a[0][0]=measure q[0]; array[uint[2],1] b=array[uint[2],1](a); x q[int(b[0][1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name:      "initializedValue",
			text:      `include "stdgates.inc"; qubit[2] q; bit[2] b="01"; x q[int(b)];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{1}},
		},
		{
			name: "disjointMutableSlice",
			text: `include "stdgates.inc";
				def f(mutable array[bit,1] a,qubit q){a[0]=1;} qubit[2] q; bit[2] b="01"; f(b[0:0],q[0]); x q[int(b[1])];`,
			wantState: 1,
			wantOps:   [][]ir.Qubit{{0}, {1}},
		},
		{
			name: "sliceByValue",
			text: `include "stdgates.inc";
				def flip(qubit t)->int{x t;return 1;}
				def f(readonly array[bit,1] a,qubit[2] c,qubit[flip(c[int(a)])] t)->int{return 1;}
				def g(bit[2] b,qubit[3] c,qubit[f(b[1:1],c[0:1],c[2:2])] t){}
				qubit[4] q; g("01",q[0:2],q[3:3]);`,
			wantState: 4,
			wantOps:   [][]ir.Qubit{{1}, {0, 1, 2}, {0, 1, 2, 3}},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, _ := checkIR(t, c.text, false)
			result, err := executor.Execute(circuit)
			if err != nil {
				t.Fatal(err)
			}

			if prob := result.Q.Probability(); !(prob[c.wantState] > 1-1e-12) {
				t.Errorf("Probability()=%v, want state %d", prob, c.wantState)
			}

			layout, err := svg.NewLayout(circuit)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Errorf("NewLayout: got %v, want %q", err, c.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			ops := layout.Ops()
			if len(ops) != len(c.wantOps) {
				t.Fatalf("operations=%d, want %d", len(ops), len(c.wantOps))
			}

			for i, op := range ops {
				if got := op.QubitIDs(); !slices.Equal(got, c.wantOps[i]) {
					t.Errorf("operation[%d] qubits=%v, want %v", i, got, c.wantOps[i])
				}
			}
		})
	}
}

func TestNewLayout_equivalentExpressions(t *testing.T) {
	cases := []struct {
		name  string
		decl  string
		exprs []string
		wire  ir.Qubit
	}{
		{
			name:  "mixedBitComparison",
			decl:  `bit b; b=measure q[0]; bit a=0; bit[1] v="1"; uint[2] w=2;`,
			exprs: []string{"a<v", "v>a", "a<=w[0]", "w[0]>=a"},
			wire:  1,
		},
		{
			name:  "middleAxis",
			decl:  `bit b; array[bit,2,2,2] a={{{0,0},{1,1}},{{0,0},{1,1}}}; b=measure q[0];`,
			exprs: []string{"bool(a[int(b),:,0])", "uint(a[int(b),:,0])", "uint(a[int(b)][:,0])", "uint(a[int(b),1:-1:0,0])>>1"},
			wire:  1,
		},
		{
			name:  "zeroFloats",
			decl:  `bit b; array[float,2] a={0.,0.}; b=measure q[0];`,
			exprs: []string{"bool(a[int(b)])", "array[bool,2](a)[int(b)]"},
			wire:  0,
		},
		{
			name:  "boundedColumn",
			decl:  `bit b; array[int,2,3] a={{1,1,0},{1,1,0}}; b=measure q[0];`,
			exprs: []string{"a[int(b)][0:1][int(b)]", "a[int(b),1:-1:0][int(b)]", "a[:,0:1][int(b)][int(b)]"},
			wire:  1,
		},
		{
			name:  "nonzeroRow",
			decl:  `bit b; array[bit,2,2] a={{0,1},{1,0}}; b=measure q[0]; array[bit,2] row=a[int(b)];`,
			exprs: []string{"bool(a[int(b)])", "bool(a[int(b)][1:-1:0])", "bool(a[:,int(b)])", "bool(row)"},
			wire:  1,
		},
		{
			name:  "wholeVector",
			decl:  `bit b; array[bit[2],2] a={"01","10"}; b=measure q[0]; array[bit,2] row=a[int(b)];`,
			exprs: []string{"bool(a[int(b)][:])", "bool(a[int(b)][1:-1:0])", "bool(row)", "bool(array[bit,2,2](a)[int(b)])"},
			wire:  1,
		},
		{
			name:  "angleChoices",
			decl:  `bit b; array[angle[3],2] a={pi/2,pi}; b=measure q[0];`,
			exprs: []string{"bool(a[int(b)])", "array[bool,2](a)[int(b)]", "bool(bit[3](a[int(b)]))"},
			wire:  1,
		},
		{
			name:  "floatChoices",
			decl:  `bit b; array[float,2] a={1.,-2.}; b=measure q[0];`,
			exprs: []string{"bool(a[int(b)])", "array[bool,2](a)[int(b)]"},
			wire:  1,
		},
		{
			name:  "nonzeroExpressions",
			decl:  `bit b; array[uint[2],2] a={1,2}; b=measure q[0];`,
			exprs: []string{"bool(a[int(b)]|0)", "bool(0^a[int(b)])", "bool(a[int(b)]>>0)", "bool(-a[int(b)])", "bool(a[int(b)]&3)", "a[int(b)]!=0", "!(0==a[int(b)])", "bool(a[int(b)][:])"},
			wire:  1,
		},
		{
			name:  "vectorCopy",
			decl:  `bit b; array[bit[2],2] a={"01","10"}; b=measure q[0]; bit[2] v=a[int(b)];`,
			exprs: []string{"bool(v)", "bool(a[int(b)])"},
			wire:  1,
		},
		{
			name:  "rowCopy",
			decl:  `bit b; array[uint[2],2,2] a={{0,1},{2,3}}; b=measure q[0]; array[uint[2],2] row=a[int(b)];`,
			exprs: []string{"row[1]&1", "a[int(b)][1]&1"},
			wire:  1,
		},
		{
			name:  "bitRow",
			decl:  `bit b; array[bit,2,2] a={{0,1},{1,1}}; b=measure q[0];`,
			exprs: []string{"uint(a[int(b)])&1", "a[int(b),1]"},
			wire:  1,
		},
		{
			name:  "row",
			decl:  `bit b; array[uint[2],2,2] a={{0,1},{2,3}}; b=measure q[0];`,
			exprs: []string{"a[int(b),1]&1", "a[int(b)][1]&1", "a[int(b),:][1]&1", "a[:,1][int(b)]&1", "array[uint[2],2](a[int(b)])[1]&1"},
			wire:  1,
		},
		{
			name:  "booleanCells",
			decl:  `bit b; array[uint[2],2] a={1,2}; b=measure q[0];`,
			exprs: []string{"bool(a[int(b)])", "array[bool,2](a)[int(b)]", "!!a[int(b)]"},
			wire:  1,
		},
		{
			name:  "zeroCells",
			decl:  `bit b; array[bool,2] a={false,false}; b=measure q[0];`,
			exprs: []string{"a[int(b)]", "bool(a[int(b)])"},
			wire:  0,
		},
		{
			name:  "nonzero",
			decl:  `uint[3] b=2; b[0]=measure q[0];`,
			exprs: []string{"bool(b)", "b||false", "true&&b", "b&&true", "bit(uint(b))"},
			wire:  1,
		},
		{
			name:  "negation",
			decl:  `uint[3] b=2; b[0]=measure q[0];`,
			exprs: []string{"!b", "!bool(b)", "bit[1](uint(b))[0]"},
			wire:  0,
		},
		{
			name:  "angle",
			decl:  `angle[3] b=pi/2; b[0]=measure q[0];`,
			exprs: []string{"bool(b)", "bool(bit[3](b))"},
			wire:  1,
		},
	}

	for _, c := range cases {
		for _, expr := range c.exprs {
			for input, prepare := range []string{"", "x q[0];"} {
				t.Run(fmt.Sprintf("%s/%s/%d", c.name, expr, input), func(t *testing.T) {
					text := fmt.Sprintf(`include "stdgates.inc"; qubit[2] q; %s %s x q[int(%s)];`, prepare, c.decl, expr)
					circuit, _ := checkIR(t, text, false)
					result, err := executor.Execute(circuit)
					if err != nil {
						t.Fatal(err)
					}

					want := input<<1 ^ (2 >> c.wire)
					if prob := result.Q.Probability(); !(prob[want] > 1-1e-12) {
						t.Errorf("Probability()=%v, want state %d", prob, want)
					}

					layout, err := svg.NewLayout(circuit)
					if err != nil {
						t.Fatal(err)
					}

					ops := layout.Ops()
					if len(ops) != input+2 {
						t.Fatalf("operations=%d, want %d", len(ops), input+2)
					}

					if got := ops[len(ops)-1].QubitIDs(); !slices.Equal(got, []ir.Qubit{c.wire}) {
						t.Errorf("QubitIDs()=%v, want [%d]", got, c.wire)
					}
				})
			}
		}
	}
}

func TestNewLayout_measurementOrder(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		calls []ir.Qubit
		qubit ir.Qubit
		clbit ir.Clbit
		want  []bool
	}{
		{
			name:  "andMeasurement",
			text:  `qubit[2] q; bit[2] b="11"; b[1]&=measure q[0];`,
			qubit: 0,
			clbit: 1,
			want:  []bool{true, false},
		},
		{
			name:  "orMeasurement",
			text:  `qubit[2] q; bit[2] b="11"; b[1]|=measure q[0];`,
			qubit: 0,
			clbit: 1,
			want:  []bool{true, true},
		},
		{
			name:  "xorMeasurement",
			text:  `qubit[2] q; bit[2] b="11"; b[1]^=measure q[0];`,
			qubit: 0,
			clbit: 1,
			want:  []bool{true, true},
		},
		{
			name: "bothIndices",
			text: `include "stdgates.inc";
				def f(qubit c)->bit[1]{x c;return "0";}
				def g(qubit c)->bit[1]{x c;return "0";}
				qubit[2] q; bit[2] b;
				b[int(f(q[0]) & "0")]=measure q[int(g(q[1]) & "0")];`,
			calls: []ir.Qubit{0, 1},
			qubit: 0,
			clbit: 0,
			want:  []bool{true, false},
		},
		{
			name: "captureTargetBeforeSource",
			text: `include "stdgates.inc";
				def f(mutable array[bit,2] a,qubit c)->bit[1]{a[0]=0;x c;return "0";}
				qubit[2] q; bit[2] a="10"; bit[2] b;
				b[int(a[0])]=measure q[int(f(a,q[0]) & "0")];`,
			calls: []ir.Qubit{0},
			qubit: 0,
			clbit: 3,
			want:  []bool{false, true},
		},
		{
			name: "sourceReadsDestination",
			text: `include "stdgates.inc";
				def f(qubit c)->bit[1]{x c;return "0";}
				qubit[2] q; bit[2] b="10";
				b[int(f(q[1]) & "0")]=measure q[int(b[0])];`,
			calls: []ir.Qubit{1},
			qubit: 1,
			clbit: 0,
			want:  []bool{true, false},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, _ := checkIR(t, c.text, false)
			result, err := executor.Execute(circuit)
			if err != nil {
				t.Fatal(err)
			}

			if got := result.Clbits["b"]; !slices.Equal(got, c.want) {
				t.Errorf("b=%v, want %v", got, c.want)
			}

			layout, err := svg.NewLayout(circuit)
			if err != nil {
				t.Fatal(err)
			}

			ops := layout.Ops()
			if len(ops) != len(c.calls)+1 {
				t.Fatalf("operations=%d, want %d", len(ops), len(c.calls)+1)
			}

			for i, q := range c.calls {
				if got := ops[i].QubitIDs(); !slices.Equal(got, []ir.Qubit{q}) {
					t.Errorf("call[%d] qubits=%v, want [%d]", i, got, q)
				}
			}

			m, ok := ops[len(c.calls)].(*ir.Measurement)
			if !ok {
				t.Fatalf("last operation=%T, want measurement", ops[len(c.calls)])
			}

			if !slices.Equal(m.Qubits, []ir.Qubit{c.qubit}) || !slices.Equal(m.Clbits, []ir.Clbit{c.clbit}) {
				t.Errorf("measurement=%v -> %v, want [%d] -> [%d]", m.Qubits, m.Clbits, c.qubit, c.clbit)
			}
		})
	}
}

// Cross the storage, slice and element types. The dimension call changes
// the selected bit, so the executor must flip q[1] and SVG cannot pick a wire.
func TestNewLayout_arrayCastViews(t *testing.T) {
	sources := []struct {
		name string
		decl string
		arg  string
	}{
		{
			name: "register",
			decl: `bit[2] b="00";`,
			arg:  "b",
		},
		{
			name: "reverseRegister",
			decl: `bit[2] b="00";`,
			arg:  "b[1:-1:0]",
		},
		{
			name: "row",
			decl: `array[bit[2],1] b={"00"};`,
			arg:  "b[0]",
		},
		{
			name: "array",
			decl: `array[bit,2] b={0,0};`,
			arg:  "b",
		},
		{
			name: "reverseArray",
			decl: `array[bit,2] b={0,0};`,
			arg:  "b[1:-1:0]",
		},
		{
			name: "shifted",
			decl: `bit[2] tmp="00"; tmp[1]=measure q[2]; bit[2] b=tmp<<1;`,
			arg:  "b",
		},
		{
			name: "reverseShifted",
			decl: `bit[2] tmp="00"; tmp[1]=measure q[2]; bit[2] b=tmp<<1;`,
			arg:  "b[1:-1:0]",
		},
		{
			name: "shiftedRow",
			decl: `bit[2] tmp="00"; tmp[1]=measure q[2]; array[bit[2],1] b={tmp<<1};`,
			arg:  "b[0]",
		},
	}

	views := []struct {
		expr  string
		index int
	}{
		{"a", 1},
		{"a[1:-1:0]", 0},
		{"a[0:1]", 1},
	}

	for _, src := range sources {
		for _, typ := range []string{"bit", "int", "uint", "bool", "bit[1]", "uint[1]"} {
			for _, view := range views {
				t.Run(src.name+"/"+typ+"/"+view.expr, func(t *testing.T) {
					text := fmt.Sprintf(`include "stdgates.inc";
						def setbit(mutable array[bit,2] a,qubit c)->int{a[1]=1;return 2;}
						def flip(qubit t)->int{x t;return 1;}
						def g(mutable array[bit,2] a,qubit[2] c,
							qubit[flip(c[int(array[%s,setbit(a,c[0])](%s)[%d])])] t){}
						qubit[3] q; %s g(%s,q[0:1],q[2:2]);`, typ, view.expr, view.index, src.decl, src.arg)

					circuit, err := compiler.Compile(text)
					if err != nil {
						t.Fatal(err)
					}

					result, err := executor.Execute(circuit)
					if err != nil {
						t.Fatal(err)
					}

					if prob := result.Q.Probability(); !(prob[2] > 1-1e-12) {
						t.Errorf("Probability()=%v, want state 2", prob)
					}

					if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), "static number") {
						t.Errorf("NewLayout: got %v, want static number error", err)
					}
				})
			}
		}
	}
}

func TestNewLayout_staticControlFlow(t *testing.T) {
	type want struct {
		Wires []ir.Qubit
		State int
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "singleSubscriptEvaluation",
			text: `def idx(qubit a)->bit[1]{x a;return "0";} array[int,1] arr={0}; arr[0]=1;rx(arr[int(idx(q[0]) & "0")]*pi) q[1];`,
			want: want{
				Wires: []ir.Qubit{0, 1},
				State: 6,
			},
		},
		{
			name: "skippedCastEnd",
			text: `def stop()->int{end;return 1;} def f(readonly array[int,1] a,qubit b){bool n=(1==0) && bool(array[int,stop()](a)[0]);} array[int,1] arr={0}; f(arr,q[0]); x q[2];`,
			want: want{
				Wires: []ir.Qubit{0, 2},
				State: 1,
			},
		},
		{
			name: "endInNestedQubitSize",
			text: `def stop()->int{end;return 1;} def g(qubit[stop()] a){} def f(qubit[1] a){g(a);} f(q[0:0]); x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 0,
			},
		},
		{
			name: "endInNestedArraySize",
			text: `def stop()->int{end;return 1;} def g(readonly array[int,stop()] a){} def f(readonly array[int,1] a,qubit b){g(a);} array[int,1] arr; f(arr,q[0]); x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 0,
			},
		},
		{
			name: "endInCastDimension",
			text: `def stop()->int{end;return 1;} def f(readonly array[int,1] arr,qubit a){int n=array[int,stop()](arr)[0];} array[int,1] arr={0}; f(arr,q[0]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 0,
			},
		},
		{
			name: "constantFalseEnd",
			text: `def f(qubit a){if(1==0){end;}} f(q[0]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{0, 2},
				State: 1,
			},
		},
		{
			name: "constantTrueEnd",
			text: `def f(qubit a){if(2*3==6){end;}} f(q[0]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 0,
			},
		},
		{
			name: "constantSwitchEnd",
			text: `def f(qubit a){switch(1){case 1{end;}default{x a;}}} f(q[0]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 0,
			},
		},
		{
			name: "boundedLoopEnd",
			text: `def f(qubit a){for int i in [0:0]{end;}} f(q[0]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 0,
			},
		},
		{
			name: "pureUnknownAnd",
			text: `def f(bit b)->bool{return b && true;} bit b=measure q[0];rx(int(f(b))*pi) q[1];`,
			want: want{
				Wires: []ir.Qubit{0, 1},
				State: 0,
			},
		},
		{
			name: "pureUnknownOr",
			text: `def f(bit b)->bool{return b || false;} x q[0];bit b=measure q[0];rx(int(f(b))*pi) q[1];`,
			want: want{
				Wires: []ir.Qubit{0, 0, 1},
				State: 6,
			},
		},
		{
			name: "measuredBitComparison",
			text: `bit b=measure q[0]; bit[1] v="1"; rx(int(b<v)*pi) q[1]; rx(int(v<=b)*pi) q[2];`,
			want: want{
				Wires: []ir.Qubit{0, 1, 2},
				State: 2,
			},
		},
		{
			name: "measuredBitComparisonOne",
			text: `x q[0]; bit b=measure q[0]; bit[1] v="1"; rx(int(b<v)*pi) q[1]; rx(int(v<=b)*pi) q[2];`,
			want: want{
				Wires: []ir.Qubit{0, 0, 1, 2},
				State: 5,
			},
		},
		{
			name: "returnBeforeEnd",
			text: `def f(qubit a){x a;return;end;} f(q[1]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{1, 2},
				State: 3,
			},
		},
		{
			name: "shortCircuitEnd",
			text: `def stop()->bool{end;return true;} def f(qubit a){bool b=false && stop();x a;} f(q[1]);x q[2];`,
			want: want{
				Wires: []ir.Qubit{1, 2},
				State: 3,
			},
		},
		{
			name: "endInLoop",
			text: `def stop(qubit a){x a;end;} for int i in [0:2]{stop(q[i]);} x q[2];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 4,
			},
		},
		{
			name: "endInExpression",
			text: `def stop()->int {end;return 1;} int n=0; n=stop(); x q[2];`,
			want: want{
				Wires: []ir.Qubit{},
				State: 0,
			},
		},
		{
			name: "nestedEnd",
			text: `def stop(){end;} def outer(qubit a){x a; stop();} outer(q[1]); x q[2];`,
			want: want{
				Wires: []ir.Qubit{1},
				State: 2,
			},
		},
		{
			name: "measuredBitLoop",
			text: `array[bit,2] a={0,1}; a[0]=measure q[1]; for bit b in a { x q[0]; break; }`,
			want: want{
				Wires: []ir.Qubit{1, 0},
				State: 4,
			},
		},
		{
			name: "partialRegisterLoop",
			text: `bit[2] a="01"; a[0]=measure q[1]; for bit b in a { x q[0]; }`,
			want: want{
				Wires: []ir.Qubit{1, 0, 0},
				State: 0,
			},
		},
		{
			name: "nestedPureFunction",
			text: `def add(int n)->int{return n+1;} def pos(int n)->int{return add(n);} x q[pos(0)];`,
			want: want{
				Wires: []ir.Qubit{1},
				State: 2,
			},
		},
		{
			name: "readonlyLookup",
			text: `def pos(readonly array[int,2] a)->int{return a[1];} array[int,2] a={0,1}; x q[pos(a)];`,
			want: want{
				Wires: []ir.Qubit{1},
				State: 2,
			},
		},
		{
			name: "pureIndexFunction",
			text: `def position(int n) -> int { return 2-n; } for int i in [0:1] { x q[position(i)]; }`,
			want: want{
				Wires: []ir.Qubit{2, 1},
				State: 3,
			},
		},
		{
			name: "measuredCellThenWrite",
			text: `array[bit,2] a={0,0}; a[0]=measure q[2]; a[0]=1; x q[int(a[0])];`,
			want: want{
				Wires: []ir.Qubit{2, 1},
				State: 2,
			},
		},
		{
			name: "wholeArrayCopy",
			text: `array[int,2] a={0,0}; array[int,2] b={1,2}; a=b; b[0]=0; x q[a[0]]; x q[b[0]];`,
			want: want{
				Wires: []ir.Qubit{1, 0},
				State: 6,
			},
		},
		{
			name: "scopedAssignment",
			text: `int i=0; if (true) { i+=1; int j=i; x q[j]; } else { x q[0]; } x q[i+1];`,
			want: want{
				Wires: []ir.Qubit{1, 2},
				State: 3,
			},
		},
		{
			name: "reverseRange",
			text: `for int i in [2:-1:0] { x q[i]; }`,
			want: want{
				Wires: []ir.Qubit{2, 1, 0},
				State: 7,
			},
		},
		{
			name: "loopControl",
			text: `int i=2; for int i in {0,1,2} { if(i==0){continue;} x q[i]; if(i==1){break;} } x q[i];`,
			want: want{
				Wires: []ir.Qubit{1, 2},
				State: 3,
			},
		},
		{
			name: "nestedLoops",
			text: `for int i in [0:1] { for int j in [0:1] { x q[i+j]; break; } }`,
			want: want{
				Wires: []ir.Qubit{0, 1},
				State: 6,
			},
		},
		{
			name: "switchAndDefault",
			text: `const int k=1; int i=0; for int j in [1:2] { switch(j){case k { i+=1; } default { i*=2; }} x q[i]; }`,
			want: want{
				Wires: []ir.Qubit{1, 2},
				State: 3,
			},
		},
		{
			name: "arraySnapshot",
			text: `array[int,2] a={0,1}; for int i in a { a[1]=2; x q[i]; } x q[a[1]];`,
			want: want{
				Wires: []ir.Qubit{0, 1, 2},
				State: 7,
			},
		},
		{
			name: "indexedWrites",
			text: `array[uint[2],2] a={0,1}; a[1][1]^=true; a[0]+=2; bit[2] b="00"; b[1:1]="1"; x q[a[0]]; x q[a[1]]; x q[int(b)];`,
			want: want{
				Wires: []ir.Qubit{2, 0, 1},
				State: 7,
			},
		},
		{
			name: "loopEnd",
			text: `for int i in [0:2] { x q[i]; if(i==0){end;} } x q[1];`,
			want: want{
				Wires: []ir.Qubit{0},
				State: 4,
			},
		},
		{
			name: "overwriteMeasuredBit",
			text: `bit b=measure q[0]; b=1; if (b) { x q[2]; }`,
			want: want{
				Wires: []ir.Qubit{0, 2},
				State: 1,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, original := checkIR(t, `include "stdgates.inc"; qubit[3] q; `+c.text, false)

			layout, err := svg.NewLayout(circuit)
			if err != nil {
				t.Fatalf("NewLayout(%q): %v", c.text, err)
			}

			ops := layout.Ops()
			if len(ops) != len(c.want.Wires) {
				t.Fatalf("NewLayout(%q) operation count = %d, want %d", c.text, len(ops), len(c.want.Wires))
			}

			for i, op := range ops {
				if got := op.QubitIDs(); !slices.Equal(got, []ir.Qubit{c.want.Wires[i]}) {
					t.Errorf("NewLayout(%q) operation[%d] wires = %v, want [%d]", c.text, i, got, c.want.Wires[i])
				}
			}

			if !ir.Equal(circuit, original) {
				t.Fatalf("NewLayout(%q) changed the input circuit", c.text)
			}

			result, err := executor.Execute(circuit)
			if err != nil {
				t.Fatalf("Execute(%q): %v", c.text, err)
			}

			if p := result.Q.Probability(); len(p) != 8 || !(p[c.want.State] > 1-1e-12) {
				t.Errorf("Execute(%q) probabilities = %v, want 8 states with probability 1 at %d", c.text, p, c.want.State)
			}
		})
	}
}

func TestExecute_readOnlyMeasurement(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		constant bool
		input    bool
		options  []executor.Option
	}{
		{
			name:     "constant",
			text:     `bit b=0; qubit q; b=measure q;`,
			constant: true,
		},
		{
			name:  "input",
			text:  `bit[2] b; qubit q; b[0]=measure q;`,
			input: true,
			options: []executor.Option{
				executor.WithInputs(map[string]any{
					"b": []bool{false, false},
				}),
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, original := checkIR(t, c.text, false)

			// Set the flags after compilation to exercise both consumers of hand-built IR.
			for _, program := range []*ir.Circuit{circuit, original} {
				decl := program.Ops[0].(*ir.Declaration)
				decl.Constant = c.constant
				decl.Input = c.input
			}

			if _, err := executor.Execute(circuit, c.options...); err == nil || !strings.Contains(err.Error(), "cannot assign") {
				t.Errorf("Execute(%q) error = %v, want error containing %q", c.text, err, "cannot assign")
			}

			if !ir.Equal(circuit, original) {
				t.Fatalf("Execute(%q) changed the input circuit", c.text)
			}

			if _, err := svg.NewLayout(circuit); err == nil || !strings.Contains(err.Error(), "cannot assign") {
				t.Errorf("NewLayout(%q) error = %v, want error containing %q", c.text, err, "cannot assign")
			}

			if !ir.Equal(circuit, original) {
				t.Errorf("NewLayout(%q) changed the input circuit", c.text)
			}
		})
	}
}

func TestSVG_rotationParameters(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []int
	}{
		{
			name: "skippedLoopOperand",
			text: `for int i in [0:1]{rx(int(true || i==1)*pi) q;}`,
			want: []int{1, 1},
		},
		{
			name: "updatedReadonlyArgument",
			text: `def getval(readonly array[int,1] a)->int{return a[0];} array[int,1] arr={0}; for int i in [0:1]{arr[0]=i;rx(getval(arr)*pi) q;}`,
			want: []int{0, 1},
		},
		{
			name: "updatedArray",
			text: `array[int,1] arr={0}; for int i in [0:1]{arr[0]=i;rx(arr[0]*pi) q;}`,
			want: []int{0, 1},
		},
		{
			name: "updatedArrayWord",
			text: `array[uint[2],1] arr={0}; arr[0]=2; rx(int(arr[0][0])*pi) q;`,
			want: []int{1},
		},
		{
			name: "fixedWidthSum",
			text: `uint[2] i=0; i=2; rx((i+i)*pi/4) q;`,
			want: []int{0},
		},
		{
			name: "wordIndex",
			text: `uint[2] i=0; i=2; rx(int(i[0])*pi) q;`,
			want: []int{1},
		},
		{
			name: "loopLocal",
			text: `for int i in [0:1] { int j=i; rx(j*pi) q; }`,
			want: []int{0, 1},
		},
		{
			name: "loopVector",
			text: `for int i in [0:1] { bit[2] a=bit[2](i); rx(int(a)*pi) q; }`,
			want: []int{0, 1},
		},
		{
			name: "loopBit",
			text: `for int i in [0:1] { bit a=bit(i); rx(int(a)*pi) q; }`,
			want: []int{0, 1},
		},
		{
			name: "loopAngle",
			text: `for int i in [0:1] { angle[4] a=i*pi; rx(a) q; }`,
			want: []int{0, 1},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			const prefix = `include "stdgates.inc"; qubit q; `
			circuit, _ := checkIR(t, prefix+c.text, false)
			diagram, err := svg.SVG(circuit, svg.DefaultConfig)
			if err != nil {
				t.Fatalf("SVG(%q): %v", c.text, err)
			}

			var doc struct {
				Text []string `xml:"text"`
			}
			if err := xml.Unmarshal([]byte(diagram), &doc); err != nil {
				t.Fatal(err)
			}

			var labels []string
			for _, label := range doc.Text {
				if strings.HasPrefix(label, "RX(") {
					labels = append(labels, label)
				}
			}

			if len(labels) != len(c.want) {
				t.Fatalf("SVG(%q) labels=%v, want %d rotations", c.text, labels, len(c.want))
			}

			for i, label := range labels {
				replay, err := compiler.Compile(prefix + "rx" + label[2:] + " q;")
				if err != nil {
					t.Errorf("Compile(%q): %v", label, err)
					continue
				}

				result, err := executor.Execute(replay)
				if err != nil {
					t.Errorf("Execute(%q): %v", label, err)
					continue
				}

				if p := result.Q.Probability(); !(p[c.want[i]] > 1-1e-12) {
					t.Errorf("rotation[%d] %q: probabilities=%v, want state %d", i, label, p, c.want[i])
				}
			}
		})
	}
}
