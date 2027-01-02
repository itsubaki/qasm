package executor_test

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itsubaki/q"
	"github.com/itsubaki/q/math/epsilon"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
)

func ExampleExecute() {
	circuit, err := compiler.Compile(`
		include "stdgates.inc";
		qubit q;
		x q;
		bit m = measure q;
		if (m) { reset q; }
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Clbits["m"])
	fmt.Println(result.Q.Probability())

	// Output:
	// [true]
	// [1 0]
}

func ExampleExecute_compoundMeasurement() {
	circuit, err := compiler.Compile(`
		OPENQASM 3.0;
		qubit q;
		reset q;
		U(pi, 0, pi) q;
		bit parity = "1";
		parity ^= measure q;
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Clbits["parity"])

	// Output:
	// [false]
}

func ExampleExecute_classicalOperations() {
	circuit, err := compiler.Compile(`
		OPENQASM 3.0;
		uint[32] count = 2;
		float[64] sum = count + 1.5;
		array[int[64], 2, 2] data = {{1, 2}, {3, 4}};
		array[int[64], 2] column = data[0:1, 0];
		angle[4] phase = angle[4]("1000");
	`)
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(result.Variables["sum"])
	fmt.Println(result.Variables["column"])
	fmt.Println(result.Variables["phase"] == math.Pi)

	// Output:
	// 3.5
	// [1 3]
	// true
}

func ExampleExecute_nop() {
	circuit, err := compiler.Compile(`
        qubit q;
        nop;
        nop q, q;
        U(+pi, 0, pi) q;
    `)
	if err != nil {
		panic(err)
	}

	result, err := executor.Execute(circuit)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%.0f\n", result.Q.Probability())

	// Output:
	// [0 1]
}

func TestExecute(t *testing.T) {
	type want struct {
		Variables map[string]any
		Clbits    map[string][]bool
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "mixedControlCounts",
			text: `
				def apply(readonly array[int,1] a, readonly array[int,#dim=1] b, qubit c, qubit d, qubit t) {
					ctrl(sizeof(a)) @ ctrl(sizeof(b)) @ U(pi,0,pi) c,d,t;
				}
				array[int,1] v;
				qubit[3] q;
				U(pi,0,pi) q[0:1];
				apply(v,v,q[0],q[1],q[2]);
				bit[3] b=measure q;
			`,
			want: want{
				Clbits: map[string][]bool{
					"b": {true, true, true},
				},
			},
		},
		{
			name: "arrayBitBuiltins",
			text: `
				array[bit,4] a={true,false,false,true};
				uint n=popcount(a);
				bit[4] leftBits=rotl(a,1);
				bit[4] rightBits=rotr(a[:],1);
			`,
			want: want{
				Variables: map[string]any{
					"n": uint(2),
				},
				Clbits: map[string][]bool{
					"leftBits":  {false, false, true, true},
					"rightBits": {true, true, false, false},
				},
			},
		},
		{
			name: "dynamicSliceWidths",
			text: `
				qubit[4] q;
				int i=1;
				let a=q[i:3];
				uint answer=sizeof(a[0:0])+sizeof(a[-2:-1]);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "dynamicMinimumMatches",
			text: `
				qubit[4] q;
				int i=1;
				let a=q[0] ++ q[i:1];
				ctrl @ U(0,0,0) a,q[2:3];
				uint answer=sizeof(a);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(2),
				},
			},
		},
		{
			name: "dynamicLastSliceDisjoint",
			text: `
				qubit[4] q;
				int i=1;
				let a=q[i:3];
				ctrl @ U(0,0,0) a[-1:-1],q[0];
				uint answer=sizeof(a);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "strideSkipsStop",
			text: `
				int i=0;
				qubit[4] q;
				let a=q[i:2:3] ++ q[3];
				U(pi,0,pi) a;
				bit[4] b=measure q;
				uint answer=uint[4](b);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(11),
				},
			},
		},
		{
			name: "dynamicStepSkipsStop",
			text: `
				int step=2;
				qubit[4] q;
				let a=q[0:step:3] ++ q[3];
				uint answer=sizeof(a);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "unalignedDynamicRegisters",
			text: `
				int i=1;
				qubit[3] q;
				let a=q[i:2] ++ q[0];
				ctrl @ U(0,0,0) a,q;
				uint answer=sizeof(a);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "defaultAngleLoop",
			text: `
				array[angle,2] a;
				uint answer=0;
				for bit[64] b in a {answer+=sizeof(b);}
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(128),
				},
			},
		},
		{
			name: "explicitAngleLoop",
			text: `
				array[angle[4],2] a;
				uint answer=0;
				for bit[4] b in a {answer+=sizeof(b);}
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(8),
				},
			},
		},
		{
			name: "selectedDistinctTargets",
			text: `
				bit[2] b;
				b[{0,0,1}][1:2]="11";
				uint answer=uint[2](b);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "independentDynamicAliases",
			text: `
				int i=0;
				qubit[2] q;
				let a=q[i];
				i=1;
				let b=q[i];
				U(pi,0,pi) a;
				ctrl @ U(pi,0,pi) a,b;
				bit[2] result=measure q;
				uint answer=uint[2](result);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "distinctRangeMembers",
			text: `
				int i=1;
				qubit[3] q;
				let a=q[i:2] ++ q[0];
				U(pi,0,pi) a[0];
				ctrl @ U(pi,0,pi) a[0],a[1];
				bit[3] result=measure a;
				uint answer=uint[3](result);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(6),
				},
			},
		},
		{
			name: "matchingRowLoopWidth",
			text: `
				array[bit,2,2] a={"01","10"};
				uint answer=0;
				for bit[2] b in a {answer+=uint[2](b);}
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "disjointBroadcastLanes",
			text: `
				qubit[2] q;
				let reversed=q[1:-1:0];
				U(pi,0,pi) q[0];
				ctrl @ U(pi,0,pi) q,reversed;
				bit[2] b=measure q;
				uint answer=uint[2](b);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(1),
				},
			},
		},
		{
			name: "bitRowCondition",
			text: `
				bit[2] b="01";
				array[bit,2] row=array[bit,2](b);
				row^="11";
				uint answer=0;
				if(row){answer=uint[2](row);}
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(2),
				},
			},
		},
		{
			name: "dynamicRangeAndDeferredWidth",
			text: `
				def count(readonly array[int,#dim=1] a, int step) -> uint {
					bit[sizeof(a)] b;
					uint n=0;
					for int i in [0:step:int(sizeof(b))-1] { n+=1; }
					return n;
				}
				array[int,5] v;
				uint answer=count(v,2);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "forwardPartialSlice",
			text: `
				def columns(readonly array[int,#dim=2] x) -> uint { return sizeof(x,1); }
				def forward(readonly array[int,#dim=2] a) -> uint { return columns(a[:]); }
				array[int,2,3] v;
				uint answer=forward(v);
			`,
			want: want{
				Variables: map[string]any{
					"answer": uint(3),
				},
			},
		},
		{
			name: "singleWordBitWidth",
			text: `
				int[4] a=3;
				uint[4] b=2;
				angle[4] c=pi;
				uint total=sizeof(a[0])+sizeof(b[1])+sizeof(c[-1]);
			`,
			want: want{
				Variables: map[string]any{
					"total": uint(3),
				},
			},
		},
		{
			name: "capturedSizeofWidth",
			text: `
				array[int,3] a;
				const uint n = sizeof(a);
				uint[n] b = 5;
				bit[3] result;
				if (true) {
					const int n = 2;
					result = bit[3](b);
				}
			`,
			want: want{
				Clbits: map[string][]bool{
					"result": {true, false, true},
				},
			},
		},
		{
			name: "dynamicSliceWidth",
			text: `bit[4] a="1100"; int endIndex=1; uint[2] n=uint[2](a[0:endIndex]);`,
			want: want{
				Variables: map[string]any{
					"n": uint(3),
				},
			},
		},
		{
			name: "sevenDimensions",
			text: `array[int,1,1,1,1,1,1,2] a; uint n=sizeof(a,6);`,
			want: want{
				Variables: map[string]any{
					"n": uint(2),
				},
			},
		},
		{
			name: "capturedCastWidth",
			text: `const int n=4; uint[n] x=5; bit[4] y; if(true){const int n=3; y=bit[4](x);}`,
			want: want{
				Clbits: map[string][]bool{
					"y": {false, true, false, true},
				},
			},
		},
		{
			name: "explicitFloatAngle",
			text: `int i=0; angle[4] a=angle[4](float(i)); bit[4] b=bit[4](a);`,
			want: want{
				Clbits: map[string][]bool{
					"b": {false, false, false, false},
				},
			},
		},
		{
			name: "sizeofParameter",
			text: `
				def width(readonly array[int, #dim=2] a) -> uint {
					const uint n = sizeof(a[0]);
					bit[n] b;
					return sizeof(b);
				}
				array[int, 2, 5] a;
				uint rows = sizeof(a);
				uint cols = sizeof(a, 1);
				uint selected = width(a[:, 0:2:4]);
				uint full = width(a);
			`,
			want: want{
				Variables: map[string]any{
					"rows":     uint(2),
					"cols":     uint(5),
					"selected": uint(3),
					"full":     uint(5),
				},
			},
		},
		{
			name: "sizeofRegister",
			text: `qubit[3] q; let a=q[1:2]; const uint n=sizeof(a); bit[n] b="01"; uint count=sizeof(b);`,
			want: want{
				Variables: map[string]any{
					"count": uint(2),
				},
				Clbits: map[string][]bool{
					"b": {false, true},
				},
			},
		},
		{
			name: "rotateUint",
			text: `uint[6] a=37; uint count=popcount(a); uint[6] left=rotl(a,3); uint[6] right=rotr(a,-9); bit[6] bits=bit[6](left);`,
			want: want{
				Variables: map[string]any{
					"a":     uint(37),
					"count": uint(3),
					"left":  uint(44),
					"right": uint(44),
				},
				Clbits: map[string][]bool{
					"bits": {true, false, true, true, false, false},
				},
			},
		},
		{
			name: "rotateAngle",
			text: `angle[4] a=pi; bit[4] b=bit[4](rotr(a,1)); uint n=popcount(a);`,
			want: want{
				Variables: map[string]any{
					"n": uint(1),
				},
				Clbits: map[string][]bool{
					"b": {false, true, false, false},
				},
			},
		},
		{
			name: "rotateConstant",
			text: `const bit[8] a="00101010"; const bit[8] b=rotl(a,3); const uint n=popcount(b); bit[n] c="101"; bit[8] d=rotr(b,3);`,
			want: want{
				Clbits: map[string][]bool{
					"b": {false, true, false, true, false, false, false, true},
					"c": {true, false, true},
					"d": {false, false, true, false, true, false, true, false},
				},
			},
		},
		{
			name: "unsignedCompoundEvaluatesIndexOnce",
			text: `
				def selectBit(mutable array[uint[4],2] a) -> int {
					a[0] = 15;
					a[1] += 1;
					return 0;
				}
				def update(mutable array[uint[4],2] a) -> bit {
					a[0] = 9;
					return true;
				}
				array[uint[4],2] a = {0,0};
				a[0][selectBit(a)] ^= update(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						uint(1),
						uint(1),
					},
				},
			},
		},
		{
			name: "bitArrayExplicitRegister",
			text: `array[bit,2] result; result = bit[2](uint[2](2));`,
			want: want{
				Variables: map[string]any{
					"result": []any{true, false},
				},
			},
		},
		{
			name: "explicitArrayInitializer",
			text: `array[float,2] a = {1.9,2.1}; array[int,2] result = array[int,2](a);`,
			want: want{
				Variables: map[string]any{
					"result": []any{int64(1), int64(2)},
				},
			},
		},
		{
			name: "feedback",
			text: `include "stdgates.inc"; qubit q; x q;
				bit m = measure q; int count = 0;
				while (m) { count += 1; if (count == 2) { reset q; }
					m = measure q; if (!m) { break; } continue; }
				if (!m) { count += 1; } else { count = 100; }`,
			want: want{
				Variables: map[string]any{
					"count": int64(3),
				},
				Clbits: map[string][]bool{
					"m": {
						false,
					},
				},
			},
		},
		{
			name: "loops and end",
			text: `int total = 0; for int i in [4:-1:0] {
				if (i == 3) { continue; } if (i == 1) { break; } total += i; }
				for int j in {2, 3} { total += j; } end; total = -1;`,
			want: want{
				Variables: map[string]any{
					"total": int64(11),
				},
			},
		},
		{
			name: "lexical scope and recursion",
			text: `const int n = 2;
				def f(int x) -> int { if (x == 0) { return n; } return f(x-1) + 1; }
				int result; { int n = 100; result = f(3); }`,
			want: want{
				Variables: map[string]any{
					"n":      int64(2),
					"result": int64(5),
				},
			},
		},
		{
			name: "return measurement",
			text: `include "stdgates.inc";
				def readout(qubit q) -> bit { x q; return measure q; }
				qubit q; bit m = readout(q);`,
			want: want{
				Clbits: map[string][]bool{
					"m": {
						true,
					},
				},
			},
		},
		{
			name: "arrays and alias",
			text: `include "stdgates.inc";
				qubit[3] q; let a = q[{2, 0}]; x a;
				bit[3] m = measure q; m[{2, 0}] = m[{0, 2}];
				array[int[32], 2, 2] data = {{1, 2}, {3, 4}};
				data[1, 0] += 5; int n = data[1][0];`,
			want: want{
				Variables: map[string]any{
					"data": []any{
						[]any{
							int64(1),
							int64(2),
						},
						[]any{
							int64(8),
							int64(4),
						},
					},
					"n": int64(8),
				},
				Clbits: map[string][]bool{
					"m": {
						true,
						false,
						true,
					},
				},
			},
		},
		{
			name: "array reference parameters",
			text: `def f(readonly array[int[32], #dim=2] a, mutable array[float, 2] b) -> int {
					b[1] = a[1, 0]; return a[0, 1]; }
				array[int[32], 2, 2] a = {{1, 2}, {3, 4}};
				array[float, 2] b = {0.0, 0.0}; int result = f(a, b);`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{
							int64(1),
							int64(2),
						},
						[]any{
							int64(3),
							int64(4),
						},
					},
					"b": []any{
						0.0,
						3.0,
					},
					"result": int64(2),
				},
			},
		},
		{
			name: "switch matching before default",
			text: `bit[2] m = "10"; int result;
				switch (uint[2](m)) { case 1, 2 { result = 7; } default { result = 100; } }`,
			want: want{
				Variables: map[string]any{
					"result": int64(7),
				},
				Clbits: map[string][]bool{
					"m": {
						true,
						false,
					},
				},
			},
		},
		{
			name: "bitwise and casts",
			text: `bit[4] a = "1010"; bit[4] b = ~a;
				b ^= "0011"; b <<= 1; a[0:2] = "011";
				uint[4] u = 15; u += 1; int[4] i = 15;
				float f = sqrt(4) + sin(pi/2) + mod(5, 2);`,
			want: want{
				Variables: map[string]any{
					"u": uint(0),
					"i": int64(-1),
					"f": 4.0,
				},
				Clbits: map[string][]bool{
					"a": {
						false,
						true,
						true,
						false,
					},
					"b": {
						true,
						true,
						false,
						false,
					},
				},
			},
		},
		{
			name: "short circuit",
			text: `bool a = false && (1/0 == 0); bool b = true || (1/0 == 0);`,
			want: want{
				Variables: map[string]any{
					"a": false,
					"b": true,
				},
			},
		},
		{
			name: "for loop reads integer array before mutation",
			text: `
				array[int, 2] a = {1, 2};
				int result = 0;
				for int v in a {
					result = result * 10 + v;
					a[1] = 3;
				}
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(1),
						int64(3),
					},
					"result": int64(12),
				},
			},
		},
		{
			name: "for loop reads bit register array before mutation",
			text: `
				array[bit[2], 2] a = {"01", "10"};
				int result = 0;
				for int v in a {
					result = result * 10 + v;
					a[1] = "11";
				}
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							true,
						},
						[]bool{
							true,
							true,
						},
					},
					"result": int64(12),
				},
			},
		},
		{
			name: "loop assignments affect only the current iteration",
			text: `
				int total = 0;
				for int i in [1:3] { i += 1; total += i; }
				array[int,2] a = {2,3};
				for int j in a { j *= 2; total += j; }
				bit[2] bits = "10";
				for bit b in bits { b = ~b; total += int(b); }
			`,
			want: want{
				Variables: map[string]any{
					"total": int64(20),
					"a":     []any{int64(2), int64(3)},
				},
				Clbits: map[string][]bool{
					"bits": {true, false},
				},
			},
		},
		{
			name: "loop bit vector is a writable copy",
			text: `
				array[bit[2],2] a = {"10","01"};
				int total = 0;
				for bit[2] b in a { b[0] = 1; total += uint[2](b); }
			`,
			want: want{
				Variables: map[string]any{
					"total": int64(5),
					"a": []any{
						[]bool{true, false},
						[]bool{false, true},
					},
				},
			},
		},
		{
			name: "measure into bit array and copy to register",
			text: `
				qubit[2] q;
				U(pi,0,pi) q[0];
				array[bit,2] a = measure q;
				bit[2] b = a;
				reset q;
				a = measure q;
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{false, false},
				},
				Clbits: map[string][]bool{
					"b": {true, false},
				},
			},
		},
		{
			name: "bit array and register assignments copy cells",
			text: `
				bit[3] b = "101";
				array[bit,3] a = b;
				b = "010";
				a[1:2] = b[0:1];
				b = a;
				a[0] = 0;
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{false, false, true},
				},
				Clbits: map[string][]bool{
					"b": {true, false, true},
				},
			},
		},
		{
			name: "mutable array views share register cells and bit parameters copy",
			text: `
				def setFirst(mutable array[bit,#dim=1] v) { v[0] = 1; }
				def first(readonly array[bit,2] v) -> bit { return v[0]; }
				def clear(bit[2] v) { v[0] = 0; }
				bit[3] b = "000";
				setFirst(b[1:2]);
				bit seen = first(b[1:2]);
				array[bit,2] a = b[1:2];
				clear(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{true, false},
				},
				Clbits: map[string][]bool{
					"b":    {false, true, false},
					"seen": {true},
				},
			},
		},
		{
			name: "bit array argument is copied before later mutation",
			text: `
				def change(mutable array[bit,2] v) -> bit { v[0] = 0; return 1; }
				def take(bit[2] v, bit flag) -> bit[2] { return v; }
				array[bit,2] a = {true,false};
				bit[2] b = take(a,change(a));
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{false, false},
				},
				Clbits: map[string][]bool{
					"b": {true, false},
				},
			},
		},
		{
			name: "for loop reads scalar bit array before mutation",
			text: `
				array[bit, 2] a = {true, false};
				int result = 0;
				for int v in a {
					result = result * 10 + v;
					a[1] = true;
				}
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						true,
						true,
					},
					"result": int64(10),
				},
			},
		},
		{
			name: "sliced arrays and overlapping assignment",
			text: `array[int, 3] a = {1, 2, 3}; a[2:-2:0] = a[0:2:2];
				int sum = 0; for int i in a { sum += i; }`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(3),
						int64(2),
						int64(1),
					},
					"sum": int64(6),
				},
			},
		},
		{
			name: "classical register parameters",
			text: `def f(bit[2] bits) -> bit[2] { bits[0] = true; return bits; }
                bit[2] b = "00"; bit[2] out = f(b); bool eq = out == 2;`,
			want: want{
				Variables: map[string]any{
					"eq": true,
				},
				Clbits: map[string][]bool{
					"b": {
						false,
						false,
					},
					"out": {
						true,
						false,
					},
				},
			},
		},
		{
			name: "array of bit registers",
			text: `array[bit[2], 2] a = {"00", "10"}; a[0][1] = true; bit[2] out = a[0];`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							true,
						},
						[]bool{
							true,
							false,
						},
					},
				},
				Clbits: map[string][]bool{
					"out": {
						false,
						true,
					},
				},
			},
		},
		{
			name: "bitRowCastCopiesCells",
			text: `
				array[bit,2,3] rows = {"010","101"};
				array[bit[3],2] packed = array[bit[3],2](rows);
				array[bit,2,3] unpacked = array[bit,2,3](packed);
				rows[0,0] = true;
				packed[1][0] = false;
				bit[3] first = packed[0];
				bit[3] second = unpacked[1];
			`,
			want: want{
				Clbits: map[string][]bool{
					"first":  {false, true, false},
					"second": {true, false, true},
				},
			},
		},
		{
			name: "emptyArrayBitCasts",
			text: `
				array[bit,0,2] bits;
				array[bit[2],0] packed = array[bit[2],0](bits);
				array[bit,0,2] unpacked = array[bit,0,2](packed);
			`,
			want: want{
				Variables: map[string]any{
					"bits":     []any{},
					"packed":   []any{},
					"unpacked": []any{},
				},
			},
		},
		{
			name: "empty multidimensional array references",
			text: `def f(mutable array[int, 0, 2] a) {} array[int, 0, 2] a; f(a);`,
			want: want{
				Variables: map[string]any{
					"a": []any{},
				},
			},
		},
		{
			name: "compound integer value before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[int[64], 1] a) -> int[64] {
					a[0] = 9;
					return 2;
				}
				array[int[64], 1] a = {5};
				a[0] += rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(7),
					},
				},
			},
		},
		{
			name: "compound scalar bit value before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit, 1] a) -> bit {
					a[0] = "0";
					return "1";
				}
				array[bit, 1] a = {"1"};
				a[0] ^= rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						false,
					},
				},
			},
		},
		{
			name: "compound bit register copied before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit[2], 1] a) -> bit[2] {
					a[0] = "00";
					return "01";
				}
				array[bit[2], 1] a = {"10"};
				a[0] ^= rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							true,
							true,
						},
					},
				},
			},
		},
		{
			name: "binary scalar bit value before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit, 1] a) -> bit {
					a[0] = "0";
					return "1";
				}
				array[bit, 1] a = {"1"};
				bit result = a[0] ^ rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						false,
					},
				},
				Clbits: map[string][]bool{
					"result": {
						false,
					},
				},
			},
		},
		{
			name: "binary bit register copied before right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit[2], 1] a) -> bit[2] {
					a[0] = "00";
					return "01";
				}
				array[bit[2], 1] a = {"10"};
				bit[2] result = a[0] ^ rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							false,
						},
					},
				},
				Clbits: map[string][]bool{
					"result": {
						true,
						true,
					},
				},
			},
		},
		{
			name: "scalar bit argument copied before later argument",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit, 1] a) -> bit {
					a[0] = "0";
					return "1";
				}
				def combine(bit left, bit right) -> bit {
					return left ^ right;
				}
				array[bit, 1] a = {"1"};
				bit result = combine(a[0], rhs(a));
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						false,
					},
				},
				Clbits: map[string][]bool{
					"result": {
						false,
					},
				},
			},
		},
		{
			name: "bit register argument copied before later argument",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[bit[2], 1] a) -> bit[2] {
					a[0] = "00";
					return "01";
				}
				def combine(bit[2] left, bit[2] right) -> bit[2] {
					return left ^ right;
				}
				array[bit[2], 1] a = {"10"};
				bit[2] result = combine(a[0], rhs(a));
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]bool{
							false,
							false,
						},
					},
				},
				Clbits: map[string][]bool{
					"result": {
						true,
						true,
					},
				},
			},
		},
		{
			name: "short circuit skips right operand",
			text: `
				OPENQASM 3.0;
				def rhs(mutable array[int[64], 1] a) -> bool {
					a[0] += 1;
					return true;
				}
				array[int[64], 1] a = {0};
				bool conjunction = false && rhs(a);
				bool disjunction = true || rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(0),
					},
					"conjunction": false,
					"disjunction": true,
				},
			},
		},
		{
			name: "compound target index evaluated once",
			text: `
				OPENQASM 3.0;
				def index(mutable array[int[64], 2] a) -> int[64] {
					a[1] += 1;
					return 0;
				}
				def rhs(mutable array[int[64], 2] a) -> int[64] {
					a[0] = 9;
					return 2;
				}
				array[int[64], 2] a = {5, 0};
				a[index(a)] += rhs(a);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						int64(7),
						int64(1),
					},
				},
			},
		},
		{
			name: "column read",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1, 0];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(1),
						int64(3),
					},
					"a": []any{
						[]any{
							int64(1),
							int64(2),
						},
						[]any{
							int64(3),
							int64(4),
						},
					},
				},
			},
		},
		{
			name: "column assignment",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				array[int[64], 3, 2] b = {{7, 8}, {9, 10}, {11, 12}};
				a[1:2, 0] = b[0:1, 1];
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{
							int64(1),
							int64(2),
						},
						[]any{
							int64(8),
							int64(4),
						},
						[]any{
							int64(10),
							int64(6),
						},
					},
				},
			},
		},
		{
			name: "reversed column",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				array[int[64], 3] result = a[2:-1:0, 1];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(6),
						int64(4),
						int64(2),
					},
				},
			},
		},
		{
			name: "rectangular slice",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 3] a = {{1, 2, 3}, {4, 5, 6}, {7, 8, 9}};
				array[int[64], 2, 2] result = a[0:1, 1:2];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						[]any{
							int64(2),
							int64(3),
						},
						[]any{
							int64(5),
							int64(6),
						},
					},
				},
			},
		},
		{
			name: "three dimensions",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2, 2] a = {{{1, 2}, {3, 4}}, {{5, 6}, {7, 8}}};
				array[int[64], 2] result = a[0:1, 1, 0];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(3),
						int64(7),
					},
				},
			},
		},
		{
			name: "mutable column argument",
			text: `
				OPENQASM 3.0;
				def update(mutable array[int[64], 2] column) {
				    column[0] = 9;
				    column[1] = 8;
				}
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				update(a[0:1, 1]);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{
							int64(1),
							int64(9),
						},
						[]any{
							int64(3),
							int64(8),
						},
					},
				},
			},
		},
		{
			name: "overlapping column assignment",
			text: `
				OPENQASM 3.0;
				array[int[64], 3, 2] a = {{1, 2}, {3, 4}, {5, 6}};
				a[1:2, 0] = a[0:1, 0];
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{
							int64(1),
							int64(2),
						},
						[]any{
							int64(1),
							int64(4),
						},
						[]any{
							int64(3),
							int64(6),
						},
					},
				},
			},
		},
		{
			name: "column index evaluated once",
			text: `
				OPENQASM 3.0;
				def column(mutable array[int[64], 1] calls) -> int[64] {
				    calls[0] += 1;
				    return 0;
				}
				array[int[64], 1] calls = {0};
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1, column(calls)];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(1),
						int64(3),
					},
					"calls": []any{
						int64(1),
					},
				},
			},
		},
		{
			name: "separate brackets retain their meaning",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 2] result = a[0:1][0];
				array[int[64], 2] column = a[0:1, 0];
			`,
			want: want{
				Variables: map[string]any{
					"result": []any{
						int64(1),
						int64(2),
					},
					"column": []any{
						int64(1),
						int64(3),
					},
				},
			},
		},
		{
			name: "array cast uses constant dimensions",
			text: `
				const uint n = 1;
				array[int,2] a = {3,4};
				int last = array[int,n+1](a)[-1];
			`,
			want: want{
				Variables: map[string]any{
					"last": int64(4),
				},
			},
		},

		{
			name: "array literal captures a slice before later mutation",
			text: `
				def mutate(mutable array[int,2] v) -> int {
					v[0] = 9;
					return 2;
				}
				array[int,2] v = {3,4};
				array[int,2,2] a = {v[:], {mutate(v),0}};
			`,
			want: want{
				Variables: map[string]any{
					"v": []any{int64(9), int64(4)},
					"a": []any{
						[]any{int64(3), int64(4)},
						[]any{int64(2), int64(0)},
					},
				},
			},
		},
		{
			name: "array literal captures bit cells before later mutation",
			text: `
				def change(mutable array[bit,2] v) -> bit {
					v[0] = 0;
					return 1;
				}
				array[bit,2] v = {true,false};
				array[bit,2,2] a = {v, {change(v),true}};
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{true, false},
						[]any{true, true},
					},
				},
			},
		},
		{
			name: "explicit array cast before assignment",
			text: `
				array[int,1,2] a;
				array[float,1,2] b = {{1.7,2.9}};
				a = array[int,1,2](b);
			`,
			want: want{
				Variables: map[string]any{
					"a": []any{
						[]any{int64(1), int64(2)},
					},
				},
			},
		},
		{
			name: "angle division retains the quotient type and width",
			text: `
				angle[4] a = 7*pi/8;
				angle[4] b = pi/4;
				uint[4] d = 2;
				bit[4] ratio = bit[4](a / b);
				bit[4] half = bit[4](a / d);
				a /= d;
				bit[4] updated = bit[4](a);
			`,
			want: want{
				Clbits: map[string][]bool{
					"ratio":   {false, false, true, true},
					"half":    {false, false, true, true},
					"updated": {false, false, true, true},
				},
			},
		},
		{
			name: "empty return",
			text: `
				array[int, 1] state = {0};
				def f(mutable array[int, 1] a) { if (true) { return; } a[0] = 1; }
				f(state);
				int touched = state[0];
				int after = 2;
			`,
			want: want{
				Variables: map[string]any{
					"touched": int64(0),
					"after":   int64(2),
				},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, executor.WithMaxSteps(10000))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		for name, expected := range c.want.Variables {
			if got := result.Variables[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: %s: got=%v (%T), want=%v (%T)", c.name, name, got, got, expected, expected)
			}
		}

		for name, expected := range c.want.Clbits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, expected)
			}
		}
	}
}

func TestExecute_clbits(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "shadowedArrayRank",
			text: `const int n=1; def f(readonly array[int,#dim=n] a)->bit {const int n=2; switch(a[0]){case 1{return true;}} return false;} array[int,2] v={1,0}; bit b=f(v);`,
			want: "1",
		},
		{
			name: "integerScaledAngleSwitch",
			text: `angle[3] a=pi/2; bit b; switch((2*a)/a){case 2{b=true;}}`,
			want: "1",
		},
		{
			name: "mixedBitwiseLeftBit",
			text: `bit a=true; bit[1] b=bit[1](angle[1](a & true));`,
			want: "1",
		},
		{
			name: "mixedBitwiseRightBit",
			text: `bit a=true; bit[1] b=bit[1](angle[1](true & a));`,
			want: "1",
		},
		{
			name: "wordSubscriptComparison",
			text: `uint[4] v=5; bit b=v[0]<"1";`,
			want: "1",
		},
		{
			name: "wordNestedSubscript",
			text: `uint[4] v=5; bit b=v[1][0];`,
			want: "1",
		},
		{
			name: "wordNestedWrite",
			text: `uint[4] v=5; v[0][0]=true; bit[4] b=v;`,
			want: "1101",
		},
		{
			name: "signedSlice",
			text: `int[4] n=-3; bit[2] b=n[0:1];`,
			want: "11",
		},
		{
			name: "signedSignBitWrite",
			text: `int[4] n=5; n[0]=1; bit b=n==-3;`,
			want: "1",
		},
		{
			name: "angleSliceWrite",
			text: `angle[4] a=pi; a[-2:-1]="11"; bit[4] b=bit[4](a);`,
			want: "1011",
		},
		{
			name: "angleElementSlice",
			text: `array[angle[4],1] a={pi}; a[0][0]^=true; bit[4] b=bit[4](a[0]);`,
			want: "0000",
		},
		{
			name: "signedAngleDivision",
			text: `angle[4] a=7*pi/8; a/=2; bit[4] b=bit[4](a);`,
			want: "0011",
		},
		{
			name: "angleNarrowEven",
			text: `angle[4] a=angle[4]("0101"); bit[3] b=bit[3](angle[3](a));`,
			want: "010",
		},
		{
			name: "angleNarrowOdd",
			text: `angle[4] a=angle[4]("0111"); bit[3] b=bit[3](angle[3](a));`,
			want: "100",
		},
		{
			name: "constantRankAndIntegerSwitch",
			text: `const int n=1; def f(readonly array[int,#dim=n] a)->bit {switch(a[0]){case 2{return true;}} return false;} array[int,1] v={2}; bit b=f(v);`,
			want: "1",
		},
		{
			name: "physicalQubitInSubroutine",
			text: "def clear(qubit a) { reset a; } def f() { U(pi,0,pi) $0; clear($0); } f(); bit b = measure $0;",
			want: "0",
		},
		{
			name: "qubitParameterSize",
			text: `const uint n=2; def f(qubit[n] a){U(pi,0,0) a[1];} qubit[2] q; f(q); bit b=measure q[1];`,
			want: "1",
		},
		{
			name: "uintNegativeRangeMatchesIndex",
			text: `uint[4] v=5; bit[1] b=v[-1:-1] & v[-1];`,
			want: "1",
		},
		{
			name: "scalarBitOrder",
			text: `bit low=false; bit high=true; bit b=low<high;`,
			want: "1",
		},
		{
			name: "emptyCaseSkipsDefault",
			text: `bit b=false; switch(1){case 1 {} default {b=true;}}`,
			want: "0",
		},
		{
			name: "uintSingleBitCompound",
			text: `uint[4] v=5; v[0]^="1"; bit[4] b=v;`,
			want: "1101",
		},
		{
			name: "uintSingleBitAnd",
			text: `uint[4] v=5; bit[1] b=v[1] & "1";`,
			want: "1",
		},
		{
			name: "uintSingleBitOr",
			text: `uint[4] v=5; bit[1] b="0" | v[1];`,
			want: "1",
		},
		{
			name: "negativeUintIndex",
			text: `uint[4] v=5; bit b=v[-1];`,
			want: "1",
		},
		{
			name: "negativeUintAssignment",
			text: `uint[4] v=5; v[-4]=true; v[-1]^=true; bit[4] b=v;`,
			want: "1100",
		},
		{
			name: "negativeUintSet",
			text: `uint[4] v=5; bit[2] b=v[{-1,-2}];`,
			want: "10",
		},
		{
			name: "constantWidthAndControl",
			text: `const int n=2; bit[n-1] b; qubit[2] q; negctrl(n-1) @ U(pi,0,0) q[0],q[1]; b[0]=measure q[1];`,
			want: "1",
		},
		{
			name: "localConstantCase",
			text: `bit b; if(true){const int n=2; switch(3){case n+1 {b=true;}}}`,
			want: "1",
		},
		{
			name: "unsignedReadAfterIndexMutation",
			text: `
				def change(mutable array[uint[4],1] v) -> int {
					v[0] = 15;
					return 0;
				}
				array[uint[4],1] a;
				bit b = a[0][change(a)];
			`,
			want: "1",
		},
		{
			name: "unsignedCompoundAfterIndexMutation",
			text: `
				def change(mutable array[uint[4],1] v) -> int {
					v[0] = 15;
					return 0;
				}
				array[uint[4],1] a;
				a[0][change(a)] ^= true;
				bit[4] b = bit[4](a[0]);
			`,
			want: "0111",
		},
		{
			name: "unsignedNestedReadAfterIndexMutation",
			text: `
				def change(mutable array[uint[4],1] v) -> int {
					v[0] = 15;
					return 0;
				}
				array[uint[4],1] a;
				bit b = a[0][1:3][change(a)];
			`,
			want: "1",
		},
		{
			name: "unsignedNestedCompoundAfterIndexMutation",
			text: `
				def change(mutable array[uint[4],1] v) -> int {
					v[0] = 15;
					return 0;
				}
				array[uint[4],1] a;
				a[0][1:3][change(a)] ^= true;
				bit[4] b = bit[4](a[0]);
			`,
			want: "1011",
		},
		{
			name: "unsizedAngleRatioIsUnsigned",
			text: `angle a = 7*pi/8; angle b0 = pi/4; bit[4] b = bit[4](uint[4](a / b0));`,
			want: "0011",
		},
		{
			name: "scalarBitAngleRoundTrip",
			text: `bit v = true; bit[1] b = bit[1](angle[1](v));`,
			want: "1",
		},
		{
			name: "scalarBitAngleFromFunction",
			text: `def f() -> bit { return true; } bit[1] b = bit[1](angle[1](f()));`,
			want: "1",
		},
		{
			name: "scalarBitAngleFromCast",
			text: `bit[1] b = bit[1](angle[1](bit(true)));`,
			want: "1",
		},
		{
			name: "scalarBitAngleFromIndex",
			text: `bit[2] v = "10"; bit[1] b = bit[1](angle[1](v[0]));`,
			want: "1",
		},
		{
			name: "reorderedMeasurementTargets",
			text: `qubit[2] q; U(pi, 0, pi) q[0]; bit[2] b; b[{1, 0}] = measure q;`,
			want: "01",
		},
		{
			name: "physicalQubitArgument",
			text: `gate flip a { U(pi, 0, pi) a; } def f(qubit a) { flip a; } reset $0; f($0); bit b = measure $0;`,
			want: "1",
		},
		{
			name: "concatenateDisjointSlices",
			text: `qubit[3] q; let a = q[2:2] ++ q[0:1]; U(pi, 0, pi) a[0]; bit[3] b = measure q;`,
			want: "001",
		},
		{
			name: "indexRegisterSlice",
			text: `qubit[3] q; U(pi, 0, pi) q[0:1][1]; bit[3] b = measure q;`,
			want: "010",
		},
		{
			name: "singleQubitRegisterIndex",
			text: `qubit[1] q; U(pi, 0, pi) q[0]; bit b = measure q[0];`,
			want: "1",
		},
		{
			name: "rangeStepSkipsValidStop",
			text: `qubit[4] q; U(pi, 0, pi) q[-2:3:3]; bit[4] b = measure q;`,
			want: "0010",
		},
		{
			name: "negativeQubitIndex",
			text: `qubit[3] q; U(pi,0,pi) q[-1]; bit[3] b=measure q;`,
			want: "001",
		},
		{
			name: "negativeAliasIndex",
			text: `qubit[3] q; let a=q[2:2] ++ q[0:1]; let last=a[-1]; U(pi,0,pi) last; bit[3] b=measure q;`,
			want: "010",
		},
		{
			name: "negativeSliceIndex",
			text: `qubit[3] q; U(pi,0,pi) q[0:1][-1]; bit[3] b=measure q;`,
			want: "010",
		},
		{
			name: "negativeSetIndices",
			text: `qubit[3] q; U(pi,0,pi) q[{-1,-3}]; bit[3] b=measure q;`,
			want: "101",
		},
		{
			name: "negativeBitReadWrite",
			text: `bit[3] b="000"; b[-1]=true; b[-3]=b[-1];`,
			want: "101",
		},
		{
			name: "negativeBitSet",
			text: `bit[3] b="000"; b[{-1,-3}]="10"; b[1]=b[{-1,0}][0];`,
			want: "011",
		},
		{
			name: "negativeMeasurement",
			text: `qubit[2] q; U(pi,0,pi) q[1]; bit[3] b="000"; b[{-1,-3}]=measure q[{-1,0}];`,
			want: "001",
		},
		{
			name: "negativeRegisterRange",
			text: `qubit[3] q; let last = q[-2:-1]; U(pi, 0, pi) last; bit[3] b = measure q;`,
			want: "011",
		},
		{
			name: "reverseRegisterRange",
			text: `qubit[3] q; U(pi, 0, pi) q[2]; let last = q[-1:-1:-2]; bit[2] b = measure last;`,
			want: "10",
		},
		{
			name: "leftShiftAngle",
			text: `angle[4] a = 9*(pi/8); bit[4] b = bit[4](a << 2);`,
			want: "0100",
		},
		{
			name: "rightShiftAngle",
			text: `angle[4] a = 9*(pi/8); bit[4] b = bit[4](a >> 2);`,
			want: "0010",
		},
		{
			name: "unsignedRegisterOrder",
			text: `const uint[8] v = 166; const bit[4] b = v[0:3];`,
			want: "1010",
		},
		{
			name: "unsignedBitSelection",
			text: `uint[4] v = 10; bit b = v[0];`,
			want: "1",
		},
		{
			name: "unsignedExpressionSelection",
			text: `uint[4] v = 10; bit[3] b = (~v)[{3,0,1}];`,
			want: "101",
		},
		{
			name: "unsignedIndexedWrites",
			text: `uint[4] v = 0; v[0] = 1; v[1:3] = "110"; v[1:3][1] ^= true; bit[4] b = bit[4](v);`,
			want: "1100",
		},
		{
			name: "unsignedWritePreservesOtherBitsChangedByRHS",
			text: `
				def change(mutable array[uint[4],1] a) -> bit { a[0] = 1; return 1; }
				array[uint[4],1] a;
				a[0][0] = change(a);
				bit[4] b = bit[4](a[0]);
			`,
			want: "1001",
		},
		{
			name: "angleBitwiseCompound",
			text: `
				angle[4] a = angle[4]("1010");
				angle[4] mask = angle[4]("1100");
				a &= mask;
				a |= angle[4]("0011");
				a ^= mask;
				bit[4] b = bit[4](~a);
			`,
			want: "1000",
		},
		{
			name: "negateUnsignedWithinWidth",
			text: `uint[4] v = 3; bit[4] b = bit[4](-v);`,
			want: "1101",
		},
		{
			name: "castBoolToBitRegister",
			text: `bit[1] b = bit[1](true);`,
			want: "1",
		},
		{
			name: "scalar xor",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				U(pi, 0, pi) q;
				bit b = "1";
				b ^= measure q;
			`,
			want: "0",
		},
		{
			name: "scalar and",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				bit b = "1";
				b &= measure q;
			`,
			want: "0",
		},
		{
			name: "scalar or",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				U(pi, 0, pi) q;
				bit b = "0";
				b |= measure q;
			`,
			want: "1",
		},
		{
			name: "register xor",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[2] b = "11";
				b ^= measure q;
			`,
			want: "01",
		},
		{
			name: "register and",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[2] b = "11";
				b &= measure q;
			`,
			want: "10",
		},
		{
			name: "register or",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[2] b = "01";
				b |= measure q;
			`,
			want: "11",
		},
		{
			name: "indexed bit",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				U(pi, 0, pi) q;
				bit[2] b = "11";
				b[1] ^= measure q;
			`,
			want: "10",
		},
		{
			name: "register slice",
			text: `
				OPENQASM 3.0;
				qubit[2] q;
				reset q;
				U(pi, 0, pi) q[0];
				bit[3] b = "111";
				b[1:2] ^= measure q;
			`,
			want: "101",
		},
		{
			name: "halfTurn",
			text: `angle[4] a = pi; bit[4] b = bit[4](a);`,
			want: "1000",
		},
		{
			name: "negative",
			text: `angle[4] a = -pi/2; bit[4] b = bit[4](a);`,
			want: "1100",
		},
		{
			name: "wrapped",
			text: `angle[4] a = 5*pi/2; bit[4] b = bit[4](a);`,
			want: "0100",
		},
		{
			name: "zero",
			text: `angle[4] a = 0; bit[4] b = bit[4](a);`,
			want: "0000",
		},
		{
			name: "explicitCast",
			text: `bit[4] b = bit[4](angle[4](pi));`,
			want: "1000",
		},
		{
			name: "assignment",
			text: `angle[4] a; a = pi/2; bit[4] b = bit[4](a);`,
			want: "0100",
		},
		{
			name: "arithmetic",
			text: `angle[4] a = pi/2; a += pi/2; bit[4] b = bit[4](a);`,
			want: "1000",
		},
		{
			name: "subroutine",
			text: `def echo(angle[4] a) -> angle[4] { return a; } bit[4] b = bit[4](echo(pi));`,
			want: "1000",
		},
		{
			name: "singleBit",
			text: `angle[1] a = pi; bit[1] b = bit[1](a);`,
			want: "1",
		},
		{
			name: "fullWidth",
			text: `angle[64] a = pi; bit[64] b = bit[64](a);`,
			want: "1000000000000000000000000000000000000000000000000000000000000000",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		var got strings.Builder
		for _, bit := range result.Clbits["b"] {
			if bit {
				got.WriteByte('1')
			} else {
				got.WriteByte('0')
			}
		}

		if got.String() != c.want {
			t.Errorf("%s: got=%s, want=%s", c.name, got.String(), c.want)
		}
	}
}

func TestExecute_unsignedFloatPromotion(t *testing.T) {
	cases := []struct {
		name       string
		expression string
		typ        string
		want       any
	}{
		{
			name:       "unsigned plus float",
			expression: "u + f",
			typ:        "float[64]",
			want:       3.5,
		},
		{
			name:       "float plus unsigned",
			expression: "f + u",
			typ:        "float[64]",
			want:       3.5,
		},
		{
			name:       "unsigned minus float",
			expression: "u - f",
			typ:        "float[64]",
			want:       0.5,
		},
		{
			name:       "float minus unsigned",
			expression: "f - u",
			typ:        "float[64]",
			want:       -0.5,
		},
		{
			name:       "unsigned times float",
			expression: "u * f",
			typ:        "float[64]",
			want:       3.0,
		},
		{
			name:       "float times unsigned",
			expression: "f * u",
			typ:        "float[64]",
			want:       3.0,
		},
		{
			name:       "unsigned divided by float",
			expression: "u / f",
			typ:        "float[64]",
			want:       4.0 / 3.0,
		},
		{
			name:       "float divided by unsigned",
			expression: "f / u",
			typ:        "float[64]",
			want:       0.75,
		},
		{
			name:       "unsigned less than float",
			expression: "u < f",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "float less than unsigned",
			expression: "f < u",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "unsigned less than or equal to float",
			expression: "u <= f",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "float less than or equal to unsigned",
			expression: "f <= u",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "unsigned greater than float",
			expression: "u > f",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "float greater than unsigned",
			expression: "f > u",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "unsigned greater than or equal to float",
			expression: "u >= f",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "float greater than or equal to unsigned",
			expression: "f >= u",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "unsigned equal to float",
			expression: "u == f",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "float equal to unsigned",
			expression: "f == u",
			typ:        "bool",
			want:       false,
		},
		{
			name:       "unsigned not equal to float",
			expression: "u != f",
			typ:        "bool",
			want:       true,
		},
		{
			name:       "float not equal to unsigned",
			expression: "f != u",
			typ:        "bool",
			want:       true,
		},
	}

	for _, c := range cases {
		text := `OPENQASM 3.0; uint[32] u = 2; float[64] f = 1.5; ` + c.typ + ` result = ` + c.expression + `;`
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v (%T), want=%v (%T)", c.name, got, got, c.want, c.want)
		}
	}
}

func TestExecute_integerToBits(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  []bool
	}{
		{
			name:  "uint high bit",
			value: "n",
			want: func() []bool {
				bits := make([]bool, 64)
				bits[0] = true
				return bits
			}(),
		},
		{
			name:  "uint all bits",
			value: "~uint[64](0)",
			want: func() []bool {
				bits := make([]bool, 64)
				for i := range bits {
					bits[i] = true
				}
				return bits
			}(),
		},
		{
			name:  "uint low bits preserved",
			value: "(uint[64](1) << 63) | uint[64](5)",
			want: func() []bool {
				bits := make([]bool, 64)
				bits[0], bits[61], bits[63] = true, true, true
				return bits
			}(),
		},
		{
			name:  "signed negative",
			value: "int[64](-1)",
			want: func() []bool {
				bits := make([]bool, 64)
				for i := range bits {
					bits[i] = true
				}
				return bits
			}(),
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(fmt.Sprintf(`
			uint[64] n = uint[64](1) << 63;
			bit[%d] b = bit[%d](%s);
		`, len(c.want), len(c.want), c.value))
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Clbits["b"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_bitToAngle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want float64
	}{
		{
			name: "literal bits",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("1000");
			`,
			want: math.Pi,
		},
		{
			name: "register bits",
			text: `
				OPENQASM 3.0;
				bit[4] b = "0100";
				angle[4] a = angle[4](b);
			`,
			want: math.Pi / 2,
		},
		{
			name: "upper half turn",
			text: `
				OPENQASM 3.0;
				bit[4] b = "1100";
				angle[4] a = angle[4](b);
			`,
			want: 3 * math.Pi / 2,
		},
		{
			name: "zero",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("0000");
			`,
			want: 0,
		},
		{
			name: "largest four bit angle",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("1111");
			`,
			want: 15 * math.Pi / 8,
		},
		{
			name: "single bit register",
			text: `
				OPENQASM 3.0;
				bit[1] b = "1";
				angle[1] a = angle[1](b);
			`,
			want: math.Pi,
		},
		{
			name: "sixty four bit register",
			text: `
				OPENQASM 3.0;
				bit[64] b = "1000000000000000000000000000000000000000000000000000000000000000";
				angle[64] a = angle[64](b);
			`,
			want: math.Pi,
		},
		{
			name: "constant width",
			text: `
				OPENQASM 3.0;
				const int[64] width = 8;
				bit[width] b = "01100000";
				angle[width] a = angle[width](b);
			`,
			want: 3 * math.Pi / 4,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got, ok := result.Variables["a"].(float64); !ok || math.IsNaN(got) || math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables["a"], c.want)
		}
	}
}

func TestExecute_bitToAngleRoundTrip(t *testing.T) {
	cases := []struct {
		name  string
		width int
		want  string
	}{
		{
			name:  "four bit half turn",
			width: 4,
			want:  "1000",
		},
		{
			name:  "four bit upper angle",
			width: 4,
			want:  "1111",
		},
		{
			name:  "sixty four bit maximum",
			width: 64,
			want:  "1111111111111111111111111111111111111111111111111111111111111111",
		},
		{
			name:  "sixty four bit low bit",
			width: 64,
			want:  "0000000000000000000000000000000000000000000000000000000000000001",
		},
		{
			name:  "sixty four bit exact pattern",
			width: 64,
			want:  "1010101010101010101010101010101010101010101010101010101010101010",
		},
	}

	for _, c := range cases {
		text := fmt.Sprintf(`
			OPENQASM 3.0;
			def echo(angle[%[1]d] phase) -> angle[%[1]d] { return phase; }
			bit[%[1]d] source = "%[2]s";
			angle[%[1]d] phase = angle[%[1]d](source);
			bit[%[1]d] result = bit[%[1]d](echo(phase));
		`, c.width, c.want)
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		var got strings.Builder
		for _, bit := range result.Clbits["result"] {
			if bit {
				got.WriteByte('1')
			} else {
				got.WriteByte('0')
			}
		}

		if got.String() != c.want {
			t.Errorf("%s: got=%s, want=%s", c.name, got.String(), c.want)
		}
	}
}

func TestExecute_options(t *testing.T) {
	type want struct {
		Err   error
		Value any
	}

	cases := []struct {
		name    string
		text    string
		options []executor.Option
		want    want
	}{
		{
			name: "qubit limit",
			text: `qubit[30] q;`,
			options: []executor.Option{
				executor.WithMaxQubits(2),
			},
			want: want{
				Err: executor.ErrTooManyQubits,
			},
		},
		{
			name: "step limit",
			text: `while (true) {}`,
			options: []executor.Option{
				executor.WithMaxSteps(10),
			},
			want: want{
				Err: executor.ErrStepLimit,
			},
		},
		{
			name: "gate repetition limit",
			text: `qubit q; pow(1000) @ U(0,0,0) q;`,
			options: []executor.Option{
				executor.WithMaxSteps(10),
			},
			want: want{
				Err: executor.ErrStepLimit,
			},
		},
		{
			name: "input",
			text: `input int n; int result = n*2;`,
			options: []executor.Option{
				executor.WithInputs(map[string]any{
					"n": int64(3),
				}),
			},
			want: want{
				Value: int64(6),
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit, c.options...)
		if !errors.Is(err, c.want.Err) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want.Err)
			continue
		}

		if c.want.Value != nil && !reflect.DeepEqual(result.Variables["result"], c.want.Value) {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables["result"], c.want.Value)
		}
	}
}

func TestExecute_resolved(t *testing.T) {
	type want struct {
		Amplitudes []complex128
		Clbits     map[string][]bool
	}

	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    want
	}{
		{
			name: "resolvedGateUsesLocalTarget",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{
							Kind: "qubit",
							Size: &ir.Literal{Value: int64(2)},
						},
					},
					&ir.GateDefinition{
						Name:   "flip",
						Qubits: []string{"t"},
						Body: []ir.Op{
							&ir.Gate{
								Name:   "x",
								Qubits: []ir.Qubit{0},
							},
						},
					},
					&ir.GateCall{
						Name: "flip",
						Operands: []ir.Expr{
							&ir.IndexExpr{
								Value:   &ir.Identifier{Name: "q"},
								Indices: []ir.Expr{&ir.Literal{Value: int64(1)}},
							},
						},
					},
				},
			},
			want: want{
				Amplitudes: []complex128{0, 1, 0, 0},
			},
		},
		{
			name: "measurement and reset",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Clbits: []ir.Wire{
					{
						Name: "m",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
						Qubits: []ir.Qubit{
							0,
						},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{
							0,
						},
						Clbits: []ir.Clbit{
							0,
						},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{
							0,
						},
					},
				},
			},
			want: want{
				Amplitudes: []complex128{
					1,
					0,
				},
				Clbits: map[string][]bool{
					"m": {
						true,
					},
				},
			},
		},
		{
			name: "resolved cu includes U phase and gamma",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "h",
						Qubits: []ir.Qubit{0},
					},
					&ir.Gate{
						Name:   "cu",
						Params: []float64{math.Pi, 0, 0, math.Pi / 2},
						Qubits: []ir.Qubit{0, 1},
					},
				},
			},
			want: want{
				Amplitudes: []complex128{
					1 / math.Sqrt2, 0, 0, -1 / math.Sqrt2,
				},
			},
		},
		{
			name: "composite local operands",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
						Qubits: []ir.Qubit{
							2,
						},
					},
					&ir.Gate{
						Name: "g",
						Qubits: []ir.Qubit{
							2,
							1,
							0,
						},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.Ctrl,
								Count: 1,
							},
						},
						Body: []ir.Op{
							&ir.Gate{
								Name: "h",
								Qubits: []ir.Qubit{
									0,
								},
							},
							&ir.Barrier{},
							&ir.Gate{
								Name: "cx",
								Qubits: []ir.Qubit{
									0,
									1,
								},
							},
						},
					},
				},
			},
			want: want{
				Amplitudes: []complex128{
					0,
					complex(1/math.Sqrt2, 0),
					0,
					0,
					0,
					0,
					0,
					complex(1/math.Sqrt2, 0),
				},
			},
		},
		{
			name: "duplicate wire labels",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "wire",
					},
					{
						Name: "wire",
					},
				},
				Clbits: []ir.Wire{
					{
						Name: "wire",
					},
					{
						Name: "wire",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
						Qubits: []ir.Qubit{
							1,
						},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{
							0,
							1,
						},
						Clbits: []ir.Clbit{
							0,
							1,
						},
					},
				},
			},
			want: want{
				Amplitudes: []complex128{
					0,
					1,
					0,
					0,
				},
				Clbits: map[string][]bool{
					"wire": {
						false,
						true,
					},
				},
			},
		},
	}

	for _, c := range cases {
		result, err := executor.Execute(c.circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Amplitude(); len(got) != len(c.want.Amplitudes) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(c.want.Amplitudes))
		} else {
			for i, v := range c.want.Amplitudes {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		for name, expected := range c.want.Clbits {
			if got := result.Clbits[name]; !reflect.DeepEqual(got, expected) {
				t.Errorf("%s: %s: got=%v, want=%v", c.name, name, got, expected)
			}
		}
	}
}

func TestExecute_reusable(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "gate and measurement feedback",
			text: `include "stdgates.inc"; gate g(a) q { h q; p(a) q; }
 qubit q; g(pi/3) q; bit m = measure q; if (m) { reset q; }`,
		},
		{
			name: "array dimensions",
			text: `const uint n = 2; array[int, n] a = {1, 2}; a[0] = 3;`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		before, err := ir.Clone(circuit)
		if err != nil {
			t.Errorf("%s: clone: %v", c.name, err)
			continue
		}

		first, err := executor.Execute(circuit, executor.WithRand(func() float64 { return 0.8 }))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		second, err := executor.Execute(circuit, executor.WithRand(func() float64 { return 0.8 }))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if !ir.Equal(circuit, before) {
			t.Errorf("%s: changed input circuit", c.name)
		}

		if first.Q == second.Q {
			t.Errorf("%s: executions share quantum state", c.name)
		}

		if got := second.Q.Amplitude(); len(got) != len(first.Q.Amplitude()) {
			t.Errorf("%s: amplitudes length=%d, want=%d", c.name, len(got), len(first.Q.Amplitude()))
		} else {
			for i, v := range first.Q.Amplitude() {
				if cmplx.Abs(got[i]-v) > 1e-8 {
					t.Errorf("%s: amplitude[%d]=%v, want=%v", c.name, i, got[i], v)
				}
			}
		}

		if !reflect.DeepEqual(first.Variables, second.Variables) || !reflect.DeepEqual(first.Clbits, second.Clbits) {
			t.Errorf("%s: executions did not produce matching classical values", c.name)
		}
	}
}

func TestExecute_hardwareQubits(t *testing.T) {
	text := `U(pi,0,pi) $1000000000; U(pi,0,pi) $2; U(pi,0,pi) $1000000000;`
	want := struct {
		HardwareQubits map[int64]q.Qubit
		Amplitudes     []complex128
	}{
		HardwareQubits: map[int64]q.Qubit{
			1000000000: 0,
			2:          1,
		},
		Amplitudes: []complex128{
			0,
			-1i,
			0,
			0,
		},
	}

	circuit, err := compiler.Compile(text)
	if err != nil {
		t.Fatalf("compiler.Compile: %v", err)
	}

	result, err := executor.Execute(circuit, executor.WithMaxQubits(2))
	if err != nil {
		t.Fatalf("executor.Execute: %v", err)
	}

	if !reflect.DeepEqual(result.HardwareQubits, want.HardwareQubits) {
		t.Errorf("got=%v, want=%v", result.HardwareQubits, want.HardwareQubits)
	}

	if got := result.Q.Amplitude(); len(got) != len(want.Amplitudes) {
		t.Errorf("amplitudes length=%d, want=%d", len(got), len(want.Amplitudes))
	} else {
		for i, v := range want.Amplitudes {
			if cmplx.Abs(got[i]-v) > 1e-8 {
				t.Errorf("amplitude[%d]=%v, want=%v", i, got[i], v)
			}
		}
	}
}

func TestExecute_invalidMeasurement(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "arithmeticBeforeMeasurement",
			text: `b[0]+=measure q[0];`,
			want: "unsupported measurement assignment",
		},
		{
			name: "shiftBeforeMeasurement",
			text: `b[0]<<=measure q[0];`,
			want: "unsupported measurement assignment",
		},
		{
			name: "registerWidth",
			text: `bit[3] c = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "scalarTarget",
			text: `bit c; c = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "numericReturn",
			text: `def f(qubit a) -> int { return measure a; } int n = f(q[0]);`,
			want: "bit destination",
		},
		{
			name: "duplicateSource",
			text: `b = measure q[{0,0}];`,
			want: "duplicate qubit",
		},
		{
			name: "assignment",
			text: `b[{0, 0}] = measure q;`,
			want: "duplicate measurement target",
		},
		{
			name: "arrow",
			text: `measure q -> b[{1, 1}];`,
			want: "duplicate measurement target",
		},
		{
			name: "compoundAssignment",
			text: `b[{0, 0}] ^= measure q;`,
			want: "duplicate measurement target",
		},
		{
			name: "nestedSlice",
			text: `b[0:1][{1, 1}] = measure q;`,
			want: "duplicate measurement target",
		},
	}

	for _, c := range cases {
		text := `qubit[2] q; U(pi/2, 0, pi) q; bit[2] b; ` + c.text
		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: Compile(%q): %v", c.name, text, err)
			continue
		}

		var calls int
		_, err = executor.Execute(circuit, executor.WithRand(func() float64 {
			calls++
			return 0.5
		}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Execute(%q) error = %v, want containing %q", c.name, text, err, c.want)
		}

		if calls != 0 {
			t.Errorf("%s: Execute(%q) called the random source %d times, want 0", c.name, text, calls)
		}
	}
}

func TestExecute_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "skippedAngleInitializer",
			text: `angle x; if(false){int n=x;}`,
			want: "cannot convert angle to int",
		},
		{
			name: "skippedAngleToUnsigned",
			text: `angle[4] x; uint[4] n; if(false){n=x;}`,
			want: "cannot convert angle to uint",
		},
		{
			name: "skippedAngleArgument",
			text: `def f(int n){} angle x; if(false){f(x);}`,
			want: "cannot convert angle to int",
		},
		{
			name: "skippedAngleSet",
			text: `angle x; if(false){for uint n in {x} {}}`,
			want: "cannot convert angle to uint",
		},
		{
			name: "skippedAngleElement",
			text: `angle x; array[int,2] a; if(false){a[0]=x;}`,
			want: "cannot convert angle to int",
		},
		{
			name: "uncalledAngleReturn",
			text: `def f(angle x)->uint{return x;}`,
			want: "cannot convert angle to uint",
		},
		{
			name: "dynamicSuffixEndpoint",
			text: `qubit[5] q; int i=2; let a=q[i:3]; if(false){barrier a[-2:-1],q[3];}`,
			want: "duplicate qubit",
		},
		{
			name: "dynamicLastSlice",
			text: `qubit[6] q; int i=1; let a=q[i:3]; if(false){barrier a[-1:-1],q[3];}`,
			want: "duplicate qubit",
		},
		{
			name: "dynamicFullSlice",
			text: `qubit[6] q; int i=1; let a=q[i:3]; if(false){ctrl @ U(0,0,0) a[0:-1],a[-1];}`,
			want: "duplicate gate operand",
		},
		{
			name: "dynamicFirstSliceWidth",
			text: `qubit[6] q; int i=1; let a=q[i:3]; if(false){ctrl @ U(0,0,0) a[0:0],q[4:5];}`,
			want: "broadcast size mismatch",
		},
		{
			name: "dynamicLastSliceWidth",
			text: `qubit[6] q; int i=1; let a=q[i:3]; if(false){ctrl @ U(0,0,0) q[4:5],a[-1:-1];}`,
			want: "broadcast size mismatch",
		},
		{
			name: "dynamicNegativeStrideWidth",
			text: `qubit[6] q; int i=1; let a=q[i:3]; if(false){ctrl @ U(0,0,0) a[-1:-1:-2],q[4:4];}`,
			want: "broadcast size mismatch",
		},
		{
			name: "dynamicArgumentWidth",
			text: `def f(qubit[2] b){} qubit[6] q; int i=1; let a=q[i:3]; if(false){f(a[0:0]);}`,
			want: "qubit array size mismatch",
		},
		{
			name: "dynamicRegisterMinimum",
			text: `qubit[6] q; int i=1; let a=q[4] ++ q[i:3] ++ q[5]; if(false){ctrl @ U(0,0,0) a,q[0:1];}`,
			want: "broadcast size mismatch",
		},
		{
			name: "dynamicRegisterMinimumReversed",
			text: `qubit[6] q; int i=1; let a=q[4] ++ q[i:3] ++ q[5]; if(false){ctrl @ U(0,0,0) q[0:1],a[:];}`,
			want: "broadcast size mismatch",
		},
		{
			name: "rangeAgainstFirst",
			text: `qubit[3] q; int i=1; let a=q[i:2]; if(false){ctrl @ U(0,0,0) a,a[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "rangeAgainstLast",
			text: `qubit[3] q; int i=1; let a=q[i:2]; if(false){ctrl @ U(0,0,0) a[-1],a;}`,
			want: "duplicate gate operand",
		},
		{
			name: "rangeAgainstFullSlice",
			text: `qubit[3] q; int i=1; let a=q[i:2]; if(false){ctrl @ U(0,0,0) a[:],a;}`,
			want: "duplicate gate operand",
		},
		{
			name: "concatSuffix",
			text: `qubit[3] q; int i=1; let a=q[i:2] ++ q[0]; if(false){ctrl @ U(0,0,0) a[-1],q[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "concatPrefix",
			text: `qubit[3] q; int i=1; let a=q[0] ++ q[i:2]; if(false){ctrl @ U(0,0,0) a[0],q[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "concatBroadcastSuffix",
			text: `qubit[3] q; int i=1; let a=q[i:2] ++ q[0]; if(false){ctrl @ U(0,0,0) a,q[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "concatBroadcastAlignment",
			text: `qubit[3] q; int i=1; let a=q[i:2] ++ q[0]; if(false){ctrl @ U(0,0,0) a,q[2:-1:0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "rangeKnownEnd",
			text: `qubit[3] q; int i=1; if(false){let a=q[i:2] ++ q[2];}`,
			want: "duplicate qubit",
		},
		{
			name: "rangeKnownNegativeEnd",
			text: `qubit[3] q; int i=1; if(false){let a=q[i:-1] ++ q[2];}`,
			want: "duplicate qubit",
		},
		{
			name: "rangeKnownStart",
			text: `qubit[3] q; int i=1; if(false){let a=q[0:i] ++ q[0];}`,
			want: "duplicate qubit",
		},
		{
			name: "descendingKnownEnd",
			text: `qubit[3] q; int i=1; if(false){let a=q[i:-1:0] ++ q[0];}`,
			want: "duplicate qubit",
		},
		{
			name: "rangeImplicitEnd",
			text: `qubit[3] q; int i=1; if(false){let a=q[i:] ++ q[-1];}`,
			want: "duplicate qubit",
		},
		{
			name: "rangeNested",
			text: `qubit[3] q; int i=1; let a=q[2:-1:0]; if(false){let b=a[i:2] ++ q[0];}`,
			want: "duplicate qubit",
		},
		{
			name: "rangeArgument",
			text: `qubit[3] q; int i=1; def f(qubit a,qubit b){} let a=q[i:2]; if(false){f(a[-1],q[2]);}`,
			want: "duplicate qubit",
		},
		{
			name: "defaultAngleLoopWidth",
			text: `array[angle,2] a; if(false){for bit[4] b in a {}}`,
			want: "angle to bit width mismatch",
		},
		{
			name: "skippedRepeatedRangePosition",
			text: `bit[3] b; int i=0; if(false){b[i:2][{0,0}]="11";}`,
			want: "duplicate assignment target",
		},
		{
			name: "skippedRepeatedSetPosition",
			text: `bit[3] b; int i=0; if(false){b[{i,1}][{0,0}]="11";}`,
			want: "duplicate assignment target",
		},
		{
			name: "skippedRepeatedAliasPosition",
			text: `qubit[3] q; int i=0; let a=q[i:2]; if(false){ctrl @ U(0,0,0) a[0],a[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedDuplicateMeasurementTarget",
			text: `qubit[2] q; bit[2] b; if(false){b[{0,0}]=measure q;}`,
			want: "duplicate measurement target",
		},
		{
			name: "skippedDuplicateCompoundMeasurement",
			text: `qubit[2] q; bit[3] b; if(false){b[1:2][{0,-2}]^=measure q;}`,
			want: "duplicate measurement target",
		},
		{
			name: "skippedDuplicateAssignmentTarget",
			text: `bit[2] b; if(false){b[{0,-2}]="01";}`,
			want: "duplicate assignment target",
		},
		{
			name: "skippedDuplicateWordTarget",
			text: `uint[3] b; if(false){b[{1,0,1}][0:2:2]="01";}`,
			want: "duplicate assignment target",
		},
		{
			name: "skippedDuplicateArrayElementTarget",
			text: `array[bit[2],2] b; if(false){b[1][{0,0}]="01";}`,
			want: "duplicate assignment target",
		},
		{
			name: "skippedDuplicateDynamicAlias",
			text: `int i=1; qubit[2] q; let a=q[i]; if(false){ctrl @ U(0,0,0) a,a;}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedDuplicateDynamicRange",
			text: `int i=1; qubit[3] q; let a=q[i:2]; if(false){ctrl @ U(0,0,0) a,a;}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedDynamicAliasArgument",
			text: `def f(qubit a,qubit b){} int i=1; qubit[2] q; let a=q[i]; let b=a; if(false){f(a,b);}`,
			want: "duplicate qubit",
		},
		{
			name: "skippedAliasSetMember",
			text: `int i=1; qubit[3] q; let a=q[{i,2}]; if(false){ctrl @ U(0,0,0) a[0],a[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedDuplicateAfterRange",
			text: `int i=1; qubit[3] q; if(false){let a=q[i:2] ++ q[0] ++ q[0];}`,
			want: "duplicate qubit",
		},
		{
			name: "skippedDuplicateAcrossRange",
			text: `int i=1; qubit[3] q; if(false){let a=q[0] ++ q[i:2] ++ q[-3];}`,
			want: "duplicate qubit",
		},
		{
			name: "skippedDuplicateInPartialAlias",
			text: `int i=1; qubit[3] q; let a=q[i:2] ++ q[0]; if(false){barrier a,q[0];}`,
			want: "duplicate qubit",
		},
		{
			name: "skippedFloatLoopElement",
			text: `array[float,2] a; if(false){for bit b in a {}}`,
			want: "cannot convert float to bit",
		},
		{
			name: "skippedBitRowLoopWidth",
			text: `array[bit,2,2] a; if(false){for bit[3] b in a {}}`,
			want: "bit array size mismatch",
		},
		{
			name: "skippedRegisterLoopWidth",
			text: `array[bit[2],2] a; if(false){for bit[3] b in a {}}`,
			want: "bit array size mismatch",
		},
		{
			name: "skippedBitLoopWidth",
			text: `bit[2] a; if(false){for bit[3] b in a {}}`,
			want: "scalar bit to register",
		},
		{
			name: "skippedIntegerLoopWidth",
			text: `array[uint[4],2] a; if(false){for bit[3] b in a {}}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "parameterShadowsFunction",
			text: `def f(qubit[2] f){if(false){bit b=measure f;}}`,
			want: "measurement size mismatch",
		},
		{
			name: "floatParameterShadowsFunction",
			text: `def f(float f){bit[2] b; if(false){b[f]=true;}}`,
			want: "expected an integer",
		},
		{
			name: "skippedPartialDuplicate",
			text: `int i=0; qubit[3] q; if(false){ctrl @ U(0,0,0) q[{i,1}],q[0:1];}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedConcatDuplicate",
			text: `qubit[3] q; let a=q[2] ++ q[0:1]; if(false){ctrl @ U(0,0,0) a[2:-1:0],q;}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedScalarBroadcastDuplicate",
			text: `qubit[3] q; if(false){ctrl @ U(0,0,0) q[2],q;}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedMeasureWidth",
			text: `qubit[2] q; if(false){bit[3] b=measure q;}`,
			want: "measurement size mismatch",
		},
		{
			name: "skippedMeasureScalar",
			text: `qubit[1] q; bit b; if(false){b=measure q;}`,
			want: "measurement size mismatch",
		},
		{
			name: "skippedMeasureDestination",
			text: `qubit q; if(false){int n=measure q;}`,
			want: "bit destination",
		},
		{
			name: "uncalledMeasureReturn",
			text: `def f(qubit a)->bit[1]{return measure a;}`,
			want: "measurement size mismatch",
		},
		{
			name: "skippedMeasureCompound",
			text: `qubit q; bit[2] b; if(false){b^=measure q;}`,
			want: "measurement size mismatch",
		},
		{
			name: "skippedQubitWidth",
			text: `def f(qubit[2] a){} qubit q; if(false){f(q);}`,
			want: "qubit array size mismatch",
		},
		{
			name: "skippedScalarQubit",
			text: `def f(qubit a){} qubit[1] q; if(false){f(q);}`,
			want: "expected scalar qubit",
		},
		{
			name: "skippedClassicalArgument",
			text: `def f(qubit a){} int n=0; if(false){f(n);}`,
			want: "expected qubit",
		},
		{
			name: "skippedQubitValue",
			text: `qubit q; if(false){int n=q;}`,
			want: "qubit",
		},
		{
			name: "skippedQubitCast",
			text: `qubit q; if(false){uint n=uint(q);}`,
			want: "qubit",
		},
		{
			name: "skippedQubitComparison",
			text: `qubit q; if(false){if(q==0){}}`,
			want: "qubit",
		},
		{
			name: "skippedVoidInitializer",
			text: `def f(){} if(false){int n=f();}`,
			want: "void function",
		},
		{
			name: "skippedNestedVoid",
			text: `def f(){} if(false){bool b=f()==0;}`,
			want: "void function",
		},
		{
			name: "skippedScalarIterable",
			text: `int n=2; if(false){for int i in n {}}`,
			want: "loop iterable",
		},
		{
			name: "skippedMatrixIterable",
			text: `array[int,2,2] a; if(false){for int i in a {}}`,
			want: "loop iterable",
		},
		{
			name: "skippedArrayInSet",
			text: `array[int,2] a; if(false){for int i in {a} {}}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedArrayPower",
			text: `array[int,2] a; qubit q; if(false){pow(a) @ U(0,0,0) q;}`,
			want: "expected a number",
		},
		{
			name: "skippedBitPower",
			text: `bit[2] b; qubit q; if(false){pow(b) @ U(0,0,0) q;}`,
			want: "numeric argument",
		},
		{
			name: "skippedDuplicateGate",
			text: `qubit[2] q; if(false){ctrl @ U(0,0,0) q[0],q[0];}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedBroadcastSize",
			text: `qubit[2] q; qubit[3] r; if(false){ctrl @ U(0,0,0) q,r;}`,
			want: "broadcast size mismatch",
		},
		{
			name: "skippedDuplicateCall",
			text: `def f(qubit a,qubit b){} qubit q; if(false){f(q,q);}`,
			want: "duplicate qubit",
		},
		{
			name: "skippedAliasedCall",
			text: `def f(qubit[2] a,qubit b){} qubit[3] q; let a=q[0:1]; if(false){f(a,q[-2]);}`,
			want: "duplicate qubit",
		},
		{
			name: "skippedBroadcastAlias",
			text: `qubit[3] q; let a=q[2:-1:0]; if(false){ctrl @ U(0,0,0) q,a;}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedHardwareDuplicate",
			text: `if(false){ctrl @ U(0,0,0) $0,$0;}`,
			want: "duplicate gate operand",
		},
		{
			name: "skippedMeasureDuplicate",
			text: `qubit[2] q; if(false){bit[2] b=measure q[{0,0}];}`,
			want: "duplicate qubit",
		},
		{
			name: "deferredFloatWidth",
			text: `def f(readonly array[int,#dim=1] a){bit[float(sizeof(a))] b;}`,
			want: "size requires an integer",
		},
		{
			name: "deferredBoolWidth",
			text: `def f(readonly array[int,#dim=1] a){uint[sizeof(a)>0] b;}`,
			want: "size requires an integer",
		},
		{
			name: "deferredNamedWidth",
			text: `def f(readonly array[int,#dim=1] a){const float n=sizeof(a); bit[n] b;}`,
			want: "size requires an integer",
		},
		{
			name: "deferredCastWidth",
			text: `def f(readonly array[int,#dim=1] a){int[sizeof(a)+0.5](1);}`,
			want: "size requires an integer",
		},
		{
			name: "skippedFloatRangeStart",
			text: `if(false){for int i in [0.5:2]{}}`,
			want: "expected an integer",
		},
		{
			name: "skippedFloatRangeStep",
			text: `float step=1.5; if(false){for int i in [0:step:3]{}}`,
			want: "expected an integer",
		},
		{
			name: "skippedFloatRangeStop",
			text: `if(false){for int i in [0:1.5]{}}`,
			want: "expected an integer",
		},
		{
			name: "skippedZeroRangeStep",
			text: `int n=3; if(false){for int i in [0:1-1:n]{}}`,
			want: "range step must not be zero",
		},
		{
			name: "skippedArrayToScalarCast",
			text: `array[int,2] a; if(false){int(a);}`,
			want: "expected scalar",
		},
		{
			name: "skippedScalarToArrayCast",
			text: `if(false){array[int,2](1);}`,
			want: "expected array",
		},
		{
			name: "skippedArrayCompoundAssignment",
			text: `array[int,2] a; if(false){a+=1;}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedArrayCompoundOperand",
			text: `int n=1; array[int,2] a; if(false){n-=a;}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedArrayBinary",
			text: `array[int,2] a; if(false){a+1;}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedArrayUnary",
			text: `array[int,2] a; if(false){-a;}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedArrayBuiltin",
			text: `array[int,2] a; if(false){sin(a);}`,
			want: "expected a number",
		},
		{
			name: "skippedArrayMod",
			text: `array[int,2] a; if(false){mod(1,a);}`,
			want: "expected a number",
		},
		{
			name: "skippedBitRowBuiltin",
			text: `array[bit,2,2] a; if(false){sin(a[0]);}`,
			want: "numeric argument",
		},
		{
			name: "skippedArrayGateParameter",
			text: `qubit q; array[float,2] a; if(false){U(a,0,0) q;}`,
			want: "expected a number",
		},
		{
			name: "skippedQubitCondition",
			text: `qubit q; if(false){if(q){}}`,
			want: "unexpected qubit operand",
		},
		{
			name: "skippedArrayIf",
			text: `array[int,2] a; if(false){if(a){}}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedArrayWhile",
			text: `array[int,2,2] a; if(false){while(a[0]){break;}}`,
			want: "unexpected array operand",
		},
		{
			name: "deferredFloatControl",
			text: `def f(readonly array[int,#dim=1] a, qubit c, qubit t){ctrl(float(sizeof(a))) @ U(pi,0,pi) c,t;}`,
			want: "control count requires an integer",
		},
		{
			name: "deferredBoolControl",
			text: `def f(readonly array[int,#dim=1] a, qubit c, qubit t){negctrl(sizeof(a)>0) @ U(pi,0,pi) c,t;}`,
			want: "control count requires an integer",
		},
		{
			name: "skippedFloatIndex",
			text: `array[int,2] a; float i=1.5; if(false){int n=a[i];}`,
			want: "expected an integer",
		},
		{
			name: "skippedFloatStep",
			text: `bit[3] b; float i=1.5; if(false){b[0:i:2]="11";}`,
			want: "expected an integer",
		},
		{
			name: "skippedFloatSet",
			text: `qubit[2] q; float i=1.5; if(false){reset q[{0,i}];}`,
			want: "expected an integer",
		},
		{
			name: "skippedScalarToRow",
			text: `array[int,2,3] a; if(false){a[0]=1;}`,
			want: "expected array",
		},
		{
			name: "skippedRowToScalar",
			text: `array[int,2,3] a; if(false){a[0,0]=a[1];}`,
			want: "unexpected array operand",
		},
		{
			name: "skippedRowType",
			text: `array[int,2,3] a; array[float,3] b; if(false){a[0]=b;}`,
			want: "array element type",
		},
		{
			name: "skippedRowWidth",
			text: `array[int[4],2,3] a; array[int[8],3] b; if(false){a[0]=b;}`,
			want: "width mismatch",
		},
		{
			name: "skippedArgumentElement",
			text: `def f(readonly array[int,2] a){} array[float,2] v; if(false){f(v);}`,
			want: "array element type mismatch",
		},
		{
			name: "skippedArgumentWidth",
			text: `def f(mutable array[int[4],#dim=1] a){} array[int[8],2] v; if(false){f(v);}`,
			want: "array element type mismatch",
		},
		{
			name: "skippedArgumentRegister",
			text: `def f(readonly array[int,2] a){} bit[2] v; if(false){f(v);}`,
			want: "array element type mismatch",
		},
		{
			name: "deferredDuplicateLabel",
			text: `def f(readonly array[int,#dim=1] a){switch(0){case sizeof(a),sizeof(a){}}}`,
			want: "duplicate switch case",
		},
		{
			name: "deferredDuplicateConstant",
			text: `def f(readonly array[int,#dim=1] a){const uint n=sizeof(a); switch(0){case n,n{}}}`,
			want: "duplicate switch case",
		},
		{
			name: "deferredFloatLabel",
			text: `def f(readonly array[int,#dim=1] a){switch(0){case float(sizeof(a)){}}}`,
			want: "switch requires an integer",
		},
		{
			name: "deferredFloatSum",
			text: `def f(readonly array[int,#dim=1] a){switch(0){case sizeof(a)+0.5{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "skippedArrayArgumentShape",
			text: `def f(readonly array[int,3] a){} array[int,2] a; if(false){f(a);}`,
			want: "array dimension mismatch",
		},
		{
			name: "skippedArrayCastShape",
			text: `array[int,2,3] a; if(false){array[int,3,2](a);}`,
			want: "array size mismatch",
		},
		{
			name: "skippedArrayAssignmentShape",
			text: `array[int,2] a; array[int,3] b; if(false){a[:]=b[:];}`,
			want: "array assignment size mismatch",
		},
		{
			name: "skippedArrayIndex",
			text: `array[int,2,3] a; if(false){uint n=sizeof(a[2],0);}`,
			want: "out of range",
		},
		{
			name: "skippedZeroStep",
			text: `array[int,2] a; if(false){sizeof(a[0:0:1]);}`,
			want: "step must not be zero",
		},
		{
			name: "skippedScalarQubitSlice",
			text: `qubit q; if(false){sizeof(q[:]);}`,
			want: "cannot index scalar qubit",
		},
		{
			name: "skippedRegisterRange",
			text: `bit[4] a; if(false){uint[3] b=uint[3](a[0:9]);}`,
			want: "out of range",
		},
		{
			name: "skippedRegisterSet",
			text: `bit[4] a; if(false){a[{-5,0}]="01";}`,
			want: "out of range",
		},
		{
			name: "rankFromSizeof",
			text: `array[int,8] a; const uint n=sizeof(a); def f(readonly array[int,#dim=n] b){}`,
			want: "array rank exceeds 7",
		},
		{
			name: "duplicateSizeofLabel",
			text: `array[int,2] a; if(false){switch(1){case sizeof(a),2{}}}`,
			want: "duplicate switch case",
		},
		{
			name: "parameterSizeofLabel",
			text: `def f(readonly array[int,2,3] a){switch(1){case sizeof(a[0]),3{}}}`,
			want: "duplicate switch case",
		},
		{
			name: "skippedSizeofWidth",
			text: `array[int,3] a; const uint n=sizeof(a); int[n] b; if(false){bit[2](b);}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "skippedSliceWidth",
			text: `bit[4] a; if(false){uint[2] n=uint[2](a[0:2]);}`,
			want: "bit to integer width mismatch",
		},
		{
			name: "skippedNestedSliceWidth",
			text: `uint[6] a; if(false){uint[2](a[1:5][-1:-2:0]);}`,
			want: "bit to integer width mismatch",
		},
		{
			name: "sizeofInSliceBound",
			text: `bit[4] a; if(false){uint[2] b=uint[2](a[0:sizeof(a)-2]);}`,
			want: "bit to integer width mismatch",
		},
		{
			name: "skippedSetWidth",
			text: `bit[4] a; if(false){uint[2](a[{0,1,2}]);}`,
			want: "bit to integer width mismatch",
		},
		{
			name: "skippedScalarQubitSizeof",
			text: `qubit q; if(false){sizeof(q);}`,
			want: "sizeof requires an array",
		},
		{
			name: "skippedScalarAliasSizeof",
			text: `qubit[2] q; let a=q[0]; if(false){sizeof(a);}`,
			want: "sizeof requires an array",
		},
		{
			name: "eightDimensions",
			text: `array[int,1,1,1,1,1,1,1,1] a;`,
			want: "array rank exceeds 7",
		},
		{
			name: "eightDimensionalCast",
			text: `array[int,1] a; if(false){array[int,1,1,1,1,1,1,1,1](a);}`,
			want: "array rank exceeds 7",
		},
		{
			name: "eightDimensionalParameter",
			text: `def f(mutable array[int,1,1,1,1,1,1,1,1] a){}`,
			want: "array rank exceeds 7",
		},
		{
			name: "computedRank",
			text: `const uint n=4; def f(readonly array[int,#dim=2*n] a){}`,
			want: "array rank exceeds 7",
		},
		{
			name: "castBoolToAngle",
			text: `bool b=true; angle[4] a=angle[4](b);`,
			want: "cannot cast bool to angle",
		},
		{
			name: "castIntToAngle",
			text: `int[4] i=1; if(false){angle[4](i);}`,
			want: "cannot cast int to angle",
		},
		{
			name: "castUintToAngle",
			text: `def f(uint[4] x)->angle[4]{return angle[4](x);}`,
			want: "cannot cast uint to angle",
		},
		{
			name: "arrayCastToAngle",
			text: `array[int,2] a; array[angle[4],2] b=array[angle[4],2](a);`,
			want: "cannot cast int to angle",
		},
		{
			name: "skippedWidthMismatch",
			text: `int[8] x=1; if(false){bit[3] b=bit[3](x);}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "skippedAssignmentWidth",
			text: `int[8] x=1; if(false){x="111";}`,
			want: "bit to integer width mismatch",
		},
		{
			name: "uncalledCastWidth",
			text: `def f(int[8] a)->bit[3]{return bit[3](a);}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "skippedArgumentWidth",
			text: `def f(bit[3] b) {} int[8] n=1; if(false){f(n);}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "skippedArrayElementWidth",
			text: `array[int[4],2] a; if(false){array[bit[2],2](a);}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "uncalledReturnWidth",
			text: `def f(int[8] a)->bit[3]{return a;}`,
			want: "integer to bit width mismatch",
		},
		{
			name: "shortCircuitWidth",
			text: `const int n=4; bit[2] b; bool v=true || bool(uint[n](b));`,
			want: "bit to integer width mismatch",
		},
		{
			name: "sizeofScalar",
			text: `int n=1; uint x=sizeof(n);`,
			want: "sizeof requires an array",
		},
		{
			name: "sizeofNegativeDimension",
			text: `array[int,2] a; sizeof(a,-1);`,
			want: "out of range",
		},
		{
			name: "sizeofInvalidAxis",
			text: `def f(readonly array[int,#dim=2] a){sizeof(a,2);}`,
			want: "out of range",
		},
		{
			name: "sizeofNonInteger",
			text: `array[int,2] a; sizeof(a,0.5);`,
			want: "expected an integer",
		},
		{
			name: "rotateUnsized",
			text: `uint a=2; rotl(a,1);`,
			want: "explicit uint width",
		},
		{
			name: "rotateDistance",
			text: `rotr("01",true);`,
			want: "integer distance",
		},
		{
			name: "popcountFloat",
			text: `if(false){popcount(2.0);}`,
			want: "requires bit, uint or angle",
		},
		{
			name: "bitMatrixOperand",
			text: `array[bit,2,2] a; if(false){int n=int((~a)[0]);}`,
			want: "unexpected array operand",
		},
		{
			name: "singleBitRegisterArrayOperand",
			text: `array[bit[1],2] a; if(false){int n=int((~a)[0]);}`,
			want: "unexpected array operand",
		},
		{
			name: "temporaryWordAfterTwoSlices",
			text: `def f(mutable array[bit,2] a){} uint[4] v=3; if(false){f(v[0:3][1:2]);}`,
			want: "requires an array reference",
		},
		{
			name: "temporarySelectionInBitwiseExpression",
			text: `uint[4] v=3; if(false){int n=int((v[0][0] & bit(1))[0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "scalarAfterWordView",
			text: `uint[4] v=3; if(false){int n=int((~v)[0][0:0][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "indexFloatSum",
			text: `float num=2.0; if(false){int n=int((num+num)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexUnaryBool",
			text: `if(false){int n=int((!false)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexFloatingMod",
			text: `float num=2.0; if(false){int n=int(mod(num,1)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexComparison",
			text: `int num=1; if(false){int n=int((num==1)[0]);}`,
			want: "cannot index",
		},
		{
			name: "indexNestedFloat",
			text: `def f(float num)->int{return int((-(num+1.0))[0]);}`,
			want: "cannot index",
		},
		{
			name: "wordThirdIndex",
			text: `uint[2] v=3; if(false){int n=int(v[0][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "wordSliceScalarIndex",
			text: `uint[2] v=3; if(false){int n=int(v[0:1][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "wordArrayScalarIndex",
			text: `array[int[2],1] v; if(false){int n=int(v[0][0][0][0]);}`,
			want: "cannot index scalar bit",
		},
		{
			name: "floatSubscript",
			text: `float v=1.0; if(false){int n=int(v[0]);}`,
			want: "cannot index",
		},
		{
			name: "unsizedIntegerSubscript",
			text: `int v=1; if(false){int n=int(v[0]);}`,
			want: "cannot index",
		},
		{
			name: "integerLiteralSubscript",
			text: `if(false){int n=int(3[0]);}`,
			want: "cannot index",
		},
		{
			name: "unreachableBooleanSubscript",
			text: `def f(bool v)->int{return int(v[0]);}`,
			want: "cannot index",
		},
		{
			name: "scalarAfterEnd",
			text: `end; float v=1.0; int n=int(v[0]);`,
			want: "cannot index",
		},
		{
			name: "readonlyScalarCell",
			text: `def f(readonly array[int,2] a){} array[int,2] v; if(false){f(v[0]);}`,
			want: "requires an array reference",
		},
		{
			name: "readonlyWordSlice",
			text: `def f(readonly array[bit,2] a){} uint[2] v=1; if(false){f(v[0:1]);}`,
			want: "requires an array reference",
		},
		{
			name: "readonlyTemporaryRegister",
			text: `def f(readonly array[bit,2] a){} if(false){f("01");}`,
			want: "requires an array reference",
		},
		{
			name: "readonlyScalarAfterEnd",
			text: `def stop()->int{end;} def f(int n,readonly array[int,2] a){} array[int,2] v; f(stop(),v[0]);`,
			want: "requires an array reference",
		},
		{
			name: "switchScalarBitAgain",
			text: `bit[2] b; if(false){switch(int(b[0][0])){case 1{}}}`,
			want: "cannot index scalar bit",
		},
		{
			name: "switchWordAxes",
			text: `uint[2] b; if(false){switch(int(b[0:1,0:1])){case 1{}}}`,
			want: "expected one register index",
		},
		{
			name: "switchLiteralAxes",
			text: `if(false){switch(int("10"[0:1,0:1])){case 1{}}}`,
			want: "expected one register index",
		},
		{
			name: "switchBinaryAxes",
			text: `bit[2] b; if(false){switch(int((b & b)[0:1,0:1])){case 1{}}}`,
			want: "expected one register index",
		},
		{
			name: "switchCastIndex",
			text: `array[int,2] v; if(false){switch(int(v[{0,1}][0])){case 1{}}}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "readonlySetSkipped",
			text: `def f(readonly array[int,2] a){} array[int,2] v; if(false){f(v[{0,1}]);}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "readonlyAxesAfterEnd",
			text: `def stop()->int{end;} def f(int n,readonly array[int,2] a){} array[int,2] v; f(stop(),v[0:1,0:1]);`,
			want: "too many array indices",
		},
		{
			name: "readonlyCastAxes",
			text: `def f(readonly array[int,2] a){} array[int,2] v; if(false){f(array[int,2](v)[0:1,0:1]);}`,
			want: "too many array indices",
		},
		{
			name: "readonlyRegisterAxes",
			text: `def f(readonly array[bit,2] a){} bit[2] v; if(false){f(v[0:1,0:1]);}`,
			want: "expected one register index",
		},
		{
			name: "switchArraySet",
			text: `array[float,2] v; if(false){switch(v[{0,1}][0]){case 1{}}}`,
			want: "arrays do not support set indexing",
		},
		{
			name: "switchExtraAxis",
			text: `array[float,2] v; if(false){switch(v[0:1,0]){case 1{}}}`,
			want: "too many array indices",
		},
		{
			name: "switchNestedIndex",
			text: `array[int,2] v; if(false){switch(1+v[0:1,0]){case 1{}}}`,
			want: "too many array indices",
		},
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
			name: "registerArrayToUnsizedInteger",
			text: `array[bit[2],1] a={"01"}; array[uint,1] b=array[uint,1](a);`,
			want: "explicit uint width",
		},
		{
			name: "unsizedIntegerArrayToRegister",
			text: `array[int,1] a={1}; array[bit[2],1] b=array[bit[2],1](a);`,
			want: "explicit int width",
		},
		{
			name: "runtimeCastDimension",
			text: `def size() -> int { return 2; } array[int,2] a; array[int,2] b=array[int,size()](a);`,
			want: "array size requires a constant",
		},
		{
			name: "runtimeParameterDimension",
			text: `def f(int n, readonly array[int,n] a) {}`,
			want: "array size requires a constant",
		},
		{
			name: "skippedCastDimension",
			text: `array[int,2] a; int n=2; if(false){int x=array[int,n](a)[0];}`,
			want: "array size requires a constant",
		},
		{
			name: "packRowsIntoIntegers",
			text: `array[bit,2,2] a={"01","10"}; array[uint[2],2] b=array[uint[2],2](a);`,
			want: "array rank mismatch",
		},
		{
			name: "packIntoScalarBits",
			text: `array[bit,2,1] a; if(false){array[bit,2](a);}`,
			want: "array rank mismatch",
		},
		{
			name: "emptyPackedIntegerRank",
			text: `array[bit,0,2] a; array[uint[3],0] b=array[uint[3],0](a);`,
			want: "array rank mismatch",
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
			name: "voidCallWithEnd",
			text: `def stop(){end;} int n=stop();`,
			want: "void function",
		},
		{
			name: "duplicateGateControl",
			text: `include "stdgates.inc"; qubit[2] q; ctrl @ x q[1], q[1];`,
			want: "duplicate gate operand 1",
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
			name: "emptySliceCastRank",
			text: `array[int,2,2] a; array[int,0] b=array[int,0](a[1:0]);`,
			want: "array rank mismatch",
		},
		{
			name: "unreachableAliasSwitch",
			text: `qubit q; let a=q; if(false){switch(a){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "nestedInvalidShiftCount",
			text: `def f(){switch((1 << angle[3](1.0))/angle[3](1.0)){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "angleSumSwitch",
			text: `def f(){angle[3] a=pi; switch((a+1)/a){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "angleProductSwitch",
			text: `def f(){angle[3] a=pi; switch((a*a)/a){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "angleModSwitch",
			text: `def f(){angle[3] a=pi; switch((mod(a,a))/a){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "shortCircuitConstWidth",
			text: `const bool b=true || int[2.5](1)==1;`,
			want: "expected an integer",
		},
		{
			name: "shortCircuitControlWidth",
			text: `qubit[2] q; ctrl(int(true || int[1.5](0)==0)) @ U(0,0,0) q[0],q[1];`,
			want: "expected an integer",
		},
		{
			name: "shortCircuitCaseWidth",
			text: `switch(1){case int(true || int[1.5](0)==0){}}`,
			want: "expected an integer",
		},
		{
			name: "nestedWidthCast",
			text: `int[1+int(false && int[2.5](1)==0)] n;`,
			want: "expected an integer",
		},
		{
			name: "uncalledUnsupportedWidth",
			text: `def f(){float[16] n;}`,
			want: "unsupported float width 16",
		},
		{
			name: "unreachableSwitchRightBoolean",
			text: `if(false){switch(1+true){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "uncalledSwitchShiftCount",
			text: `def f(){switch(1 << 2.5){case 1{}}}`,
			want: "switch requires an integer",
		},
		{
			name: "uncalledFractionalWidth",
			text: `def f(){int[2.5] n;}`,
			want: "expected an integer",
		},
		{
			name: "unreachableBooleanCastWidth",
			text: `if(false){int n=int[true](1);}`,
			want: "expected an integer",
		},
		{
			name: "uncalledFractionalRank",
			text: `def f(readonly array[int,#dim=1.5] a){}`,
			want: "expected an integer",
		},
		{
			name: "unreachableControlWithoutTarget",
			text: `const int n=2; qubit[2] q; if(false){ctrl(n) @ U(0,0,0) q[0],q[1];}`,
			want: "invalid control count",
		},
		{
			name: "bitAndBoolToFloat",
			text: `bit a=true; float f=float(a & true);`,
			want: "cannot convert bit",
		},
		{
			name: "boolAndBitToFloat",
			text: `bit a=true; float f=float(true & a);`,
			want: "cannot convert bit",
		},
		{
			name: "scalarBitToWideInteger",
			text: `bit a=true; uint[4] n=uint[4](a);`,
			want: "width mismatch",
		},
		{
			name: "wideIntegerToScalarBit",
			text: `int[4] n=2; bit a=bit(n);`,
			want: "width mismatch",
		},
		{
			name: "floatToScalarBit",
			text: `bit a=bit(1.5);`,
			want: "cannot convert float",
		},
		{
			name: "signedAngleDivisionToInteger",
			text: `angle[4] a=pi; int n=int(a/2);`,
			want: "cannot convert angle",
		},
		{
			name: "negativeAngleDivisor",
			text: `angle[4] a=pi; a/=-2;`,
			want: "negative angle divisor",
		},
		{
			name: "uncalledFloatSumSubject",
			text: `def f(float n){switch(n+1){case 0{}}}`,
			want: "requires an integer",
		},
		{
			name: "uncalledFloatProductSubject",
			text: `def f(int n){switch(n*0.5){case 0{}}}`,
			want: "requires an integer",
		},
		{
			name: "uncalledBuiltinSubject",
			text: `def f(int n){switch(sin(n)){case 0{}}}`,
			want: "requires an integer",
		},
		{
			name: "uncalledIndexedSubject",
			text: `def f(readonly array[float,2] a){switch(a[0]){case 0{}}}`,
			want: "requires an integer",
		},
		{
			name: "uncalledCastWidth",
			text: `def f(int n)->int {return int[n](1);}`,
			want: "constant expression",
		},
		{
			name: "unreachableCastWidth",
			text: `int n=4; if(false){int v=int[n](1);}`,
			want: "constant expression",
		},
		{
			name: "shortCircuitCastWidth",
			text: `int n=4; bool b=true || int[n](1)==1;`,
			want: "constant expression",
		},
		{
			name: "unreachableZeroControl",
			text: `const int n=1; qubit[2] q; if(false){ctrl(n-1) @ U(0,0,0) q[0],q[1];}`,
			want: "invalid control count",
		},
		{
			name: "uncalledNegativeControl",
			text: `const int n=1; gate g a,b {negctrl(-n) @ U(0,0,0) a,b;}`,
			want: "invalid control count",
		},
		{
			name: "unreachableFractionalControl",
			text: `const float n=1.5; qubit[2] q; if(false){ctrl(n) @ U(0,0,0) q[0],q[1];}`,
			want: "integer",
		},
		{
			name: "variableArrayRank",
			text: `def f(int n, readonly array[int,#dim=n] a) {}`,
			want: "array rank requires a constant",
		},
		{
			name: "functionArrayRank",
			text: `def stop()->int{end;} def f(readonly array[int,#dim=stop()] a) {}`,
			want: "array rank requires a constant",
		},
		{
			name: "variableReturnWidth",
			text: `def f(int n) -> int[n] {return 1;}`,
			want: "constant expression",
		},
		{
			name: "variableLoopWidth",
			text: `int n=4; for int[n] i in [0:1] {}`,
			want: "constant expression",
		},
		{
			name: "variableArrayElementWidth",
			text: `int n=4; array[int[n],2] a;`,
			want: "constant expression",
		},
		{
			name: "unreachableVariableControl",
			text: `int n=1; qubit[2] q; if(false){ctrl(n) @ U(0,0,0) q[0],q[1];}`,
			want: "constant expression",
		},
		{
			name: "unreachableBoolSubject",
			text: `def f(int n){switch(n>0){case 1 {}}}`,
			want: "requires an integer",
		},
		{
			name: "nestedDuplicateCase",
			text: `switch(0){case 0 {} default {switch(1){case 2,2 {}}}}`,
			want: "duplicate switch case",
		},
		{
			name: "boolLess",
			text: `bool result = false < true;`,
			want: "unexpected",
		},
		{
			name: "boolLessEqual",
			text: `bool result = false <= true;`,
			want: "unexpected",
		},
		{
			name: "boolGreater",
			text: `bool result = false > true;`,
			want: "unexpected",
		},
		{
			name: "boolGreaterEqual",
			text: `bool result = false >= true;`,
			want: "unexpected",
		},
		{
			name: "uintDividedByAngle",
			text: `uint[4] n=2; n / angle[4](pi);`,
			want: "cannot divide",
		},
		{
			name: "intDividedByAngle",
			text: `2 / angle[4](pi);`,
			want: "cannot divide",
		},
		{
			name: "scalarBitFloatCast",
			text: `bit b; float f=float(b);`,
			want: "to float",
		},
		{
			name: "scalarBitBuiltin",
			text: `bit b; float f=sin(b);`,
			want: "numeric argument",
		},
		{
			name: "scalarBitGate",
			text: `bit b; qubit q; U(b,0,0) q;`,
			want: "numeric argument",
		},
		{
			name: "scalarBitGatePower",
			text: `bit b; qubit q; pow(b) @ U(0,0,0) q;`,
			want: "numeric argument",
		},
		{
			name: "vectorBase",
			text: `"10" ** 2;`,
			want: "exponentiation",
		},
		{
			name: "vectorExponent",
			text: `2 ** "10";`,
			want: "exponentiation",
		},
		{
			name: "scalarBitPower",
			text: `bit b; b ** -1;`,
			want: "exponentiation",
		},
		{
			name: "anglePower",
			text: `angle[4](pi) ** 2;`,
			want: "exponentiation",
		},
		{
			name: "intVariableWidth",
			text: `uint n=32; int[n] a;`,
			want: "constant expression",
		},
		{
			name: "uintVariableWidth",
			text: `uint n=32; uint[n] a;`,
			want: "constant expression",
		},
		{
			name: "floatVariableWidth",
			text: `uint n=32; float[n] a;`,
			want: "constant expression",
		},
		{
			name: "bitVariableWidth",
			text: `uint n=32; bit[n] a;`,
			want: "constant expression",
		},
		{
			name: "angleVariableWidth",
			text: `uint n=32; angle[n] a;`,
			want: "constant expression",
		},
		{
			name: "variableCastWidth",
			text: `int n=4; int a=int[n](1);`,
			want: "constant expression",
		},
		{
			name: "arrayCastElementWidth",
			text: `def width() -> int { return 2; } array[int,2] a={1,3}; int last=array[int[width()],2](a)[1];`,
			want: "constant expression",
		},
		{
			name: "arrayElementWidthEnd",
			text: `def stop() -> int { end; } array[int[stop()],1] a;`,
			want: "constant expression",
		},
		{
			name: "parameterWidth",
			text: `def f(int n, int[n] a) {} f(4,1);`,
			want: "constant expression",
		},
		{
			name: "variableControl",
			text: `int n=1; qubit[2] q; ctrl(n) @ U(0,0,0) q[0],q[1];`,
			want: "constant expression",
		},
		{
			name: "variableNegativeControl",
			text: `int n=1; qubit[2] q; negctrl(n) @ U(0,0,0) q[0],q[1];`,
			want: "constant expression",
		},
		{
			name: "controlCountEnd",
			text: `def stop() -> int { end; } qubit q; ctrl(stop()) @ U(0,0,0) q;`,
			want: "constant expression",
		},
		{
			name: "negativeUintIndexOutOfRange",
			text: `uint[4] n=5; n[-5]=true;`,
			want: "out of range",
		},
		{
			name: "unreachableDuplicateCase",
			text: `if(false){switch(1){case 1 {} case uint(1) {}}}`,
			want: "duplicate switch case",
		},
		{
			name: "uncalledVariableCase",
			text: `def f(int n){switch(n){case n {}}}`,
			want: "constant expression",
		},
		{
			name: "unreachableFloatLabel",
			text: `if(false){switch(1){case 1.5 {}}}`,
			want: "requires an integer",
		},
		{
			name: "unreachableFloatSubject",
			text: `def f(float n){switch(n){case 1 {}}}`,
			want: "requires an integer",
		},
		{
			name: "endBeforeDuplicateCase",
			text: `def stop() -> int { end; } switch(stop()){case 1 {} case 1 {}}`,
			want: "duplicate switch case",
		},
		{
			name: "shadowedCaseConstant",
			text: `const int n=1; if(false){int n=2; switch(1){case n {}}}`,
			want: "constant expression",
		},
		{
			name: "bitArrayIntegerInitializer",
			text: `array[bit,2] a = uint[2](2);`,
			want: "expected array",
		},
		{
			name: "bitArrayIntegerAssignment",
			text: `array[bit,2] a; a = uint[2](2);`,
			want: "expected array",
		},
		{
			name: "bitArrayIntegerSliceAssignment",
			text: `array[bit,3] a; a[0:1] = uint[2](2);`,
			want: "expected array",
		},
		{
			name: "arrayInitializerElementType",
			text: `array[float,2] a = {1.9,2.1}; array[int,2] b = a;`,
			want: "array element type",
		},
		{
			name: "arrayInitializerElementWidth",
			text: `array[int[4],2] a; array[int[8],2] b = a;`,
			want: "width mismatch",
		},
		{
			name: "nestedArrayInitializerType",
			text: `array[float,2] a = {1.9,2.1}; array[int,1,2] b = {a};`,
			want: "array element type",
		},
		{
			name: "arrayInitializerSliceType",
			text: `array[float,2,2] a; array[int,2] b = a[0];`,
			want: "array element type",
		},
		{
			name: "unsizedAngleSumToInteger",
			text: `angle a = pi; int n = int(a+a);`,
			want: "cannot convert angle",
		},
		{
			name: "unsizedAngleProductToInteger",
			text: `angle a = pi; int n = int(a*2);`,
			want: "cannot convert angle",
		},
		{
			name: "unsizedAngleDivisionToInteger",
			text: `angle a = pi; int n = int(a/uint(2));`,
			want: "cannot convert angle",
		},
		{
			name: "unsizedAngleIntegerArgument",
			text: `def f(int a) -> int { return a; } angle a = pi; int n = f(a);`,
			want: "cannot convert angle",
		},
		{
			name: "unsizedAngleIntegerReturn",
			text: `def f(angle a) -> int { return a; } int n = f(pi);`,
			want: "cannot convert angle",
		},
		{
			name: "unsizedAngleIntegerElement",
			text: `angle a = pi; array[int,1] v = {a};`,
			want: "cannot convert angle",
		},
		{
			name: "scalarBitAngleWidthMismatch",
			text: `bit b = true; angle[2] a = angle[2](b);`,
			want: "width mismatch",
		},
		{
			name: "measurementIntInitializer",
			text: `qubit q; int n = measure q;`,
			want: "bit destination",
		},
		{
			name: "measurementFloatAssignment",
			text: `qubit q; float n; n = measure q;`,
			want: "bit destination",
		},
		{
			name: "measurementRegisterReturn",
			text: `def f(qubit a) -> bit[1] { return measure a; } qubit q; bit[1] b = f(q);`,
			want: "measurement size mismatch",
		},
		{
			name: "measurementScalarReturn",
			text: `def f(qubit[1] a) -> bit { return measure a; } qubit[1] q; bit b = f(q);`,
			want: "measurement size mismatch",
		},
		{
			name: "mutableArrayAlias",
			text: `def f(mutable array[int,2] x, mutable array[int,2] y) {} array[int,2] a; f(a,a);`,
			want: "overlapping mutable",
		},
		{
			name: "mutableSlicesOverlap",
			text: `def f(mutable array[int,2] x, mutable array[int,2] y) {} array[int,3] a; f(a[0:1],a[1:2]);`,
			want: "overlapping mutable",
		},
		{
			name: "mutableBitSlicesOverlap",
			text: `def f(mutable array[bit,2] x, mutable array[bit,2] y) {} bit[3] a; f(a[0:1],a[1:2]);`,
			want: "overlapping mutable",
		},
		{
			name: "unsizedAngleToInteger",
			text: `angle a = pi; int n = int(-a);`,
			want: "cannot convert angle",
		},
		{
			name: "angleToInteger",
			text: `angle[4] a = pi; int n = int(a);`,
			want: "cannot convert angle",
		},
		{
			name: "bitStringToFloat",
			text: `float f = float("10");`,
			want: "cannot convert bit",
		},
		{
			name: "bitStringMathArgument",
			text: `float f = sin("10");`,
			want: "numeric argument",
		},
		{
			name: "bitStringGateArgument",
			text: `include "stdgates.inc"; qubit q; rx("10") q;`,
			want: "numeric argument",
		},
		{
			name: "bitStringGatePower",
			text: `include "stdgates.inc"; qubit q; pow("10") @ x q;`,
			want: "numeric argument",
		},
		{
			name: "mutableConstantOperand",
			text: `int n = 1; const int m = 2*n;`,
			want: "constant expression",
		},
		{
			name: "functionConstantOperand",
			text: `def f() -> int { end; return 1; } const int m = f();`,
			want: "constant expression",
		},
		{
			name: "measurementConstantOperand",
			text: `qubit q; const bit b = measure q;`,
			want: "constant expression",
		},
		{
			name: "variableQubitSize",
			text: `int n = 1; n = 2; qubit[n] q;`,
			want: "constant expression",
		},
		{
			name: "functionQubitSize",
			text: `def f() -> int { end; return 1; } qubit[f()] q;`,
			want: "constant expression",
		},
		{
			name: "duplicateResetOperand",
			text: `qubit[2] q; reset q[{0,0}];`,
			want: "duplicate qubit",
		},
		{
			name: "duplicateBarrierOperand",
			text: `qubit[2] q; barrier q, q[0];`,
			want: "duplicate qubit",
		},
		{
			name: "duplicateBitAssignment",
			text: `bit[2] b; b[{0,0}] = "10";`,
			want: "duplicate assignment",
		},
		{
			name: "scalarBitIndex",
			text: `bit b; bit c = b[0];`,
			want: "cannot index scalar bit",
		},
		{
			name: "nestedScalarBitIndex",
			text: `bit[2] b; bit c = b[0][0];`,
			want: "cannot index scalar bit",
		},
		{
			name: "switchFloat",
			text: `switch (1.0) { case 1 {} }`,
			want: "integer",
		},
		{
			name: "switchFloatLabel",
			text: `switch (1) { case 1.0 {} }`,
			want: "integer",
		},
		{
			name: "switchFunctionLabel",
			text: `def f() -> int { end; return 1; } switch (1) { case f() {} }`,
			want: "constant expression",
		},
		{
			name: "switchDuplicateAfterMatch",
			text: `switch (1) { case 1 {} case uint[2](1) {} }`,
			want: "duplicate switch",
		},
		{
			name: "concatenateRegisterWithItself",
			text: `qubit[2] q; let a = q ++ q[0];`,
			want: "duplicate qubit",
		},
		{
			name: "concatenateOverlappingAliases",
			text: `qubit[3] q; let a = q[0:1]; let b = q[-2:-1]; let c = a ++ b;`,
			want: "duplicate qubit",
		},
		{
			name: "emptyQubitRange",
			text: `qubit[2] q; let a = q[1:0];`,
			want: "empty index set",
		},
		{
			name: "emptyBitRange",
			text: `bit[2] b; b[0:-1:1] = b;`,
			want: "empty index set",
		},
		{
			name: "multipleQubitIndices",
			text: `qubit[3] q; let a = q[0:1, 1];`,
			want: "one register index",
		},
		{
			name: "multipleBitIndices",
			text: `bit[3] b; bit c = b[0:1, 1];`,
			want: "one register index",
		},
		{
			name: "arraySetRead",
			text: `array[int, 3] a = {1, 2, 3}; array[int, 2] b = a[{0, 2}];`,
			want: "set indexing",
		},
		{
			name: "arraySetWrite",
			text: `array[int, 3] a = {1, 2, 3}; a[{2, 0}] = a[{0, 2}];`,
			want: "set indexing",
		},
		{
			name: "scalarQubitIndex",
			text: `qubit q; U(pi, 0, pi) q[0];`,
			want: "cannot index scalar qubit",
		},
		{
			name: "scalarQubitAliasRange",
			text: `qubit[2] q; let a = q[1]; reset a[0:0];`,
			want: "cannot index scalar qubit",
		},
		{
			name: "scalarQubitParameter",
			text: `def f(qubit a) { reset a[0]; } qubit q; f(q);`,
			want: "cannot index scalar qubit",
		},
		{
			name: "rangeStepSkipsInvalidStop",
			text: `qubit[4] q; let a = q[-2:3:4];`,
			want: "out of range",
		},
		{
			name: "emptyRangeWithInvalidStart",
			text: `qubit[4] q; let a = q[4:2];`,
			want: "out of range",
		},
		{
			name: "descendingRangeWithInvalidStop",
			text: `qubit[4] q; let a = q[3:-1:4];`,
			want: "out of range",
		},
		{
			name: "negativeQubitBeforeStart",
			text: `qubit[2] q; reset q[-3];`,
			want: "out of range",
		},
		{
			name: "negativeBitBeforeStart",
			text: `bit[2] b; b[-3]=true;`,
			want: "out of range",
		},
		{
			name: "negativeSetBeforeStart",
			text: `bit[2] b; b[{0,-3}]="10";`,
			want: "out of range",
		},
		{
			name: "negativeAliasBeforeStart",
			text: `qubit[3] q; let a=q[0:1]; reset a[-3];`,
			want: "out of range",
		},
		{
			name: "negativeRegisterRangeBeforeStart",
			text: `qubit[2] q; let a = q[-3:-1];`,
			want: "out of range",
		},
		{
			name: "truncateUnsignedToBits",
			text: `bit[8] b = bit[8]((uint[64](1) << 63) | uint[64](5));`,
			want: "width mismatch",
		},
		{
			name: "extendUnsignedToBits",
			text: `bit[65] b = bit[65](uint[64](1) << 63);`,
			want: "width mismatch",
		},
		{
			name: "angleBitwiseWidthMismatch",
			text: `angle[4] a; angle[3] b; a & b;`,
			want: "width mismatch",
		},
		{
			name: "unsizedUnsignedIndex",
			text: `uint n = 2; bit b = n[0];`,
			want: "cannot index",
		},
		{
			name: "unsignedBitOutOfRange",
			text: `uint[4] v; v[4] = 1;`,
			want: "out of range",
		},
		{
			name: "readonlyBitRegisterToMutableArray",
			text: `def f(mutable array[bit,2] a) { a[0] = 1; } const bit[2] b = "00"; f(b);`,
			want: "readonly",
		},
		{
			name: "scalarMeasurementIntoBitArray",
			text: `qubit q; array[bit,1] a = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "arrayAssignmentElementType",
			text: `array[int,1,2] a; array[float,1,2] b = {{1.7,2.9}}; a = b;`,
			want: "array element type",
		},
		{
			name: "arrayAssignmentInnerDimension",
			text: `array[int,2,2] a; array[int,2,3] b; a = b;`,
			want: "array assignment size mismatch",
		},
		{
			name: "arrayRowAssignmentElementWidth",
			text: `array[int[8],2,2] a; array[int[4],2] b; a[0] = b;`,
			want: "width mismatch",
		},
		{
			name: "angleDivisionByZeroAngle",
			text: `angle[4] a = pi; angle[4] b = 0; a / b;`,
			want: "division by zero",
		},
		{
			name: "angleDivisionByZeroUint",
			text: `angle[4] a = pi; uint[4] d = 0; a / d;`,
			want: "division by zero",
		},
		{
			name: "endInNestedGate",
			text: `def stop() -> int { end; } gate g a { U(stop(),0,0) a; } gate h a { g a; } qubit q; h q;`,
			want: "end in a gate",
		},
		{
			name: "endInZeroPowerGate",
			text: `def stop() -> float { end; } gate g a { U(stop(),0,0) a; } qubit q; pow(0) @ g q;`,
			want: "end in a gate",
		},
		{
			name: "physicalQubitInGateFunction",
			text: `
				def f() -> float { U(pi, 0, pi) $0; return 0; }
				gate g a { U(f(), 0, 0) a; }
				qubit q;
				g q;
			`,
			want: "quantum operation",
		},
		{
			name: "quantumOperationInGateFunction",
			text: `
				def flip(qubit a) -> float { U(pi,0,0) a; return 0.0; }
				def nested(qubit a) -> float { return flip(a); }
				gate g a { U(nested(a),0,0) a; }
				qubit q;
				g q;
			`,
			want: "quantum operation",
		},
		{
			name: "arrayAssignmentWidthMismatch",
			text: `array[uint[8], 1] a = {3}; array[bit[4], 1] b; b = a;`,
			want: "width mismatch",
		},
		{
			name: "signedToBits",
			text: `int[8] a = -1; bit[4] b = bit[4](a);`,
			want: "width mismatch",
		},
		{
			name: "bitsToUnsigned",
			text: `bit[4] b = "1100"; uint[8] n = uint[8](b);`,
			want: "width mismatch",
		},
		{
			name: "bitsToSigned",
			text: `bit[4] b = "1100"; int[2] n = int[2](b);`,
			want: "width mismatch",
		},
		{
			name: "overlappingQubitArguments",
			text: `def f(qubit[2] a, qubit b) { nop a, b; } qubit[2] q; let last = q[1]; f(q, last);`,
			want: "duplicate qubit",
		},
		{
			name: "measureScalarIntoRegister",
			text: `qubit q; bit[1] b = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "measureRegisterIntoScalar",
			text: `qubit[1] q; bit b; b = measure q;`,
			want: "measurement size mismatch",
		},
		{
			name: "negativeIndexBeforeStart",
			text: `array[int, 2] a = {1, 2}; int x = a[-3];`,
			want: "out of range",
		},
		{
			name: "castBoolToWideRegister",
			text: `bit[2] b = bit[2](true);`,
			want: "width 1",
		},
		{
			name: "compareDifferentBitWidths",
			text: `bit[2] a; bit[3] b; bool result = a < b;`,
			want: "equal widths",
		},
		{
			name: "measurement with unsupported bit arithmetic",
			text: `
				OPENQASM 3.0;
				qubit q;
				reset q;
				bit b = "0";
				b += measure q;
			`,
			want: "unsupported measurement assignment",
		},
		{
			name: "index",
			text: `qubit[1] q; U(0,0,0) q[1];`,
			want: "out of range",
		},
		{
			name: "range",
			text: `qubit[2] q; U(0,0,0) q[0:2];`,
			want: "out of range",
		},
		{
			name: "zero step",
			text: `for int i in [0:0:2] {}`,
			want: "step",
		},
		{
			name: "negative shift",
			text: `int i = 1 << -1;`,
			want: "negative shift",
		},
		{
			name: "broadcast",
			text: `qubit[2] a; qubit[3] b; ctrl @ U(0,0,0) a,b;`,
			want: "broadcast",
		},
		{
			name: "same operand",
			text: `qubit q; ctrl @ U(0,0,0) q,q;`,
			want: "duplicate",
		},
		{
			name: "bit sizes",
			text: `bit[2] b = "100";`,
			want: "size mismatch",
		},
		{
			name: "array sizes",
			text: `array[int, 2] a = {1};`,
			want: "size mismatch",
		},
		{
			name: "array rank",
			text: `def f(readonly array[int, #dim=2] a) {} array[int, 2] a; f(a);`,
			want: "rank mismatch",
		},
		{
			name: "array element type",
			text: `def f(mutable array[float, 2] a) {} array[int, 2] a; f(a);`,
			want: "element type mismatch",
		},
		{
			name: "missing input",
			text: `input int n;`,
			want: "missing input",
		},
		{
			name: "division by zero",
			text: `float f = 1.0/0.0;`,
			want: "division by zero",
		},
		{
			name: "math domain",
			text: `float f = sqrt(-1);`,
			want: "non-finite",
		},
		{
			name: "void call in initializer",
			text: `def noop() {} angle[4] a = noop();`,
			want: "void function",
		},
		{
			name: "void call in assignment",
			text: `def noop() { return; } int n = 9; n = noop();`,
			want: "void function",
		},
		{
			name: "void call as argument",
			text: `def noop() {} def f(int n) {} f(noop());`,
			want: "void function",
		},
		{
			name: "missing return",
			text: `def f() -> int {} int n = f();`,
			want: "did not return",
		},
		{
			name: "unsupported type",
			text: `complex[float] c;`,
			want: "unsupported runtime type",
		},
		{
			name: "negative size",
			text: `const int n = -1; qubit[n] q;`,
			want: "invalid size",
		},
		{
			name: "readonly forwarding",
			text: `def mutate(mutable array[int, 2] a) { a[0] = 3; }
                def forward(readonly array[int, 2] a) { mutate(a); }
                array[int, 2] a = {1, 2}; forward(a);`,
			want: "readonly",
		},
		{
			name: "dynamic control count",
			text: `int n = 0; qubit[2] q; ctrl(n) @ U(0,0,0) q[0],q[1];`,
			want: "control count",
		},
		{
			name: "fractional local matrix limit",
			text: `gate g a,b,c,d,e,f,g,h,i,j,k { U(pi,0,pi) a; U(pi,0,pi) b;
                U(pi,0,pi) c; U(pi,0,pi) d; U(pi,0,pi) e; U(pi,0,pi) f;
                U(pi,0,pi) g; U(pi,0,pi) h; U(pi,0,pi) i; U(pi,0,pi) j; U(pi,0,pi) k; }
                qubit[11] q; pow(0.5) @ g q[0],q[1],q[2],q[3],q[4],q[5],q[6],q[7],q[8],q[9],q[10];`,
			want: "at most 10",
		},
		{
			name: "non-integer index",
			text: `qubit[2] q; U(0,0,0) q[0.5];`,
			want: "integer",
		},
		{
			name: "wider target",
			text: `OPENQASM 3.0; bit[4] b = "1000"; angle[8] a = angle[8](b);`,
			want: "width mismatch",
		},
		{
			name: "narrower target",
			text: `OPENQASM 3.0; bit[8] b = "10000000"; angle[4] a = angle[4](b);`,
			want: "width mismatch",
		},
		{
			name: "column out of bounds",
			text: `OPENQASM 3.0; array[int[64], 2, 2] a = {{1, 2}, {3, 4}}; a[0:1, 2];`,
			want: "out of range",
		},
		{
			name: "too many indices",
			text: `OPENQASM 3.0; array[int[64], 2, 2] a = {{1, 2}, {3, 4}}; a[0:1, 0, 0];`,
			want: "too many array indices",
		},
		{
			name: "slice assignment size mismatch",
			text: `
				OPENQASM 3.0;
				array[int[64], 2, 2] a = {{1, 2}, {3, 4}};
				array[int[64], 1] b = {5};
				a[0:1, 0] = b;
			`,
			want: "size mismatch",
		},
		{
			name: "widerAngleRegister",
			text: `angle[4] a = pi; bit[8] b = bit[8](a);`,
			want: "angle to bit width mismatch",
		},
		{
			name: "narrowerAngleRegister",
			text: `angle[4] a = pi; bit[2] b = bit[2](a);`,
			want: "angle to bit width mismatch",
		},
		{
			name: "implicitAngleWidth",
			text: `angle[1] a = pi; bit b = bit(a);`,
			want: "angle to bit requires an explicit width",
		},
		{
			name: "measurementSizeMismatch",
			text: `
				qubit[3] q;
				bit c;
				measure q -> c;
			`,
			want: "expected scalar bit",
		},
		{
			name: "zeroStepAscending",
			text: `for int i in [0:0:3] { break; }`,
			want: "step must not be zero",
		},
		{
			name: "zeroStepDescending",
			text: `for int i in [3:0:0] { break; }`,
			want: "step must not be zero",
		},
		{
			name: "missingEnd",
			text: `for int i in [0:] { break; }`,
			want: "requires both endpoints",
		},
		{
			name: "missingStart",
			text: `for int i in [:3] { break; }`,
			want: "requires both endpoints",
		},
		{
			name: "unequalRegisters",
			text: `qubit[2] c; qubit[3] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortControl",
			text: `qubit[1] c; qubit[2] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortTarget",
			text: `qubit[2] c; qubit[1] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortNegativeControl",
			text: `qubit[1] c; qubit[2] t; negctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "unequalControls",
			text: `qubit[1] a; qubit[2] b; qubit t; ctrl(2) @ U(pi,0,pi) a,b,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "unequalLegacyRegisters",
			text: `qreg c[1]; qreg t[2]; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "shortAlias",
			text: `qubit[1] c; qubit[2] t; let a=c; ctrl @ U(pi,0,pi) a,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "concatenatedAlias",
			text: `qubit a; qubit b; let c=a++b; qubit[1] t; ctrl @ U(pi,0,pi) c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "customControlledGate",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; cx c,t;`,
			want: "broadcast size mismatch",
		},
		{
			name: "customTwoQubitGate",
			text: `gate g a,b { U(pi,0,pi) a; U(pi,0,pi) b; } qubit[1] a; qubit[2] b; g a,b;`,
			want: "broadcast size mismatch",
		},
		{
			name: "emptyGate",
			text: `gate g a,b {} qubit[1] a; qubit[2] b; g a,b;`,
			want: "broadcast size mismatch",
		},
		{
			name: "functionRegisters",
			text: `def f(qubit[1] c, qubit[2] t) { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; f(c,t);`,
			want: "broadcast size mismatch",
		},
		{
			name: "true & 1",
			text: `true & 1;`,
			want: "unexpected bool & int",
		},
		{
			name: "1 | true",
			text: `1 | true;`,
			want: "unexpected int | bool",
		},
		{
			name: "1 ^ false",
			text: `1 ^ false;`,
			want: "unexpected int ^ bool",
		},
		{
			name: "1.5 & 2",
			text: `1.5 & 2;`,
			want: "unexpected float & int",
		},
		{
			name: "1 | 2.5",
			text: `1 | 2.5;`,
			want: "unexpected int | float",
		},
		{
			name: "1.5 ^ 2.5",
			text: `1.5 ^ 2.5;`,
			want: "unexpected float ^ float",
		},
		{
			name: `"10" & "1"`,
			text: `"10" & "1";`,
			want: "operands have different sizes",
		},
		{
			name: `"1" | "10"`,
			text: `"1" | "10";`,
			want: "operands have different sizes",
		},
		{
			name: `"10" ^ "1"`,
			text: `"10" ^ "1";`,
			want: "operands have different sizes",
		},
		{
			name: `true & "1"`,
			text: `true & "1";`,
			want: "cannot mix bit vector and scalar operands for &",
		},
		{
			name: `"1" | true`,
			text: `"1" | true;`,
			want: "cannot mix bit vector and scalar operands for |",
		},
		{
			name: `"1" ^ 1`,
			text: `"1" ^ 1;`,
			want: "cannot mix bit vector and scalar operands for ^",
		},
		{
			name: "~1.5",
			text: `~1.5;`,
			want: "unexpected operand float for ~",
		},
		{
			name: "1.5 << 1",
			text: `1.5 << 1;`,
			want: "unexpected shift operand: float",
		},
		{
			name: "1 >> 1.5",
			text: `1 >> 1.5;`,
			want: "shift count type",
		},
		{
			name: "1 << true",
			text: `1 << true;`,
			want: "shift count type",
		},
		{
			name: "1 << -1",
			text: `1 << -1;`,
			want: "negative shift count",
		},
		{
			name: "1 >> -1",
			text: `1 >> -1;`,
			want: "negative shift count",
		},
		{
			name: `"10" << -1`,
			text: `"10" << -1;`,
			want: "negative shift count",
		},
		{
			name: "true >> -1",
			text: `true >> -1;`,
			want: "negative shift count",
		},
		{
			name: "1 << int(-1)",
			text: `1 << int(-1);`,
			want: "negative shift count",
		},
		{
			name: "emptyQuantumRegister",
			text: `qubit[0] q;`,
			want: "register size",
		},
		{
			name: "runtimeQuantumParameter",
			text: `def f(int n, qubit[n] q) {}`,
			want: "constant expression",
		},
		{
			name: "runtimeArrayLength",
			text: `int n = 1; array[int,n] a;`,
			want: "constant expression",
		},
		{
			name: "arrayLengthCall",
			text: `def size() -> int { return 1; } array[int,size()] a;`,
			want: "constant expression",
		},
		{
			name: "floatToConstInt",
			text: `const int n = 2.9;`,
			want: "explicit cast",
		},
		{
			name: "floatExpressionToConstUint",
			text: `const float a = 2.0; const uint n = a+1;`,
			want: "explicit cast",
		},
		{
			name: "shiftUnsized",
			text: `int a=4; int[4] b=1; int n=a<<b;`,
			want: "explicit int width",
		},
		{
			name: "shiftAssignUnsized",
			text: `uint a=4; a>>=1;`,
			want: "explicit uint width",
		},
		{
			name: "notUnsized",
			text: `int a=1; int n=~a;`,
			want: "explicit int width",
		},
		{
			name: "xorUnsized",
			text: `uint a=1; uint n=1^a;`,
			want: "explicit uint width",
		},
		{
			name: "registerToUnsized",
			text: `bit[2] b="01"; int n=int(b);`,
			want: "explicit int width",
		},
		{
			name: "unsizedToRegister",
			text: `uint n=1; bit[2] b=bit[2](n);`,
			want: "explicit uint width",
		},
		{
			name: "nopIndex",
			text: `qubit[2] q; nop q[2];`,
			want: "index 2 out of range",
		},
		{
			name: "unaryPlusBoolean",
			text: `bool b = +true;`,
			want: "unexpected operand bool",
		},
		{
			name: "unaryPlusQubit",
			text: `qubit q; int n = +q;`,
			want: "unexpected qubit operand for +",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		if _, err := executor.Execute(circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Execute after compiling %q: error=%v, want containing %q", c.name, c.text, err, c.want)
		}
	}
}

func TestExecute_invalidCircuit(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name: "registerBroadcastCustomGate",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{
							Kind: "qubit",
							Size: &ir.Literal{Value: int64(1)},
						},
					},
					&ir.GateDefinition{
						Name:   "custom",
						Qubits: []string{"a", "b"},
					},
					&ir.GateCall{
						Name: "custom",
						Operands: []ir.Expr{
							&ir.Identifier{Name: "q"},
						},
					},
				},
			},
			want: "expects 2 operands",
		},
		{
			name: "registerBroadcastU",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{
							Kind: "qubit",
							Size: &ir.Literal{Value: int64(1)},
						},
					},
					&ir.GateCall{
						Name: "U",
						Operands: []ir.Expr{
							&ir.Identifier{Name: "q"},
						},
					},
				},
			},
			want: "expects 3 parameters",
		},
		{
			name: "registerBroadcastMissing",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{
							Kind: "qubit",
							Size: &ir.Literal{Value: int64(1)},
						},
					},
					&ir.GateCall{
						Name: "missing",
						Operands: []ir.Expr{
							&ir.Identifier{Name: "q"},
						},
					},
				},
			},
			want: "unknown primitive gate",
		},
		{
			name: "undefinedMutableArrayArgument",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "update",
						Params: []ir.Parameter{
							{
								Name: "a",
								Type: ir.Type{
									Kind: "array",
									Element: &ir.Type{
										Kind: "int",
									},
								},
							},
						},
					},
					&ir.ExpressionStatement{
						Expression: &ir.CallExpr{
							Name: "update",
							Args: []ir.Expr{
								&ir.Identifier{
									Name: "missing",
								},
							},
						},
					},
				},
			},
			want: "undefined identifier",
		},
		{
			name: "functionReadsGlobalVariable",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "n",
						Type: ir.Type{Kind: "int"},
					},
					&ir.FunctionDefinition{
						Name:       "f",
						ReturnType: &ir.Type{Kind: "int"},
						Body: []ir.Op{
							&ir.Return{Value: &ir.Identifier{Name: "n"}},
						},
					},
					&ir.ExpressionStatement{Expression: &ir.CallExpr{Name: "f"}},
				},
			},
			want: "undefined identifier",
		},
		{
			name: "functionWritesGlobalBit",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "b",
						Type: ir.Type{Kind: "bit"},
					},
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.Assignment{
								Target:   &ir.Identifier{Name: "b"},
								Operator: "=",
								Value:    &ir.Literal{Value: true},
							},
						},
					},
					&ir.ExpressionStatement{Expression: &ir.CallExpr{Name: "f"}},
				},
			},
			want: "undefined assignment target",
		},
		{
			name: "gateUsesGlobalQubit",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{Kind: "qubit"},
					},
					&ir.GateDefinition{
						Name:   "g",
						Qubits: []string{"target"},
						Body: []ir.Op{
							&ir.GateCall{
								Name: "U",
								Params: []ir.Expr{
									&ir.Literal{Value: 0.0},
									&ir.Literal{Value: 0.0},
									&ir.Literal{Value: 0.0},
								},
								Operands: []ir.Expr{&ir.Identifier{Name: "q"}},
							},
						},
					},
					&ir.GateCall{
						Name:     "g",
						Operands: []ir.Expr{&ir.Identifier{Name: "q"}},
					},
				},
			},
			want: "undefined identifier",
		},
		{
			name: "functionReadsLaterConstant",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.ExpressionStatement{Expression: &ir.Identifier{Name: "n"}},
						},
					},
					&ir.Declaration{
						Name:     "n",
						Type:     ir.Type{Kind: "int"},
						Constant: true,
						Value:    &ir.Literal{Value: int64(1)},
					},
					&ir.ExpressionStatement{Expression: &ir.CallExpr{Name: "f"}},
				},
			},
			want: "undefined identifier",
		},
		{
			name: "resolvedQubitNameConflict",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "q"}},
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{Kind: "qubit"},
					},
				},
			},
			want: "conflicts with resolved qubit",
		},
		{
			name: "resolvedClbitNameConflict",
			circuit: &ir.Circuit{
				Clbits: []ir.Wire{{Name: "b"}},
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "b",
						Type: ir.Type{Kind: "bit"},
					},
				},
			},
			want: "conflicts with resolved clbit",
		},
		{
			name: "resolvedAliasNameConflict",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{{Name: "q"}},
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "a",
						Type: ir.Type{Kind: "qubit"},
					},
					&ir.Alias{
						Name:  "q",
						Value: &ir.Identifier{Name: "a"},
					},
				},
			},
			want: "conflicts with resolved qubit",
		},
		{
			name: "nil",
			want: "nil circuit",
		},
		{
			name: "invalid wire",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "x",
						Qubits: []ir.Qubit{
							0,
						},
					},
				},
			},
			want: "out of range",
		},
		{
			name: "unknown primitive",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name: "unknown",
						Qubits: []ir.Qubit{
							0,
						},
					},
				},
			},
			want: "unknown primitive",
		},
		{
			name: "invalid signature",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name: "U",
						Qubits: []ir.Qubit{
							0,
						},
					},
				},
			},
			want: "parameters",
		},
		{
			name: "undefined identifier",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.ExpressionStatement{
						Expression: &ir.Identifier{
							Name: "missing",
						},
					},
				},
			},
			want: "undefined identifier",
		},
		{
			name: "constant assignment",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "n",
						Type: ir.Type{
							Kind: "int",
						},
						Value: &ir.Literal{
							Value: int64(1),
						},
						Constant: true,
					},
					&ir.Assignment{
						Target: &ir.Identifier{
							Name: "n",
						},
						Operator: "=",
						Value: &ir.Literal{
							Value: int64(2),
						},
					},
				},
			},
			want: "constant",
		},
	}

	for _, c := range cases {
		if _, err := executor.Execute(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%q", c.name, err, c.want)
		}
	}
}

func TestExecute_variables(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "argumentSnapshotAndArrayView",
			text: `
				def update(mutable array[int,2] a)->int {
					a[0]=7;
					return 2;
				}
				def combine(int before, readonly array[int,2] a, int after)->int {
					return 100*before+10*a[0]+after;
				}
				array[int,2] v={1,2};
				int n=combine(v[0],v,update(v));
			`,
			want: "map[n:172 v:[7 2]]",
		},
		{
			name: "maskedModBit",
			text: `uint[4] v=5; uint[4] w=2; int n=int((mod(v,w) & uint[4](3))[3][0]);`,
			want: "map[n:1 v:5 w:2]",
		},
		{
			name: "unsignedWordBitAndBool",
			text: `uint[4] v=8; int n=int(v[0][0] & true);`,
			want: "map[n:1 v:8]",
		},
		{
			name: "boolOrSignedWordBit",
			text: `int[4] v=3; int n=int(false | v[3][0]);`,
			want: "map[n:1 v:3]",
		},
		{
			name: "angleBitXorBool",
			text: `angle[4] v=0; int n=int(v[0][0] ^ true);`,
			want: "map[n:1 v:0]",
		},
		{
			name: "wordBitReadAndWrite",
			text: `uint[4] v=8; v[0]=v[0][0]&true; v[0][0]^=false; int n=int(v[0:0][0] | false);`,
			want: "map[n:1 v:8]",
		},
		{
			name: "invertedWordSlice",
			text: `uint[4] v=5; int n=int((~v[0:2])[1]);`,
			want: "map[n:0 v:5]",
		},
		{
			name: "singleCellWordRange",
			text: `uint[4] v=5; int n=int((~v[0:0])[0]);`,
			want: "map[n:1 v:5]",
		},
		{
			name: "computedRegisterSlice",
			text: `bit[3] v="101"; int n=int((~((~v)[0:1]))[0]);`,
			want: "map[n:1]",
		},
		{
			name: "invertedBitArray",
			text: `array[bit,2] a={1,0}; int n=int((~a)[1]);`,
			want: "map[a:[true false] n:1]",
		},
		{
			name: "bitArrayRowOperand",
			text: `array[bit,2,2] a={{1,0},{0,1}}; int n=int(("11" & a[1])[1]);`,
			want: "map[a:[[true false] [false true]] n:1]",
		},
		{
			name: "bitArrayParameterOperand",
			text: `
				def first(readonly array[bit,#dim=1] a)->int {
					return int((~a)[0]);
				}
				bit[2] v="01";
				int n=first(v);
			`,
			want: "map[n:1]",
		},
		{
			name: "slicedBitMask",
			text: `bit[4] v="1010"; int n=int(((~v) & "0101")[1:3][0]);`,
			want: "map[n:1]",
		},
		{
			name: "intIntLeftShiftIndex",
			text: `int[64] a=4; int[4] b=1; int n=int((a<<b)[60][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "intIntRightShiftIndex",
			text: `int[64] a=4; int[4] b=1; int n=int((a>>b)[62][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "intUintLeftShiftIndex",
			text: `int[64] a=4; uint[4] b=1; int n=int((a<<b)[60][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "intUintRightShiftIndex",
			text: `int[64] a=4; uint[4] b=1; int n=int((a>>b)[62][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "uintIntLeftShiftIndex",
			text: `uint[64] a=4; int[4] b=1; int n=int((a<<b)[60][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "uintIntRightShiftIndex",
			text: `uint[64] a=4; int[4] b=1; int n=int((a>>b)[62][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "uintUintLeftShiftIndex",
			text: `uint[64] a=4; uint[4] b=1; int n=int((a<<b)[60][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "uintUintRightShiftIndex",
			text: `uint[64] a=4; uint[4] b=1; int n=int((a>>b)[62][0]);`,
			want: "map[a:4 b:1 n:1]",
		},
		{
			name: "defaultAngleQuotientIndex",
			text: `int n=int((angle(pi/2)/angle(pi/2))[63][0]);`,
			want: "map[n:1]",
		},
		{
			name: "maskedRegisterIndex",
			text: `bit[2] b="11"; int n=int((b & "01")[1]);`,
			want: "map[n:1]",
		},
		{
			name: "unsignedModIndex",
			text: `uint[2] v=3; int n=int(mod(v,uint[2](2))[1][0]);`,
			want: "map[n:1 v:3]",
		},
		{
			name: "signedModIndex",
			text: `int[3] a=3; int[3] b=2; int n=int(mod(a,b)[2][0]);`,
			want: "map[a:3 b:2 n:1]",
		},
		{
			name: "bitwiseIndex",
			text: `uint[2] v=3; int n=int((v & v)[0][0]);`,
			want: "map[n:1 v:3]",
		},
		{
			name: "unaryRegisterIndex",
			text: `bit[2] b="01"; int n=int((~b)[0]);`,
			want: "map[n:1]",
		},
		{
			name: "readonlyBitView",
			text: `def first(readonly array[bit,2] a)->int{return int(a[0]);} bit[2] b="01"; int n=first(b[{1,0}]);`,
			want: "map[n:1]",
		},
		{
			name: "defaultAngleSelection",
			text: `angle v=0; int n=int(v[0][0]);`,
			want: "map[n:0 v:0]",
		},
		{
			name: "wordReslicedAfterSingleBit",
			text: `uint[2] v=3; int n=int(v[0][0:0][0]);`,
			want: "map[n:1 v:3]",
		},
		{
			name: "wordSelection",
			text: `uint[2] b=3; int n=int(b[0][0])+int(b[0:1][1]);`,
			want: "map[b:3 n:2]",
		},
		{
			name: "readonlyTemporarySlice",
			text: `def first(readonly array[int,2] a)->int{return a[0];} array[int,3] v={1,2,3}; int n=first(array[int,3](v)[1:2]);`,
			want: "map[n:2 v:[1 2 3]]",
		},
		{
			name: "mutableChainedRange",
			text: `def f(mutable array[int,2] a){a[0]=7;} array[int,3] v={1,2,3}; f(v[1:2][1:-1:0]);`,
			want: "map[v:[1 2 7]]",
		},
		{
			name: "mutableRegisterSetAfterRow",
			text: `def f(mutable array[bit,2] a){a[0]=1;} array[bit[2],1] v={"00"}; f(v[0][{1,0}]);`,
			want: "map[v:[[false true]]]",
		},
		{
			name: "integerConstant",
			text: "const int a = 42;",
			want: "map[a:42]",
		},
		{
			name: "unsignedProduct",
			text: "const uint N = 3 * 5;",
			want: "map[N:15]",
		},
		{
			name: "floatArithmetic",
			text: "int a = 42; float b = float(a); float c = b + 0.1;",
			want: "map[a:42 b:42 c:42.1]",
		},
		{
			name: "castExpression",
			text: "int a = 42; float b = float(a+0.1);",
			want: "map[a:42 b:42.1]",
		},
		{
			name: "intIdentity",
			text: "int a = int(42);",
			want: "map[a:42]",
		},
		{
			name: "truncateToInt",
			text: "int a = int(42.123);",
			want: "map[a:42]",
		},
		{
			name: "unsignedInteger",
			text: "uint a = uint(42);",
			want: "map[a:42]",
		},
		{
			name: "truncateToUint",
			text: "uint a = uint(42.123);",
			want: "map[a:42]",
		},
		{
			name: "int32Declaration",
			text: "int[32] a = 42;",
			want: "map[a:42]",
		},
		{
			name: "int64Declaration",
			text: "int[64] a = 42;",
			want: "map[a:42]",
		},
		{
			name: "countIterations",
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + 1;
				}
			`,
			want: "map[a:10]",
		},
		{
			name: "sumIndices",
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + i;
				}
			`,
			want: "map[a:45]",
		},
		{
			name: "computedStart",
			text: `
				int a = 0;
				for int i in [(1-1):9] {
					a = a + i;
				}
			`,
			want: "map[a:45]",
		},
		{
			name: "computedEnd",
			text: `
				int R = 10;
				int a = 0;
				for int i in [0:R-1] {
					a = a + i;
				}
			`,
			want: "map[R:10 a:45]",
		},
		{
			name: "forBreak",
			text: `
				int a = 0;
				for int i in [0:10] {
					a = a + 1;
					if ( a > 10 ) {
						break;
					}
					a = a + 1;
				}
			`,
			want: "map[a:11]",
		},
		{
			name: "forContinue",
			text: `
				int a = 0;
				for int i in [0:9] {
					a = a + 1;
					if ( a > 10 ) {
						continue;
					}
					a = a + 1;
				}
			`,
			want: "map[a:15]",
		},
		{
			name: "whileCondition",
			text: `
				int a = 0;
				while (a < 10) {
					a = a + 1;
				}
			`,
			want: "map[a:10]",
		},
		{
			name: "whileBreak",
			text: `
				int a = 0;
				while (a < 100) {
					a = a + 1;
					if ( a > 10 ) {
						break;
					}
					a = a + 10;
				}
			`,
			want: "map[a:12]",
		},
		{
			name: "whileContinue",
			text: `
				int a = 0;
				while (a < 100) {
					a = a + 1;
					if ( a < 10 ) {
						continue;
					}
					a = a + 10;
				}
			`,
			want: "map[a:108]",
		},
		{
			name: "nestedBreak",
			text: `
				int a = 0;
				for int i in [0:10] {
					{
						if (a > 2) {
							break;
						}
						a = a + 1;
					}
					a = a + 100;
				}
			`,
			want: "map[a:101]",
		},
		{
			name: "nestedContinue",
			text: `
				int a = 0;
				for int i in [0:10] {
					{
						if (a > 2) {
							continue;
						}
						a = a + 1;
					}
					a = a + 100;
				}
			`,
			want: "map[a:101]",
		},
		{
			name: "voidCallStatement",
			text: `
				array[int, 1] result;
				def update(mutable array[int, 1] a) { a[0] = 1; }
				update(result);
			`,
			want: "map[result:[1]]",
		},
		{
			name: "matchingCase",
			text: `
				int a = 15;
				int b = 0;
				switch (a) {
					case 15 {
						b = 15;
					}
					default {
						b = -1;
					}
				}
			`,
			want: "map[a:15 b:15]",
		},
		{
			name: "defaultCase",
			text: `
				int a = 20;
				int b = 0;
				switch (a) {
					case 15 {
						b = 15;
					}
					default {
						b = -1;
					}
				}
			`,
			want: "map[a:20 b:-1]",
		},
		{
			name: "multipleCases",
			text: `
				int a = 20;
				int b = 0;
				switch (a) {
					case 1, 2, 3{
						b = 15;
					}
					case 20 {
						b = -1;
					}
				}
			`,
			want: "map[a:20 b:-1]",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if fmt.Sprintf("%v", result.Variables) != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, result.Variables, c.want)
		}
	}
}

func TestExecute_gateCallStatement(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "pauliX",
			text: "qubit q; U(pi, 0, pi) q; gphase(-pi/2);",
			want: []string{
				"[1] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "hadamard",
			text: `qubit q; U(pi/2, 0, pi) q; gphase(-pi/4);`,
			want: []string{
				"[0] ( 0.7071 0.0000i): 0.5000",
				"[1] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "globalPhase",
			text: `qubit q; gphase(-π/2);`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			name: "entangledPair",
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				ctrl @ U(pi, 0, pi) q[0], q[1];
				ctrl @ gphase(-pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "inversePair",
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				inv @ U(pi/2, 0, pi) q[0];
			`,
			want: []string{
				"[00] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "squaredGate",
			text: `
				qubit[2] q;
				pow(2) @ U(pi/2, 0, pi) q[0];
				gphase(-pi/2);
			`,
			want: []string{
				"[00] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "fractionalPower",
			text: `
				qubit[2] q;
				pow(0.5) @ U(pi, 0, pi) q[0];
				gphase(-pi/4);
				pow(0.5) @ U(pi, 0, pi) q[0];
				gphase(-pi/4);
			`,
			want: []string{
				"[10] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "cubedGate",
			text: `qubit[2] q; pow(3) @ U(pi/2, 0, pi) q[0]; gphase(-3*pi/4);`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[10] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "customHadamard",
			text: `
				gate h q0 { U(pi/2, 0, pi) q0; gphase(-pi/4); }
				gate cx q0, q1 { ctrl @ U(pi, 0, pi) q0, q1; ctrl @ gphase(-pi/2) q0; }
				qubit[2] q;
				h q[0];
				cx q[0], q[1];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "customPauliGates",
			text: `
				gate x q0 { U(pi, 0, pi) q0; gphase(-pi/2); }
				gate y q0 { U(pi, pi/2, pi/2) q0; gphase(-pi/2); }
				qubit q;
				x q;
				y q;
			`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			name: "nestedGates",
			text: `
				gate x q { U(pi, 0, pi) q; gphase(-pi/2); }
				gate y q { U(pi, pi/2, pi/2) q; gphase(-pi/2); }
				gate xy q { x q; y q; }
				qubit q;
				xy q;
			`,
			want: []string{
				"[0] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			name: "parameterizedGate",
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; gphase(-p0/2); }
				qubit q;
				u(pi, 0, pi) q;
			`,
			want: []string{
				"[1] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "broadcastParameterizedGate",
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; gphase(-p0/2); }
				qubit[2] q;
				u(pi, 0, pi) q;
			`,
			want: []string{
				"[11] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "positiveControl",
			text: `
				qubit q0;
				qubit q1;
				U(pi/2.0, 0, pi) q0;
				gphase(-pi/4);
				ctrl @ U(pi, 0, pi) q0, q1;
				ctrl @ gphase(-pi/2) q0;
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "chainedControls",
			text: `
				qubit[3] q;
				U(pi/2.0, 0, pi) q[{0, 1}];
				gphase(-pi/2);
				ctrl @ ctrl @ U(pi, 0, pi) q[0], q[1], q[2];
				ctrl @ ctrl @ gphase(-pi/2) q[0], q[1];
			`,
			want: []string{
				"[000] ( 0.5000 0.0000i): 0.2500",
				"[010] ( 0.5000 0.0000i): 0.2500",
				"[100] ( 0.5000 0.0000i): 0.2500",
				"[111] ( 0.5000 0.0000i): 0.2500",
			},
		},
		{
			name: "doubleControl",
			text: `
				qubit[3] q;
				U(pi/2.0, 0, pi) q[{0, 1}];
				gphase(-pi/2);
				ctrl(2) @ U(pi, 0, pi) q[0], q[1], q[2];
				ctrl(2) @ gphase(-pi/2) q[0], q[1];
			`,
			want: []string{
				"[000] ( 0.5000 0.0000i): 0.2500",
				"[010] ( 0.5000 0.0000i): 0.2500",
				"[100] ( 0.5000 0.0000i): 0.2500",
				"[111] ( 0.5000 0.0000i): 0.2500",
			},
		},
		{
			name: "negativeControl",
			text: `
				qubit q0;
				qubit q1;
				U(pi/2.0, 0, pi) q0;
				gphase(-pi/4);
				negctrl @ U(pi, 0, pi) q0, q1;
				negctrl @ gphase(-pi/2) q0;
			`,
			want: []string{
				"[01] ( 0.7071 0.0000i): 0.5000",
				"[10] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "inverseWithConstants",
			text: `
				qubit q;
				U(pi, tau, euler) q;
				inv @ U(pi, tau, euler) q;
			`,
			want: []string{
				"[0] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "powerWithConstant",
			text: `
				const float half = pi / 2;
				qubit q;
				pow(2) @ U(half, -half, half) q;
				gphase(-half);
			`,
			want: []string{
				"[1] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			name: "inversePower",
			text: `
				qubit q;
				inv @ pow(2) @ U(pi, 0, pi) q;
				gphase(pi);
			`,
			want: []string{
				"[0] ( 1.0000 0.0000i): 1.0000",
			},
		},
		{
			name: "inverseSquareRoot",
			text: `qubit q; inv @ pow(0.5) @ U(0.3, 1.1, 2.7) q; gphase(0.3/4);`,
			want: []string{
				"[0] ( 0.9958 0.0040i): 0.9915",
				"[1] ( 0.0905-0.0164i): 0.0085",
			},
		},
		{
			name: "squareRootInverse",
			text: `qubit q; pow(0.5) @ inv @ U(0.3, 1.1, 2.7) q; gphase(0.3/4);`,
			want: []string{
				"[0] ( 0.9958 0.0040i): 0.9915",
				"[1] ( 0.0905-0.0164i): 0.0085",
			},
		},
		{
			name: "mixedControls",
			text: `
				qubit[3] q;
				U(pi/2.0, 0, pi) q[{0, 1}];
				gphase(-pi/2);
				ctrl @ negctrl @ U(pi, 0, pi) q[0], q[1], q[2];
				ctrl @ negctrl @ gphase(-pi/2) q[0], q[1];
			`,
			want: []string{
				"[000] ( 0.5000 0.0000i): 0.2500",
				"[010] ( 0.5000 0.0000i): 0.2500",
				"[101] ( 0.5000 0.0000i): 0.2500",
				"[110] ( 0.5000 0.0000i): 0.2500",
			},
		},
		{
			name: "squaredRotation",
			// RX(pi/2)^2 = -iX
			text: `
				qubit q;
				pow(2.0) @ U(pi/2, -pi/2, pi/2) q;
				gphase(-pi/2);
			`,
			want: []string{
				"[1] ( 0.0000-1.0000i): 1.0000",
			},
		},
		{
			name: "successiveRotations",
			text: `
				qubit q;
				U(pi/2, -pi/2, pi/2) q;
				gphase(-pi/4);
			`,
			want: []string{
				"[0] ( 0.7071 0.0000i): 0.5000",
				"[1] ( 0.0000-0.7071i): 0.5000",
			},
		},
		{
			name: "inverseControlled",
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				inv @ ctrl @ U(pi, 0, pi) q[0], q[1];
				ctrl @ gphase(pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "controlledInverse",
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				ctrl @ inv @ U(pi, 0, pi) q[0], q[1];
				ctrl @ gphase(pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.7071 0.0000i): 0.5000",
			},
		},
		{
			name: "controlledPower",
			text: `
				qubit[2] q;
				U(pi/2, 0, pi) q[0];
				gphase(-pi/4);
				ctrl @ pow(2) @ U(pi/2, -pi/2, pi/2) q[0], q[1];
				ctrl @ gphase(-pi/2) q[0];
			`,
			want: []string{
				"[00] ( 0.7071 0.0000i): 0.5000",
				"[11] ( 0.0000-0.7071i): 0.5000",
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		states := q.Trunc(result.Q.State(), epsilon.AbsTol*epsilon.AbsTol)
		if got := len(states); got != len(c.want) {
			t.Errorf("%s: %s: got %d states, want %d", c.name, c.text, got, len(c.want))
			continue
		}

		for i, s := range states {
			if s.String() == c.want[i] {
				continue
			}

			t.Errorf("%s: got=%v, want=%v", c.name, s.String(), c.want[i])
		}
	}
}

func TestExecute_forStatementStep(t *testing.T) {
	type want struct {
		Count  int64
		Result int64
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "positive step",
			text: `for int i in [0:2:6] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  4,
				Result: 246,
			},
		},
		{
			name: "negative step",
			text: `for int i in [6:-2:0] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  4,
				Result: 6420,
			},
		},
		{
			name: "positive step past end",
			text: `for int i in [1:3:8] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 147,
			},
		},
		{
			name: "negative step past end",
			text: `for int i in [5:-2:0] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 531,
			},
		},
		{
			name: "equal bounds positive step",
			text: `for int i in [3:2:3] { count = count + 1; result = i; }`,
			want: want{
				Count:  1,
				Result: 3,
			},
		},
		{
			name: "equal bounds negative step",
			text: `for int i in [3:-2:3] { count = count + 1; result = i; }`,
			want: want{
				Count:  1,
				Result: 3,
			},
		},
		{
			name: "empty positive range",
			text: `for int i in [3:2:0] { count = count + 1; result = i; }`,
			want: want{
				Count:  0,
				Result: 0,
			},
		},
		{
			name: "empty negative range",
			text: `for int i in [0:-2:3] { count = count + 1; result = i; }`,
			want: want{
				Count:  0,
				Result: 0,
			},
		},
		{
			name: "step expression",
			text: `const int stride = 2; for int i in [1:stride:5] { count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 135,
			},
		},
		{
			name: "break",
			text: `for int i in [6:-2:0] { count = count + 1; result = result * 10 + i; if (i == 4) { break; } }`,
			want: want{
				Count:  2,
				Result: 64,
			},
		},
		{
			name: "continue",
			text: `for int i in [0:2:6] { if (i == 2) { continue; } count = count + 1; result = result * 10 + i; }`,
			want: want{
				Count:  3,
				Result: 46,
			},
		},
		{
			name: "maximum integer default step",
			text: `for int i in [9223372036854775807:9223372036854775807] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MaxInt64,
			},
		},
		{
			name: "minimum integer negative step",
			text: `for int i in [(-9223372036854775807-1):-1:(-9223372036854775807-1)] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MinInt64,
			},
		},
		{
			name: "positive step overflow",
			text: `for int i in [9223372036854775806:2:9223372036854775807] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MaxInt64 - 1,
			},
		},
		{
			name: "negative step overflow",
			text: `for int i in [-9223372036854775807:-2:(-9223372036854775807-1)] { count = count + 1; result = i; if (count == 2) { break; } }`,
			want: want{
				Count:  1,
				Result: math.MinInt64 + 1,
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`int count = 0; int result = 0; ` + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := result.Variables["count"]; got != c.want.Count {
			t.Errorf("%s: count=%v, want=%v", c.name, got, c.want.Count)
		}

		if got := result.Variables["result"]; got != c.want.Result {
			t.Errorf("%s: result=%v, want=%v", c.name, got, c.want.Result)
		}
	}
}

func TestExecute_programContinuesAfterScope(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int64
	}{
		{
			name: "if",
			body: `if (true) { n = 1; n = 2; }`,
			want: 12,
		},
		{
			name: "else",
			body: `if (false) {} else { n = 1; n = 2; }`,
			want: 12,
		},
		{
			name: "empty if",
			body: `if (true) {}`,
			want: 10,
		},
		{
			name: "scope",
			body: `{ n = 1; n = 2; }`,
			want: 12,
		},
		{
			name: "nested scope",
			body: `{ if (true) { n = 1; n = 2; } n = 3; }`,
			want: 13,
		},
		{
			name: "expression",
			body: `1 + 2;`,
			want: 10,
		},
		{
			name: "function call",
			body: `def f() -> int { return 1; } f();`,
			want: 10,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`int n = 0; ` + c.body + ` n = n + 10;`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Variables["n"]; got != c.want {
			t.Errorf("%s: n=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestExecute_returnStopsExecution(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "direct",
			body: `return 1;`,
		},
		{
			name: "if",
			body: `if (true) { return 1; state[0] = 1; }`,
		},
		{
			name: "else",
			body: `if (false) {} else { return 1; state[0] = 1; }`,
		},
		{
			name: "nested scope",
			body: `{ { return 1; } state[0] = 1; }`,
		},
		{
			name: "for",
			body: `for int i in [0:2] { return 1; state[0] = 1; }`,
		},
		{
			name: "while",
			body: `while (true) { return 1; state[0] = 1; break; }`,
		},
		{
			name: "switch case",
			body: `switch (1) { case 1 { return 1; state[0] = 1; } }`,
		},
		{
			name: "switch default",
			body: `switch (1) { case 2 {} default { return 1; state[0] = 1; } }`,
		},
		{
			name: "function call",
			body: `return g(state);`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
				array[int, 1] state = {0};
				def g(mutable array[int, 1] state) -> int { return 1; state[0] = 1; }
				qubit q;
				def f(qubit arg, mutable array[int, 1] state) -> int { ` + c.body + ` U(pi, 0, pi) arg; return 2; }
				int result = f(q, state);
				int touched = state[0];
				int after = 3;
		`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; got != int64(1) {
			t.Errorf("%s: result=%v, want 1", c.name, got)
		}

		if got := result.Variables["touched"]; got != int64(0) {
			t.Errorf("%s: executed statements after return: touched=%v", c.name, got)
		}

		if got := result.Variables["after"]; got != int64(3) {
			t.Errorf("%s: caller did not continue: after=%v", c.name, got)
		}

		if got := result.Q.Probability()[0]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: executed gate after return: P(0)=%v", c.name, got)
		}
	}
}

func TestExecute_localBindings(t *testing.T) {
	type want struct {
		Variables     string
		Probabilities []float64
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "loop variable",
			text: `int i=100; int sum=0; for int i in [0:2] { sum=sum+i; }`,
			want: want{
				Variables: "map[i:100 sum:3]",
			},
		},
		{
			name: "nested loop variables",
			text: `int i=100; int sum=0; for int i in [0:1] { for int i in [0:1] { sum=sum+i; } sum=sum+i; }`,
			want: want{
				Variables: "map[i:100 sum:3]",
			},
		},
		{
			name: "gate parameter",
			text: `float theta=0.0; gate g(theta) a { U(theta,0,0) a; } qubit q; g(pi) q;`,
			want: want{
				Variables: "map[theta:0]",
				Probabilities: []float64{
					0,
					1,
				},
			},
		},
		{
			name: "nested gate parameters",
			text: `float theta=0.0;
				gate inner(theta) a { U(theta,0,0) a; }
				gate outer(theta) a { inner(2*theta) a; U(theta,0,0) a; }
				qubit q; outer(pi/2) q;`,
			want: want{
				Variables: "map[theta:0]",
				Probabilities: []float64{
					0.5,
					0.5,
				},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := fmt.Sprint(result.Variables); got != c.want.Variables {
			t.Errorf("%s: got=%s, want=%s", c.name, got, c.want.Variables)
		}

		if got := result.Q.Probability(); len(c.want.Probabilities) > 0 && !slices.EqualFunc(got, c.want.Probabilities, func(a, b float64) bool {
			return math.Abs(a-b) <= 1e-8
		}) {
			t.Errorf("%s: probabilities=%v, want=%v", c.name, got, c.want.Probabilities)
		}
	}
}

func TestExecute_endInInclude(t *testing.T) {
	cases := []struct {
		name string
		code string
		want int64
	}{
		{
			name: "endInFile",
			code: "end;",
			want: 0,
		},
		{
			name: "normalInclude",
			code: "int inside=1;",
			want: 1,
		},
		{
			name: "endInFunction",
			code: "def stop() -> int { end; } int inside=stop();",
			want: 0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "included.qasm")
			if err := os.WriteFile(path, []byte(c.code), 0600); err != nil {
				t.Fatalf("os.WriteFile: %v", err)
			}

			circuit, err := compiler.Compile(fmt.Sprintf(`int touched=0; include %q; touched=1;`, path))
			if err != nil {
				t.Fatalf("compile: %v", err)
			}

			result, err := executor.Execute(circuit)
			if err != nil {
				t.Fatalf("%s: %v", c.code, err)
			}

			if got := result.Variables["touched"]; got != c.want {
				t.Errorf("%s: touched=%v, want=%v", c.code, got, c.want)
			}
		})
	}
}

func TestExecute_broadcast(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{
			name: "stackedControlsWithReversedTargets",
			text: `
				qubit[2] a;
				qubit[2] b;
				qubit c;
				qubit[2] t;
				U(pi,0,pi) a[0];
				U(pi,0,pi) b[0];
				ctrl(2) @ negctrl @ pow(1) @ U(pi,0,pi) a,b,c,t[1:-1:0];
			`,
			want: 0b1010001,
		},
		{
			name: "register control and scalar target",
			text: `qubit[2] c; qubit t; U(pi,0,pi) c[0]; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b101,
		},
		{
			name: "register control and register target",
			text: `qubit[2] c; qubit[2] t; U(pi,0,pi) c[0]; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b1010,
		},
		{
			name: "scalar control and register target",
			text: `qubit c; qubit[2] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b111,
		},
		{
			name: "negative register control",
			text: `qubit[2] c; qubit[2] t; U(pi,0,pi) c[0]; negctrl @ U(pi,0,pi) c,t;`,
			want: 0b1001,
		},
		{
			name: "negative scalar control",
			text: `qubit c; qubit[2] t; negctrl @ U(pi,0,pi) c,t;`,
			want: 0b011,
		},
		{
			name: "multiple register controls",
			text: `qubit[2] a; qubit[2] b; qubit[2] t; U(pi,0,pi) a[0]; U(pi,0,pi) b[0]; ctrl(2) @ U(pi,0,pi) a,b,t;`,
			want: 0b101010,
		},
		{
			name: "mixed controls",
			text: `qubit[2] a; qubit b; qubit[2] t; U(pi,0,pi) a[0]; ctrl @ negctrl @ U(pi,0,pi) a,b,t;`,
			want: 0b10010,
		},
		{
			name: "user-defined gate",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit[2] c; qubit[2] t; U(pi,0,pi) c[0]; cx c,t;`,
			want: 0b1010,
		},
		{
			name: "single-element arrays",
			text: `qubit[1] c; qubit[1] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b11,
		},
		{
			name: "indexed single-element control array",
			text: `qubit[1] c; qubit[2] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c[0],t;`,
			want: 0b111,
		},
		{
			name: "indexed single-element target array",
			text: `qubit[2] c; qubit[1] t; U(pi,0,pi) c[0]; ctrl @ U(pi,0,pi) c,t[0];`,
			want: 0b101,
		},
		{
			name: "scalar alias",
			text: `qubit[1] a; let c=a[0]; qubit[2] t; U(pi,0,pi) c; ctrl @ U(pi,0,pi) c,t;`,
			want: 0b111,
		},
		{
			name: "user-defined gate with scalar control",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } qubit c; qubit[2] t; U(pi,0,pi) c; cx c,t;`,
			want: 0b111,
		},
		{
			name: "nested user-defined gate with single-element arrays",
			text: `gate cx c,t { ctrl @ U(pi,0,pi) c,t; } gate g c,t { cx c,t; } qubit[1] c; qubit[1] t; U(pi,0,pi) c; g c,t;`,
			want: 0b11,
		},
		{
			name: "subroutine scalar parameter",
			text: `def f(qubit c, qubit[2] t) { ctrl @ U(pi,0,pi) c,t; } qubit[1] c; qubit[2] t; U(pi,0,pi) c; f(c[0],t);`,
			want: 0b111,
		},
		{
			name: "barrier only",
			text: `gate g a { barrier a; } qubit q; g q;`,
			want: 0b0,
		},
		{
			name: "barrier before gate",
			text: `gate g a { barrier a; U(pi, 0, pi) a; } qubit q; g q;`,
			want: 0b1,
		},
		{
			name: "barrier between gates",
			text: `gate g a { U(pi, 0, pi) a; barrier a; inv @ U(pi, 0, pi) a; } qubit q; g q;`,
			want: 0b0,
		},
		{
			name: "barrier without operands",
			text: `gate g a { barrier; U(pi, 0, pi) a; } qubit q; g q;`,
			want: 0b1,
		},
		{
			name: "nested gate",
			text: `gate g a { barrier a; U(pi, 0, pi) a; } gate h a { g a; barrier a; } qubit q; h q;`,
			want: 0b1,
		},
		{
			name: "parameterized broadcast",
			text: `gate g(theta) a { U(theta, 0, pi) a; barrier a; } qubit[2] q; g(pi) q;`,
			want: 0b11,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Q.Probability()[c.want]; math.Abs(got-1) > 1e-8 {
			t.Errorf("%s: P(%b)=%v, want 1; probabilities=%v", c.name, c.want, got, result.Q.Probability())
		}
	}
}

func TestExecute_bitRegisterAssignmentCopies(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "declaration then write destination",
			text: `bit[2] a = "10"; bit[2] b = a; b[0] = false;`,
			want: "map[a:[true false] b:[false false]]",
		},
		{
			name: "declaration then write source",
			text: `bit[2] a = "10"; bit[2] b = a; a[0] = false;`,
			want: "map[a:[false false] b:[true false]]",
		},
		{
			name: "assignment then write destination",
			text: `bit[2] a = "10"; bit[2] b = "00"; b = a; b[0] = false;`,
			want: "map[a:[true false] b:[false false]]",
		},
		{
			name: "assignment then write source",
			text: `bit[2] a = "10"; bit[2] b = "00"; b = a; a[0] = false;`,
			want: "map[a:[false false] b:[true false]]",
		},
		{
			name: "assignment from nested scope",
			text: `bit[2] a = "10"; bit[2] b = "00"; if (true) { b = a; b[0] = false; }`,
			want: "map[a:[true false] b:[false false]]",
		},
		{
			name: "measurement into destination",
			text: `qubit q; reset q; bit[2] a = "10"; bit[2] b = a; measure q -> b[0];`,
			want: "map[a:[true false] b:[false false]]",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if got := fmt.Sprint(result.Clbits); got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_bitwiseDoesNotMutateOperands(t *testing.T) {
	cases := []struct {
		name string
		expr string
	}{
		{
			name: "a & b",
			expr: `a & b`,
		},
		{
			name: "a | b",
			expr: `a | b`,
		},
		{
			name: "a ^ b",
			expr: `a ^ b`,
		},
		{
			name: "~a",
			expr: `~a`,
		},
		{
			name: "a << 0",
			expr: `a << 0`,
		},
		{
			name: "a << 1",
			expr: `a << 1`,
		},
		{
			name: "a >> 1",
			expr: `a >> 1`,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`bit[4] a = "1010"; bit[4] b = "1100"; bit[4] c = ` + c.expr + `; c[0] = false;`)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
			continue
		}

		if !reflect.DeepEqual(result.Clbits["a"], []bool{
			true,
			false,
			true,
			false,
		}) {
			t.Errorf("%s: operands changed: %v", c.name, result.Clbits)
		}

		if !reflect.DeepEqual(result.Clbits["b"], []bool{
			true,
			true,
			false,
			false,
		}) {
			t.Errorf("%s: operands changed: %v", c.name, result.Clbits)
		}
	}
}

func TestExecute_endPropagation(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "statement",
			text: `end;`,
		},
		{
			name: "nested scope",
			text: `{ { end; } touch(q); }`,
		},
		{
			name: "if",
			text: `if (true) { end; }`,
		},
		{
			name: "else",
			text: `if (false) {} else { end; }`,
		},
		{
			name: "for body",
			text: `for int i in [0:1] { end; }`,
		},
		{
			name: "while body",
			text: `while (true) { end; }`,
		},
		{
			name: "switch body",
			text: `switch (1) { case 1 { end; } }`,
		},
		{
			name: "function",
			text: `stop();`,
		},
		{
			name: "nested return",
			text: `def f() -> int { return stop(); } f();`,
		},
		{
			name: "initializer",
			text: `int result=stop();`,
		},
		{
			name: "array literal",
			text: `array[int[64], 2] result={stop(),touch(q)};`,
		},
		{
			name: "cast",
			text: `int(stop());`,
		},
		{
			name: "additive left",
			text: `stop()+touch(q);`,
		},
		{
			name: "additive right",
			text: `1+stop();`,
		},
		{
			name: "multiplicative",
			text: `stop()*touch(q);`,
		},
		{
			name: "unary",
			text: `-stop();`,
		},
		{
			name: "power",
			text: `stop()**touch(q);`,
		},
		{
			name: "equality",
			text: `stop()==touch(q);`,
		},
		{
			name: "comparison",
			text: `stop()<touch(q);`,
		},
		{
			name: "logical and",
			text: `true && stop();`,
		},
		{
			name: "logical or",
			text: `false || stop();`,
		},
		{
			name: "bitwise",
			text: `1 & uint[8](stop());`,
		},
		{
			name: "shift",
			text: `1 << stop();`,
		},
		{
			name: "argument",
			text: `mod(stop(),touch(q));`,
		},
		{
			name: "if condition",
			text: `if (stop()) { touch(q); }`,
		},
		{
			name: "while condition",
			text: `while (stop()) { touch(q); }`,
		},
		{
			name: "for range",
			text: `for int i in [0:stop()] { touch(q); }`,
		},
		{
			name: "switch expression",
			text: `switch (stop()) { case 1 {} default { touch(q); } }`,
		},
		{
			name: "gate argument",
			text: `U(stop(),touch(q),0) q;`,
		},
		{
			name: "global phase",
			text: `gphase(stop());`,
		},
		{
			name: "gate power",
			text: `pow(stop()) @ U(0,0,0) q;`,
		},

		{
			name: "user gate argument",
			text: `gate g(theta) a { U(theta,0,0) a; } g(stop()) q;`,
		},
		{
			name: "index",
			text: `reg[stop()];`,
		},
		{
			name: "index range",
			text: `reg[0:stop()];`,
		},
		{
			name: "bit index",
			text: `bit[1] m; m[stop()];`,
		},
		{
			name: "bit index range",
			text: `bit[1] m; m[0:stop()];`,
		},
		{
			name: "reset operand",
			text: `reset reg[stop()];`,
		},
		{
			name: "measurement operand",
			text: `measure reg[stop()];`,
		},
		{
			name: "assignment index",
			text: `bit[1] result; result[stop()]=touch(q);`,
		},
		{
			name: "measurement target",
			text: `bit[1] result; measure q -> result[stop()];`,
		},
		{
			name: "array initializer",
			text: `array[int[64], 1] result = {stop()};`,
		},
	}

	for _, c := range cases {
		text := `
				int touched=0; qubit[1] reg; let q = reg[0];
				def stop() -> int { end; }
				def touch(qubit arg) -> int { U(pi,0,pi) arg; return 1; }
			` + c.text + ` touched=1; U(pi,0,pi) q;`

		circuit, err := compiler.Compile(text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := result.Variables["touched"]; got != int64(0) {
			t.Errorf("%s: statement after end executed: %v", c.name, got)
		}

		if !result.Q.
			Qubit().
			IsZero() {
			t.Errorf("%s: gate after end executed", c.name)
		}
	}
}

func TestExecute_floatExpression(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "1 + 3",
			text: "1 + 3;",
			want: "4",
		},
		{
			name: "1.1 + 3",
			text: "1.1 + 3;",
			want: "4.1",
		},
		{
			name: "1.0 - 3",
			text: "1.0 - 3;",
			want: "-2",
		},
		{
			name: "1 - 3.1",
			text: "1 - 3.1;",
			want: "-2.1",
		},
		{
			name: "1.3 - 3.1",
			text: "1.3 - 3.1;",
			want: "-1.8",
		},
		{
			name: "int(1.5)+int(2.5)",
			text: "int(1.5)+int(2.5);",
			want: "3",
		},
		{
			name: "int(1.5)-int(2.5)",
			text: "int(1.5)-int(2.5);",
			want: "-1",
		},
		{
			name: "int(2.5)+1",
			text: "int(2.5)+1;",
			want: "3",
		},
		{
			name: "int(2.5)+1.5",
			text: "int(2.5)+1.5;",
			want: "3.5",
		},
		{
			name: "1+int(2.5)",
			text: "1+int(2.5);",
			want: "3",
		},
		{
			name: "1.5+int(2.5)",
			text: "1.5+int(2.5);",
			want: "3.5",
		},
		{
			name: "int(2.5)-1",
			text: "int(2.5)-1;",
			want: "1",
		},
		{
			name: "int(2.5)-1.5",
			text: "int(2.5)-1.5;",
			want: "0.5",
		},
		{
			name: "1-int(2.5)",
			text: "1-int(2.5);",
			want: "-1",
		},
		{
			name: "1.5-int(2.5)",
			text: "1.5-int(2.5);",
			want: "-0.5",
		},
		{
			name: "1 * 3",
			text: "1 * 3;",
			want: "3",
		},
		{
			name: "1.0 * 3",
			text: "1.0 * 3;",
			want: "3",
		},
		{
			name: "2 * 3.1",
			text: "2 * 3.1;",
			want: "6.2",
		},
		{
			name: "2.5 * 3.1",
			text: "2.5 * 3.1;",
			want: "7.75",
		},
		{
			name: "4 / 2",
			text: "4 / 2;",
			want: "2",
		},
		{
			name: "10 % 3",
			text: "10 % 3;",
			want: "1",
		},
		{
			name: "int(1) * int(3)",
			text: "int(1) * int(3);",
			want: "3",
		},
		{
			name: "int(9) / int(3)",
			text: "int(9) / int(3);",
			want: "3",
		},
		{
			name: "int(9) % int(3)",
			text: "int(9) % int(3);",
			want: "0",
		},
		{
			name: "int(1) * 3",
			text: "int(1) * 3;",
			want: "3",
		},
		{
			name: "int(9) / 3",
			text: "int(9) / 3;",
			want: "3",
		},
		{
			name: "int(9) % 3",
			text: "int(9) % 3;",
			want: "0",
		},
		{
			name: "int(1) * 3.0",
			text: "int(1) * 3.0;",
			want: "3",
		},
		{
			name: "int(9) / 3.0",
			text: "int(9) / 3.0;",
			want: "3",
		},
		{
			name: "9 % int(3)",
			text: "9 % int(3);",
			want: "0",
		},
		{
			name: "1 * int(3)",
			text: "1 * int(3);",
			want: "3",
		},
		{
			name: "9 / int(3)",
			text: "9 / int(3);",
			want: "3",
		},
		{
			name: "1.0 * int(3)",
			text: "1.0 * int(3);",
			want: "3",
		},
		{
			name: "9.0 / int(3)",
			text: "9.0 / int(3);",
			want: "3",
		},
		{
			name: "(1 + 3) * 4",
			text: "(1 + 3) * 4;",
			want: "16",
		},
		{
			name: "sin(1.0)",
			text: "sin(1.0);",
			want: "0.8414709848078965",
		},
		{
			name: "cos(1.0)",
			text: "cos(1.0);",
			want: "0.5403023058681398",
		},
		{
			name: "tan(1.0)",
			text: "tan(1.0);",
			want: "1.557407724654902",
		},
		{
			name: "arcsin(0.5)",
			text: "arcsin(0.5);",
			want: "0.5235987755982989",
		},
		{
			name: "arccos(0.5)",
			text: "arccos(0.5);",
			want: "1.0471975511965976",
		},
		{
			name: "arctan(1.0)",
			text: "arctan(1.0);",
			want: "0.7853981633974483",
		},
		{
			name: "ceiling(1.1)",
			text: "ceiling(1.1);",
			want: "2",
		},
		{
			name: "floor(1.1)",
			text: "floor(1.1);",
			want: "1",
		},
		{
			name: "sqrt(2.0)",
			text: "sqrt(2.0);",
			want: "1.4142135623730951",
		},
		{
			name: "exp(1.0)",
			text: "exp(1.0);",
			want: "2.718281828459045",
		},
		{
			name: "log(2.0)",
			text: "log(2.0);",
			want: "0.6931471805599453",
		},
		{
			name: "mod(angle, int)",
			text: "mod(angle[4](pi), 2);",
			want: "1.1415926535897931",
		},
		{
			name: "mod(int, angle)",
			text: "mod(4, angle[4](pi));",
			want: "0.8584073464102069",
		},
		{
			name: "mod(angle, angle)",
			text: "mod(angle[4](pi), angle[4](pi));",
			want: "0",
		},
		{
			name: "mod(10.0, 3.0)",
			text: "mod(10.0, 3.0);",
			want: "1",
		},
		{
			name: "sin(0)",
			text: "sin(0);",
			want: "0",
		},
		{
			name: "cos(0)",
			text: "cos(0);",
			want: "1",
		},
		{
			name: "tan(0)",
			text: "tan(0);",
			want: "0",
		},
		{
			name: "arcsin(0)",
			text: "arcsin(0);",
			want: "0",
		},
		{
			name: "arccos(1)",
			text: "arccos(1);",
			want: "0",
		},
		{
			name: "arctan(0)",
			text: "arctan(0);",
			want: "0",
		},
		{
			name: "ceiling(1)",
			text: "ceiling(1);",
			want: "1",
		},
		{
			name: "floor(1)",
			text: "floor(1);",
			want: "1",
		},
		{
			name: "sqrt(4)",
			text: "sqrt(4);",
			want: "2",
		},
		{
			name: "exp(0)",
			text: "exp(0);",
			want: "1",
		},
		{
			name: "log(1)",
			text: "log(1);",
			want: "0",
		},
		{
			name: "mod(5,2)",
			text: "mod(5,2);",
			want: "1",
		},
		{
			name: "sqrt(uint(4))",
			text: "sqrt(uint(4));",
			want: "2",
		},
		{
			name: "2**3",
			text: "2**3;",
			want: "8",
		},
		{
			name: "2**0.5",
			text: "2**0.5;",
			want: "1.4142135623730951",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile("float result = " + c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; fmt.Sprint(got) != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_scalarExpression(t *testing.T) {
	cases := []struct {
		name string
		text string
		want any
	}{
		{
			name: "angleComplementOrdering",
			text: `angle a=pi; bool result=(~a)<a;`,
			want: true,
		},
		{
			name: "angleComplementEquality",
			text: `angle a=pi; bool result=(~a)==a;`,
			want: false,
		},
		{
			name: "angleAdditionKeepsEncoding",
			text: `angle a=~angle(pi); angle zero=0.; bool result=bit[64](a+zero)==bit[64](a);`,
			want: true,
		},
		{
			name: "angleSubtractionKeepsEncoding",
			text: `angle a=~angle(pi); angle zero=0.; bool result=bit[64](a-zero)==bit[64](a);`,
			want: true,
		},
		{
			name: "angleNegationKeepsEncoding",
			text: `angle a=~angle(pi); bool result=bit[64](-(-a))==bit[64](a);`,
			want: true,
		},
		{
			name: "angleProductKeepsEncoding",
			text: `angle a=~angle(pi); bool result=bit[64](a*1)==bit[64](a);`,
			want: true,
		},
		{
			name: "unreachableSwitchDoesNotEvaluateSubject",
			text: `int result=1; if(false){switch(1/0){case 1{result=2;}}}`,
			want: int64(1),
		},
		{
			name: "signedDivisionKeepsEncoding",
			text: `angle a=~angle(pi); bool result=bit[64](a/1)==bit[64](a);`,
			want: true,
		},
		{
			name: "unsizedAngleDivisionUsesIntegerArithmetic",
			text: `angle a = pi; angle b = pi/2; float result = (a/b)/3;`,
			want: 0.0,
		},
		{
			name: "unsizedAngleCompoundWraps",
			text: `angle a = pi; a += a; bool result = a == 0.;`,
			want: true,
		},
		{
			name: "scalarBitAngleAfterBitwiseOperations",
			text: `bit a = false; bit b = true; angle[1] result = angle[1](~a & b);`,
			want: math.Pi,
		},
		{
			name: "unsizedAngleWraps",
			text: `angle a = pi; angle b = pi; bool result = (a+b) == 0.;`,
			want: true,
		},
		{
			name: "unsizedAngleProduct",
			text: `angle a = pi; bool result = (a*2) == 0.;`,
			want: true,
		},
		{
			name: "unsizedAngleSubtraction",
			text: `angle a = pi/2; angle b = pi; bool result = (a-b) == 3*pi/2;`,
			want: true,
		},
		{
			name: "unsizedAngleQuotient",
			text: `angle a = 7*pi/8; angle b = pi/4; bool result = (a/b) == 3;`,
			want: true,
		},
		{
			name: "unsizedAngleInFunction",
			text: `def f(angle a) -> angle { return a+a; } bool result = f(pi) == 0.;`,
			want: true,
		},
		{
			name: "scalarBitAngle",
			text: `bit v = true; angle[1] result = angle[1](v);`,
			want: math.Pi,
		},
		{
			name: "scalarBitAngleArgument",
			text: `def f(angle[1] v) -> angle[1] { return v; } bit b = true; angle[1] result = f(b);`,
			want: math.Pi,
		},
		{
			name: "unsizedAngleViaFloat",
			text: `angle a = pi; int result = int(float(a));`,
			want: int64(3),
		},
		{
			name: "numericLogicalNot",
			text: `int a = 2; bool result = !a;`,
			want: false,
		},
		{
			name: "vectorLogicalNot",
			text: `bit[2] b = "00"; bool result = !b;`,
			want: true,
		},
		{
			name: "disjointMutableSlices",
			text: `def f(mutable array[int,1] a, mutable array[int,1] b) { a[0] = 2; b[0] = 3; } array[int,2] v; f(v[0:0],v[1:1]); int result = v[0]+v[1];`,
			want: int64(5),
		},
		{
			name: "nestedLoopShadow",
			text: `int result = 0; for int i in [1:1] { { int i = 3; result += i; } result += i; }`,
			want: int64(4),
		},
		{
			name: "constantSwitchLabel",
			text: `const int n = 2; int result = 0; switch (uint[4](3)) { case n+1 { result = 1; } default { result = 2; } }`,
			want: int64(1),
		},
		{
			name: "floatingExponentPreservesFloatingDivision",
			text: `float result = (2 ** 2.0) / 3;`,
			want: 4.0 / 3.0,
		},
		{
			name: "mixedWidthAngleQuotient",
			text: `angle[3] a = 3*pi/4; angle[4] b = pi/4; uint result = a / b;`,
			want: uint(3),
		},
		{
			name: "castArrayArgument",
			text: `
				def last(readonly array[int,2] a) -> int { return a[1]; }
				array[int,2] v = {3,4};
				int result = last(array[int,2](v));
			`,
			want: int64(4),
		},
		{
			name: "equalBitAndIntegerWidths",
			text: `bit[4] b = "1100"; uint[4] n = uint[4](b); uint result = n;`,
			want: uint(12),
		},
		{
			name: "returnWidthBeforeLocalShadow",
			text: `const uint w = 4; def f() -> uint[w] { const uint w = 1; return uint[4](13); } uint result = f();`,
			want: uint(13),
		},
		{
			name: "widerSignedSum",
			text: `uint[8] a = 2; int[32] b = -1; int result = a + b;`,
			want: int64(1),
		},
		{
			name: "widerSignedComparison",
			text: `uint[8] a = 2; int[32] b = -1; bool result = b < a;`,
			want: true,
		},
		{
			name: "equalWidthsPromoteToUnsigned",
			text: `uint[8] a = 2; int[8] b = -1; bool result = a < b;`,
			want: true,
		},
		{
			name: "unsignedCompoundAssignment",
			text: `uint[4] a = 2; a += -1; uint result = a;`,
			want: uint(1),
		},
		{
			name: "unsignedPowerWithMask",
			text: `uint[32] a = 2; uint[32] b = 3; uint[32] mask = 15; uint result = (a ** b) & mask;`,
			want: uint(8),
		},
		{
			name: "negativeArrayIndex",
			text: `array[int, 3] a = {1, 2, 3}; int result = a[-3] + a[-1];`,
			want: int64(4),
		},
		{
			name: "negativeArrayWrite",
			text: `array[int, 2, 2] a = {{1, 2}, {3, 4}}; a[-1, -2] = 7; int result = a[1, 0];`,
			want: int64(7),
		},
		{
			name: "negativeRangeEndpoints",
			text: `array[int, 3] a = {1, 2, 3}; array[int, 2] b = a[-1:-1:-2]; int result = 10*b[0] + b[1];`,
			want: int64(32),
		},
		{
			name: "compareBitWithSingleBitRegister",
			text: `bit a = 0; bit[1] b = "1"; bool result = a < b;`,
			want: true,
		},
		{
			name: "compareWordSubscriptWithBit",
			text: `uint[2] a = 2; bit b = 0; bool result = a[0] > b;`,
			want: true,
		},
		{
			name: "compareBitRegisters",
			text: `bit[3] a = "011"; bit[3] b = "100"; bool result = a < b && b > a && a <= a && b >= b;`,
			want: true,
		},
		{
			name: "disjointQubitArguments",
			text: `def f(qubit a, qubit b) -> int { return 1; } qubit[2] q; int result = f(q[0], q[1]);`,
			want: int64(1),
		},
		{
			name: "false || false",
			text: "bool result = false || false;",
			want: false,
		},
		{
			name: "true || false",
			text: "bool result = true || false;",
			want: true,
		},
		{
			name: "false || true",
			text: "bool result = false || true;",
			want: true,
		},
		{
			name: "true || true",
			text: "bool result = true || true;",
			want: true,
		},
		{
			name: "false && false",
			text: "bool result = false && false;",
			want: false,
		},
		{
			name: "true && false",
			text: "bool result = true && false;",
			want: false,
		},
		{
			name: "false && true",
			text: "bool result = false && true;",
			want: false,
		},
		{
			name: "true && true",
			text: "bool result = true && true;",
			want: true,
		},
		{
			name: "10 & 12",
			text: "int result = 10 & 12;",
			want: int64(8),
		},
		{
			name: "10 | 12",
			text: "int result = 10 | 12;",
			want: int64(14),
		},
		{
			name: "10 ^ 12",
			text: "int result = 10 ^ 12;",
			want: int64(6),
		},
		{
			name: "11 << 2",
			text: "int result = 11 << 2;",
			want: int64(44),
		},
		{
			name: "11 >> 1",
			text: "int result = 11 >> 1;",
			want: int64(5),
		},
		{
			name: "11 >> 1 << 1",
			text: "int result = uint[8](11) >> 1 << 1;",
			want: int64(10),
		},
		{
			name: "gate parameter through subroutine",
			text: `
				OPENQASM 3.0;
				def rotate(angle[4] phase, qubit q) { U(phase, 0, pi) q; }
				angle[4] phase = angle[4]("1000");
				qubit q;
				reset q;
				rotate(phase, q);
				bit measured = measure q;
				bool result = bool(measured);
			`,
			want: true,
		},
		{
			name: "unary and binary expressions",
			text: `
				OPENQASM 3.0;
				angle[4] a = angle[4]("0100");
				angle[4] b = -a;
				angle[4] c = a + a;
				bool result = (b == 3*pi/2) && (c == pi);
			`,
			want: true,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		if got := result.Variables["result"]; got != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got, c.want)
		}
	}
}

func TestExecute_classicalBitOperators(t *testing.T) {
	cases := []struct {
		name string
		op   string
		a    bool
		b    bool
		want bool
	}{
		{
			name: "false < true",
			op:   "<",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true <= false",
			op:   "<=",
			a:    true,
			b:    false,
			want: false,
		},
		{
			name: "true > true",
			op:   ">",
			a:    true,
			b:    true,
			want: false,
		},
		{
			name: "false >= false",
			op:   ">=",
			a:    false,
			b:    false,
			want: true,
		},
		{
			name: "false & false",
			op:   "&",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false & true",
			op:   "&",
			a:    false,
			b:    true,
			want: false,
		},
		{
			name: "true & false",
			op:   "&",
			a:    true,
			b:    false,
			want: false,
		},
		{
			name: "true & true",
			op:   "&",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "false | false",
			op:   "|",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false | true",
			op:   "|",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true | false",
			op:   "|",
			a:    true,
			b:    false,
			want: true,
		},
		{
			name: "true | true",
			op:   "|",
			a:    true,
			b:    true,
			want: true,
		},
		{
			name: "false ^ false",
			op:   "^",
			a:    false,
			b:    false,
			want: false,
		},
		{
			name: "false ^ true",
			op:   "^",
			a:    false,
			b:    true,
			want: true,
		},
		{
			name: "true ^ false",
			op:   "^",
			a:    true,
			b:    false,
			want: true,
		},
		{
			name: "true ^ true",
			op:   "^",
			a:    true,
			b:    true,
			want: false,
		},
	}

	for _, c := range cases {
		texts := []string{
			fmt.Sprintf(`bit a = %t; bit b = %t; bit s = a %s b; bool result = s;`, c.a, c.b, c.op),
			fmt.Sprintf(`bit[2] m; m[0] = %t; m[1] = %t; bit s = m[0] %s m[1]; bool result = s;`, c.a, c.b, c.op),
		}

		for _, text := range texts {
			circuit, err := compiler.Compile(text)
			if err != nil {
				t.Errorf("%s: compile: %v", c.name, err)
				continue
			}

			result, err := executor.Execute(circuit)
			if err != nil {
				t.Errorf("%s: execute: %v", c.name, err)
				continue
			}

			if got := result.Variables["result"]; got != c.want {
				t.Errorf("%s: %s: got=%v (%T), want=%v", c.name, text, got, got, c.want)
			}
		}
	}
}

func TestExecute_bitwiseExpressions(t *testing.T) {
	cases := []struct {
		name string
		text string
		typ  ir.Type
		want any
	}{
		{
			name: "issue 52",
			text: `OPENQASM 3.0; bit[2] m; bit s; m[0] = 1; m[1] = 0; s = m[0] ^ m[1]; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "assign one to bit",
			text: `bit s; s = 1; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "assign zero to bit",
			text: `bit s = true; s = 0; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "clear indexed bit",
			text: `bit[2] m = "11"; m[0] = 0; m[0];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "syndrome",
			text: `bit[7] m = "1010101"; bit s = m[0] ^ m[2] ^ m[4] ^ m[6]; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "syndrome odd parity",
			text: `bit[7] m = "1010100"; bit s = m[0] ^ m[2] ^ m[4] ^ m[6]; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit not true",
			text: `bit a = true; bit s = ~a; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "bit not false",
			text: `bit a = false; bit s = ~a; s;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "indexed not",
			text: `bit[2] m = "10"; ~m[1];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit left shift zero",
			text: `bit a = true; a << 0;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit left shift",
			text: `bit a = true; a << 1;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "bit right shift zero",
			text: `bit a = true; a >> 0;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "bit right shift",
			text: `bit a = true; a >> 1;`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "register and",
			text: `bit[4] a = "1010"; bit[4] b = "1100"; bit[4] c = a & b; c;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				true,
				false,
				false,
				false,
			},
		},
		{
			name: "register or",
			text: `"1010" | "1100";`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				true,
				true,
				true,
				false,
			},
		},
		{
			name: "register xor",
			text: `"1010" ^ "1100";`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				true,
				true,
				false,
			},
		},
		{
			name: "register not",
			text: `~"1010";`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				true,
				false,
				true,
			},
		},
		{
			name: "register left shift",
			text: `"10001111" << 1;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(8),
				},
			},
			want: []bool{
				false,
				false,
				false,
				true,
				true,
				true,
				true,
				false,
			},
		},
		{
			name: "register right shift",
			text: `"10001111" >> 2;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(8),
				},
			},
			want: []bool{
				false,
				false,
				true,
				false,
				false,
				false,
				true,
				true,
			},
		},
		{
			name: "register shift zero",
			text: `"1010" << 0;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				true,
				false,
				true,
				false,
			},
		},
		{
			name: "register shift width",
			text: `"1010" << 4;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				false,
				false,
				false,
			},
		},
		{
			name: "register shift beyond width",
			text: `"1010" >> 9223372036854775807;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				false,
				false,
				false,
			},
		},
		{
			name: "register chained shift",
			text: `"1001" << 1 >> 1;`,
			typ: ir.Type{
				Kind: "bit",
				Size: &ir.Literal{
					Value: int64(4),
				},
			},
			want: []bool{
				false,
				false,
				false,
				true,
			},
		},
		{
			name: "precedence",
			text: `bit[3] m = "101"; m[0] | m[1] ^ m[2] & ~m[0];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
		{
			name: "cast integer and",
			text: `int[64](10) & 12;`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(8),
		},
		{
			name: "cast integer or",
			text: `10 | int[64](12);`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(14),
		},
		{
			name: "cast integer xor",
			text: `int[64](10) ^ int[64](12);`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(6),
		},
		{
			name: "unsigned and",
			text: `uint[64](10) & uint[64](12);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(8),
		},
		{
			name: "unsigned or",
			text: `uint[64](10) | uint[64](12);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(14),
		},
		{
			name: "unsigned xor",
			text: `uint[64](10) ^ uint[64](12);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(6),
		},
		{
			name: "unsigned not",
			text: `~uint[64](5);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: ^uint(5),
		},
		{
			name: "cast integer shift",
			text: `int[64](11) << 2;`,
			typ: ir.Type{
				Kind: "int",
			},
			want: int64(44),
		},
		{
			name: "unsigned shift",
			text: `uint[64](11) >> uint[64](1);`,
			typ: ir.Type{
				Kind: "uint",
			},
			want: uint(5),
		},
		{
			name: "bit logical and",
			text: `bit[2] m = "10"; m[0] && m[1];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: false,
		},
		{
			name: "bit logical or",
			text: `bit[2] m = "10"; m[0] || m[1];`,
			typ: ir.Type{
				Kind: "bool",
			},
			want: true,
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		// Bind the final expression to a typed variable so its value is observable.
		if len(circuit.Ops) == 0 {
			t.Errorf("%s: missing expression", c.name)
			continue
		}

		last := len(circuit.Ops) - 1
		expr, ok := circuit.Ops[last].(*ir.ExpressionStatement)
		if !ok {
			t.Errorf("%s: expected final expression, got %T", c.name, circuit.Ops[last])
			continue
		}

		circuit.Ops[last] = &ir.Declaration{
			Name:  "__test_expression_result",
			Type:  c.typ,
			Value: expr.Expression,
		}

		result, err := executor.Execute(circuit)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		got := result.Variables["__test_expression_result"]
		if c.typ.Kind == "bit" {
			got = result.Clbits["__test_expression_result"]
		}

		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got=%v (%T), want=%v (%T)", c.name, got, got, c.want, c.want)
		}
	}
}

func TestExecute_nopAndUnaryPlus(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		want    []float64
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			want: []float64{0, 0, 0, 0, 0, 0, 1, 0},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
        include "stdgates.inc";
        gate flip(a) q { nop; nop q, q; rx(+a) q; }
        qubit[+2] q;
        let a = q[0:1];
        nop; nop a, q[0]; nop $7, $7;
        x q[0]; ctrl @ flip(+pi) q[0], q[1];
        nop q, $7;
    `)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		input, err := c.prepare(circuit)
		if err != nil {
			t.Errorf("%s: prepare: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(input)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		probabilities := result.Q.Probability()
		if len(probabilities) != len(c.want) {
			t.Errorf("%s: probabilities=%v, want=%v", c.name, probabilities, c.want)
			continue
		}

		for i, probability := range probabilities {
			if math.Abs(probability-c.want[i]) > 1e-12 {
				t.Errorf("%s: probability[%d]=%v, want=%v", c.name, i, probability, c.want[i])
			}
		}
	}
}

func TestExecute_unaryPlusValues(t *testing.T) {
	type want struct {
		Variables map[string]any
		Bits      []bool
	}

	cases := []struct {
		name    string
		prepare func(*ir.Circuit) (*ir.Circuit, error)
		want    want
	}{
		{
			name: "structured",
			prepare: func(circuit *ir.Circuit) (*ir.Circuit, error) {
				return circuit, nil
			},
			want: want{
				Variables: map[string]any{
					"calls": int64(1),
					"n":     int64(-3),
					"u":     uint(5),
					"f":     -1.5,
				},
				Bits: []bool{true, false, false, false},
			},
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(`
        array[int, 1] counter = {0};
        def next(mutable array[int, 1] a) -> int { a[0] += 1; return -3; }
        int n = +next(counter);
        int calls = counter[0];
        uint[8] u = +uint[8](5);
        float f = +(-1.5);
        const angle[4] a = pi;
        bit[4] b = bit[4](+a);
        qubit[+uint[4](bit[4](+a))] q;
    `)
		if err != nil {
			t.Errorf("%s: compile: %v", c.name, err)
			continue
		}

		input, err := c.prepare(circuit)
		if err != nil {
			t.Errorf("%s: prepare: %v", c.name, err)
			continue
		}

		result, err := executor.Execute(input)
		if err != nil {
			t.Errorf("%s: execute: %v", c.name, err)
			continue
		}

		for name, expected := range c.want.Variables {
			if !reflect.DeepEqual(result.Variables[name], expected) {
				t.Errorf("%s: %s=%v, want=%v", c.name, name, result.Variables[name], expected)
			}
		}

		if !reflect.DeepEqual(result.Clbits["b"], c.want.Bits) {
			t.Errorf("%s: bits=%v, want=%v", c.name, result.Clbits["b"], c.want.Bits)
		}
	}
}
