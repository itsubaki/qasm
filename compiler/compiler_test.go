package compiler_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/qasm/ir"
)

func ExampleCompile() {
	circuit, err := compiler.Compile(`qubit q; bit m = measure q; if (m) { reset q; }`)
	if err != nil {
		fmt.Println(err)
		return
	}

	for _, op := range circuit.Ops {
		fmt.Printf("%T\n", op)
	}

	// Output:
	// *ir.Declaration
	// *ir.Declaration
	// *ir.If
}

func TestCompile(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		want  *ir.Circuit
		check func(*testing.T, *ir.Circuit)
	}{
		{
			name: "feedback",
			text: `
				OPENQASM 3.0;
				qubit q;
				bit m = measure q;
				if (m) { U(pi, 0, pi) q; } else { reset q; }
				while (m) {
					m = measure q;
					if (!m) { break; }
					continue;
				}
				end;
			`,
			want: &ir.Circuit{
				Version: "3.0",
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "q",
						Type: ir.Type{
							Kind: "qubit",
						},
					},
					&ir.Declaration{
						Name: "m",
						Type: ir.Type{
							Kind: "bit",
						},
						Value: &ir.MeasureExpr{
							Operand: &ir.Identifier{
								Name: "q",
							},
						},
					},
					&ir.If{
						Condition: &ir.Identifier{
							Name: "m",
						},
						Then: []ir.Op{
							&ir.GateCall{
								Name: "U",
								Params: []ir.Expr{
									&ir.Identifier{
										Name: "pi",
									},
									&ir.Literal{
										Value: int64(0),
									},
									&ir.Identifier{
										Name: "pi",
									},
								},
								Operands: []ir.Expr{
									&ir.Identifier{
										Name: "q",
									},
								},
							},
						},
						Else: []ir.Op{
							&ir.Reset{
								Operand: &ir.Identifier{
									Name: "q",
								},
							},
						},
					},
					&ir.While{
						Condition: &ir.Identifier{
							Name: "m",
						},
						Body: []ir.Op{
							&ir.Assignment{
								Target: &ir.Identifier{
									Name: "m",
								},
								Operator: "=",
								Value: &ir.MeasureExpr{
									Operand: &ir.Identifier{
										Name: "q",
									},
								},
							},
							&ir.If{
								Condition: &ir.UnaryExpr{
									Operator: "!",
									Value: &ir.Identifier{
										Name: "m",
									},
								},
								Then: []ir.Op{
									&ir.Break{},
								},
							},
							&ir.Continue{},
						},
					},
					&ir.End{},
				},
			},
		},
		{
			name: "gate modifiers",
			text: `
				gate g(theta) a, b {
					U(theta, 0, pi) a;
					ctrl @ U(pi, 0, pi) a, b;
					gphase(-theta/2);
					barrier a, b;
				}
				qubit[3] q;
				pow(0.5) @ ctrl @ inv @ g(pi/2) q[0], q[1], q[2];
				pow(2) @ negctrl @ U(pi, 0, pi) q[0], q[1];
			`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				definition := circuit.Ops[0].(*ir.GateDefinition)
				if definition.Name != "g" || len(definition.Body) != 4 || !reflect.DeepEqual(definition.Qubits, []string{"a", "b"}) {
					t.Fatalf("unexpected gate definition: %#v", definition)
				}

				if got := definition.Body[0].(*ir.GateCall).Params[0]; !reflect.DeepEqual(got, &ir.Identifier{
					Name: "theta",
				}) {
					t.Errorf("resolved gate parameter prematurely: %#v", got)
				}

				call := circuit.Ops[2].(*ir.GateCall)
				if want := []ir.GateModifier{
					{
						Kind: ir.Pow,
						Argument: &ir.Literal{
							Value: 0.5,
						},
					},
					{
						Kind: ir.Ctrl,
						Argument: &ir.Literal{
							Value: int64(1),
						},
					},
					{
						Kind: ir.Inv,
					},
				}; !reflect.DeepEqual(call.Modifiers, want) {
					t.Errorf("modifiers=%#v, want=%#v", call.Modifiers, want)
				}

				if len(call.Operands) != 3 || call.Operands[2].(*ir.IndexExpr).Indices[0].(*ir.Literal).Value != int64(2) {
					t.Errorf("unexpected operands: %#v", call.Operands)
				}

				if negative := circuit.Ops[3].(*ir.GateCall); negative.Modifiers[0].Kind != ir.Pow || negative.Modifiers[1].Kind != ir.NegCtrl {
					t.Errorf("changed modifier order: %#v", negative.Modifiers)
				}
			},
		},
		{
			name: "preserves expressions and loops",
			text: `
				input uint n;
				qubit[1<<40] q;
				float theta = pi/4 * sqrt(float(n));
				for int i in [n:-1:0] {
					pow(theta) @ U(theta, 0, 0) q[i];
				}
				while (true) { continue; }
			`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				if len(circuit.Qubits) != 0 || len(circuit.Ops) != 5 {
					t.Fatalf("program was allocated or unrolled: %#v", circuit)
				}

				if circuit.Ops[1].(*ir.Declaration).Type.Size.(*ir.BinaryExpr).Operator != "<<" {
					t.Error("register size was evaluated")
				}

				loop := circuit.Ops[3].(*ir.For)
				if loop.Variable != "i" || len(loop.Body) != 1 {
					t.Fatalf("unexpected loop: %#v", loop)
				}

				if bounds := loop.Iterable.(*ir.RangeExpr); bounds.Start.(*ir.Identifier).Name != "n" || bounds.Step.(*ir.UnaryExpr).Operator != "-" {
					t.Errorf("changed range: %#v", bounds)
				}

				if gate := loop.Body[0].(*ir.GateCall); gate.Modifiers[0].Argument.(*ir.Identifier).Name != "theta" || gate.Operands[0].(*ir.IndexExpr).Indices[0].(*ir.Identifier).Name != "i" {
					t.Errorf("lost runtime expressions: %#v", gate)
				}
			},
		},
		{
			name: "functions and scope",
			text: `
				def readBit(qubit q) -> bit { return measure q; }
				def first(qubit[2] q) -> bit { return readBit(q[0]); }
				qubit[2] q;
				bit b = first(q);
				{ int n = 2; for int i in {0, 1} { reset q[i]; } }
			`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				first := circuit.Ops[1].(*ir.FunctionDefinition)
				if first.ReturnType.Kind != "bit" || first.Params[0].Type.Kind != "qubit" {
					t.Errorf("unexpected signature: %#v", first)
				}

				if first.Body[0].(*ir.Return).Value.(*ir.CallExpr).Name != "readBit" {
					t.Error("function call was expanded")
				}

				if _, ok := circuit.Ops[0].(*ir.FunctionDefinition).Body[0].(*ir.Return).Value.(*ir.MeasureExpr); !ok {
					t.Error("lost measurement return")
				}

				if _, ok := circuit.Ops[4].(*ir.Block); !ok {
					t.Error("lost lexical block")
				}
			},
		},
		{
			name: "recursive function",
			text: `def f(int n) -> int { return f(n); }`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				function := circuit.Ops[0].(*ir.FunctionDefinition)
				if call := function.Body[0].(*ir.Return).Value.(*ir.CallExpr); call.Name != "f" || len(call.Args) != 1 {
					t.Errorf("lost recursive call: %#v", call)
				}
			},
		},
		{
			name: "arrays, aliases and switch",
			text: `
				OPENQASM 3.1;
				qubit[4] q;
				let a = q[0:1] ++ q[{3, 2}];
				bit[2] m;
				measure q[0:1] -> m;
				array[int[32], 2, 2] data = {{1, 2}, {3, 4}};
				uint[8] x = 0b10 + 0o2 + 0x2;
				x <<= 1;
				switch (uint[2](m)) {
					case 0, 1 { barrier a; }
					default { reset q[0]; }
				}
			`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				if circuit.Version != "3.1" {
					t.Errorf("version=%q, want=3.1", circuit.Version)
				}

				if alias := circuit.Ops[1].(*ir.Alias); len(alias.Value.(*ir.ConcatExpr).Values) != 2 {
					t.Errorf("lost alias operands: %#v", alias)
				}

				if measurement := circuit.Ops[3].(*ir.Assignment); measurement.Target.(*ir.Identifier).Name != "m" || measurement.Value.(*ir.MeasureExpr).Operand.(*ir.IndexExpr).Indices[0].(*ir.RangeExpr).Stop.(*ir.Literal).Value != int64(1) {
					t.Errorf("lost measurement operands: %#v", measurement)
				}

				if array := circuit.Ops[4].(*ir.Declaration); array.Type.Element.Kind != "int" || len(array.Type.Dimensions) != 2 || len(array.Value.(*ir.ArrayExpr).Values) != 2 {
					t.Errorf("lost array structure: %#v", array)
				}

				if circuit.Ops[6].(*ir.Assignment).Operator != "<<=" {
					t.Error("lost assignment operator")
				}

				if switchOp := circuit.Ops[7].(*ir.Switch); len(switchOp.Cases) != 2 || len(switchOp.Cases[0].Values) != 2 || !switchOp.Cases[1].Default {
					t.Errorf("unexpected switch: %#v", switchOp)
				}
			},
		},
		{
			name: "types and expressions",
			text: `
				OPENQASM 3.1;
				output bit out;
				duration dt = 10ns;
				stretch st;
				complex[float[64]] z = 2im;
				def f(readonly array[int[32], #dim=2] a, mutable array[float, 2] b) -> int {
					b[0] = float(a[0, 1]);
					return ((~a[0, 0] & 3) ^ 2 | 1) >> 1;
				}
				array[int, 2, 2] a = {{1, 2}, {3, 4}};
				array[float, 2] b = {0.0, 0.0};
				int n = f(a, b);
				bool condition = n >= 1 && n <= 8 || n != 0;
				qubit[4] q;
				let reversed = q[3:-1:0];
				measure q[0] -> out;
				U(pi, 0, pi) $0;
			`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				if !circuit.Ops[0].(*ir.Declaration).Output {
					t.Error("lost output declaration")
				}

				if circuit.Ops[1].(*ir.Declaration).Value.(*ir.Literal).Kind != "duration" || circuit.Ops[3].(*ir.Declaration).Value.(*ir.Literal).Kind != "imaginary" {
					t.Error("lost literal kind")
				}

				if function := circuit.Ops[4].(*ir.FunctionDefinition); !function.Params[0].Type.ReadOnly || function.Params[0].Type.Rank.(*ir.Literal).Value != int64(2) || len(function.Params[1].Type.Dimensions) != 1 {
					t.Errorf("lost array parameter types: %#v", function.Params)
				}

				if call := circuit.Ops[len(circuit.Ops)-1].(*ir.GateCall); call.Operands[0].(*ir.HardwareQubit).Index != 0 {
					t.Error("lost hardware operand")
				}
			},
		},
		{
			name: "recursive function and gate loop",
			text: `
				def factorial(int n) -> int {
					if (n == 0) { return 1; }
					return n * factorial(n - 1);
				}
				gate repeat(theta) a {
					for int i in [0:2] { U(theta * i, 0, 0) a; }
				}
				int n = factorial(10);
				qubit q;
				repeat(pi) q;
				end;
				int after = 1;
			`,
			check: func(t *testing.T, circuit *ir.Circuit) {
				if _, ok := circuit.Ops[1].(*ir.GateDefinition).Body[0].(*ir.For); !ok {
					t.Error("gate loop was expanded")
				}

				if _, ok := circuit.Ops[len(circuit.Ops)-1].(*ir.Declaration); !ok {
					t.Error("compiler executed end")
				}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			circuit, err := compiler.Compile(c.text)
			if err != nil {
				t.Fatalf("compiler.Compile: %v", err)
			}

			if c.want != nil && !ir.Equal(circuit, c.want) {
				t.Errorf("got=%#v, want=%#v", circuit, c.want)
			}

			if c.check != nil {
				c.check(t, circuit)
			}
		})
	}
}

func TestCompile_unsupported(t *testing.T) {
	type want struct {
		Err     error
		Message string
	}

	cases := []struct {
		name string
		text string
		want want
	}{
		{
			name: "version",
			text: `OPENQASM 2.0;`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "future minor version",
			text: `OPENQASM 3.2;`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "future major version",
			text: `OPENQASM 4.0;`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "pragma",
			text: `pragma custom`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "box",
			text: `box {}`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "annotation",
			text: "@custom\nqubit q;",
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "OpenQASM 3.1 delay",
			text: `OPENQASM 3.1; delay[10ns] $0;`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "OpenQASM 3.1 extern",
			text: `OPENQASM 3.1; extern f(int) -> int;`,
			want: want{
				Err: compiler.ErrNotSupported,
			},
		},
		{
			name: "defcal declaration",
			text: `qubit q; bit b = capture q;`,
			want: want{
				Err:     compiler.ErrNotSupported,
				Message: `defcal call "capture"`,
			},
		},
		{
			name: "defcal assignment",
			text: `qubit q; bit b; b = capture(1) q;`,
			want: want{
				Err:     compiler.ErrNotSupported,
				Message: `defcal call "capture"`,
			},
		},
		{
			name: "defcal compoundAssignment",
			text: `qubit q; bit b; b ^= capture q;`,
			want: want{
				Err:     compiler.ErrNotSupported,
				Message: `defcal call "capture"`,
			},
		},
		{
			name: "defcal arrowAssignment",
			text: `qubit q; bit b; capture q -> b;`,
			want: want{
				Err:     compiler.ErrNotSupported,
				Message: `defcal call "capture"`,
			},
		},
		{
			name: "defcal constant",
			text: `qubit q; const bit b = capture q;`,
			want: want{
				Err:     compiler.ErrNotSupported,
				Message: `defcal call "capture"`,
			},
		},
		{
			name: "defcal return",
			text: `def f(qubit q) -> bit { return capture q; }`,
			want: want{
				Err:     compiler.ErrNotSupported,
				Message: `defcal call "capture"`,
			},
		},
	}

	for _, c := range cases {
		_, err := compiler.Compile(c.text)
		if !errors.Is(err, c.want.Err) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want.Err)
			continue
		}

		if c.want.Message != "" && !strings.Contains(err.Error(), c.want.Message) {
			t.Errorf("%s: got=%v, want message=%q", c.name, err, c.want.Message)
		}
	}
}

func TestCompile_invalid(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "sizeofMissingArray",
			text: `sizeof();`,
			want: "one or two arguments",
		},
		{
			name: "sizeofExtraAxis",
			text: `array[int,1] a; sizeof(a,0,1);`,
			want: "one or two arguments",
		},
		{
			name: "rotationMissingDistance",
			text: `rotl("10");`,
			want: "expects 2 arguments",
		},
		{
			name: "emptySwitch",
			text: `switch (1) {}`,
			want: "at least one case",
		},
		{
			name: "defaultOnlySwitch",
			text: `switch (1) { default {} }`,
			want: "at least one case",
		},
		{
			name: "unreachableDefaultOnly",
			text: `while(false){switch(1){default {}}}`,
			want: "at least one case",
		},
		{
			name: "defaultFirst",
			text: `switch(1){default{} case 1{}}`,
			want: "default must be last",
		},
		{
			name: "defaultInMiddle",
			text: `switch(1){case 0{} default{} case 1{}}`,
			want: "default must be last",
		},
		{
			name: "duplicateDefault",
			text: `switch(1){case 0{} default{} default{}}`,
			want: "invalid switch case",
		},
		{
			name: "localInput",
			text: `if(true){input int n;}`,
			want: "require global scope",
		},
		{
			name: "functionOutput",
			text: `def f(){output int n; n=1;}`,
			want: "require global scope",
		},
		{
			name: "indexedGateOperand",
			text: `gate g a { U(0, 0, 0) a[0]; }`,
			want: "cannot index gate operand",
		},
		{
			name: "indexedGateOperandInCall",
			text: `def f(qubit q) -> float { return 0; } gate g a { U(f(a[0]), 0, 0) a; }`,
			want: "cannot index gate operand",
		},
		{
			name: "indexedGateOperandInLoop",
			text: `gate g a { for int i in [0:1] { U((a)[i], 0, 0) a; } }`,
			want: "cannot index gate operand",
		},
		{
			name: "physicalQubitInGate",
			text: `reset $0; gate g a { U(pi, 0, pi) $0; } g $1;`,
			want: "physical qubit",
		},
		{
			name: "aliasPhysicalQubit",
			text: `let a = $0;`,
			want: "alias must refer",
		},
		{
			name: "aliasIncludesPhysicalQubit",
			text: `qubit q; let a = q ++ $1;`,
			want: "alias must refer",
		},
		{
			name: "callBeforeDefinition",
			text: `f(); def f() {}`,
			want: "undefined function",
		},
		{
			name: "forwardReference",
			text: `def f() -> int { return g(); } def g() -> int { return 1; }`,
			want: "undefined function",
		},
		{
			name: "mutualRecursion",
			text: `def f() { g(); } def g() { f(); }`,
			want: "undefined function",
		},
		{
			name: "missingBracket",
			text: `qubit[ q;`,
			want: "mismatched",
		},
		{
			name: "redeclareLoopVariableInEmptyLoop",
			text: `for int i in [2:1] { int i = 3; }`,
			want: "redeclared",
		},
		{
			name: "duplicateQubit",
			text: `qubit q; qubit q;`,
			want: "redeclared",
		},
		{
			name: "undefinedGate",
			text: `qubit q; missing q;`,
			want: "undefined gate",
		},
		{
			name: "undefinedAngle",
			text: `qubit q; U(pi, missing, 0) q;`,
			want: "undefined value",
		},
		{
			name: "tooFewParameters",
			text: `qubit q; U(pi, 0) q;`,
			want: "expects 3 parameters",
		},
		{
			name: "tooManyOperands",
			text: `qubit[2] q; U(pi, 0, 0) q[0], q[1];`,
			want: "expects 1 operands",
		},
		{
			name: "zeroControls",
			text: `qubit[2] q; ctrl(0) @ U(pi, 0, 0) q[0], q[1];`,
			want: "invalid control count",
		},
		{
			name: "classicalOperand",
			text: `bit b; U(pi, 0, 0) b;`,
			want: "quantum operand",
		},
		{
			name: "classicalAlias",
			text: `bit b; let a = b;`,
			want: "alias must refer to quantum",
		},
		{
			name: "constantAssignment",
			text: `const int n = 1; n = 2;`,
			want: "cannot assign",
		},
		{
			name: "breakOutsideLoop",
			text: `break;`,
			want: "break outside",
		},
		{
			name: "continueOutsideLoop",
			text: `continue;`,
			want: "continue outside",
		},
		{
			name: "returnOutsideFunction",
			text: `return 1;`,
			want: "return outside",
		},
		{
			name: "duplicateGateOperand",
			text: `gate g a, a { }`,
			want: "redeclared",
		},
		{
			name: "captureQubitInGateParameter",
			text: `qubit aux; def f() -> float { U(pi,0,pi) aux; return 0; } gate g a { U(f(),0,0) a; }`,
			want: "undefined quantum operand",
		},
		{
			name: "captureMutable",
			text: `int n; def f() -> int { return n; }`,
			want: "undefined value",
		},
		{
			name: "localArray",
			text: `def f() { array[int, 2] a; }`,
			want: "global scope",
		},
		{
			name: "localQreg",
			text: `def f() { qreg q[2]; }`,
			want: "global scope",
		},
		{
			name: "localQubit",
			text: `{ qubit q; }`,
			want: "global scope",
		},
		{
			name: "localGate",
			text: `{ gate g a {} }`,
			want: "global scope",
		},
		{
			name: "localDef",
			text: `if (true) def f() {}`,
			want: "global scope",
		},
		{
			name: "resetInGate",
			text: `gate g a { reset a; }`,
			want: "non-unitary",
		},
		{
			name: "breakInFunction",
			text: `def f(qubit a) { break; }`,
			want: "break outside",
		},
		{
			name: "duplicateFunction",
			text: `def f() {} def f() {}`,
			want: "redeclared",
		},
		{
			name: "missingArgument",
			text: `def f(qubit a) {} f();`,
			want: "expects 1 arguments",
		},
		{
			name: "loopIndexOutOfScope",
			text: `qubit q; for int i in [0:2] { U(pi, 0, 0) q; } U(i, 0, 0) q;`,
			want: "undefined value",
		},
		{
			name: "blockVariableOutOfScope",
			text: `{ int n = 1; } qubit[n] q;`,
			want: "undefined value",
		},
		{
			name: "nop undefined",
			text: `nop missing;`,
			want: "undefined quantum operand",
		},
		{
			name: "nop bit",
			text: `bit b; nop b;`,
			want: "undefined quantum operand",
		},
		{
			name: "nop integer",
			text: `int n; nop n;`,
			want: "undefined quantum operand",
		},
		{
			name: "nop outOfScope",
			text: `qubit a; { let q = a; } nop q;`,
			want: "undefined quantum operand",
		},
		{
			name: "duplicateConstant",
			text: "const int a = 42; const int a = 43;",
			want: "redeclared",
		},
		{
			name: "sliceAliasShadowsRegister",
			text: "qubit[5] q; let q = q[1:4];",
			want: "redeclared",
		},
		{
			name: "scalarAliasShadowsQubit",
			text: "qubit q; let q = q;",
			want: "redeclared",
		},
		{
			name: "duplicateGate",
			text: `
				gate u q { }
				gate u q { }
			`,
			want: "redeclared",
		},
		{
			name: "unknownGate",
			text: `qubit[2] q; myg(pi, 0, pi) q;`,
			want: "undefined gate",
		},
		{
			name: "undefinedGateParameter",
			text: `
				gate u(p0, p1, p2) q { U(p0, p1, p2) q; }
				qubit q;
				u(a, 0, pi) q;
			`,
			want: "undefined value",
		},
		{
			name: "classicalGateArgument",
			text: `
				gate myg q { }
				int a = 1;
				myg a;
			`,
			want: "undefined quantum operand",
		},
		{
			name: "unknownNestedGate",
			text: `
				gate myg q { myx q; }
				qubit q;
				myg q;
			`,
			want: "undefined gate",
		},
		{
			name: "unknownGateAfterBarrier",
			text: `gate g a { barrier a; missing a; } qubit q; g q;`,
			want: "undefined gate",
		},
		{
			name: "unknownFunction",
			text: `
				qubit q;
				xm(q);
			`,
			want: "undefined function",
		},
		{
			name: "duplicateFunctionWithReturnType",
			text: "def f(qubit q) -> bit { return 1; } def f(qubit q) -> bit { return 0; }",
			want: "redeclared",
		},
		{
			name: "undefinedReturn",
			text: `def f() -> int { return missing; } int result = f();`,
			want: "undefined value",
		},
		{
			name: "missing & true",
			text: `missing & true;`,
			want: "undefined value",
		},
		{
			name: "true | missing",
			text: `true | missing;`,
			want: "undefined value",
		},
		{
			name: "true ^ missing",
			text: `true ^ missing;`,
			want: "undefined value",
		},
		{
			name: "true << missing",
			text: `true << missing;`,
			want: "undefined value",
		},
		{
			name: "customGateArity",
			text: `gate u(p0, p1, p2) q { U(p0, p1, p2) q; } qubit q; u(0, pi) q;`,
			want: "expects 3 parameters",
		},
	}

	for _, c := range cases {
		circuit, err := compiler.Compile(c.text)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Compile(%q) error=%v, want containing %q", c.name, c.text, err, c.want)
		}

		if circuit != nil {
			t.Errorf("%s: returned partial circuit: %s", c.name, c.text)
		}
	}
}

func TestCompileFile(t *testing.T) {
	type want struct {
		Ops     int
		Version string
	}

	cases := []struct {
		name string
		path string
		want want
	}{
		{
			name: "source relative",
			path: "main.qasm",
			want: want{
				Ops:     4,
				Version: "3",
			},
		},
		{
			name: "OpenQASM 3.1",
			path: "main31.qasm",
			want: want{
				Ops:     4,
				Version: "3.1",
			},
		},
		{
			name: "absolute include",
			path: "absolute.qasm",
			want: want{
				Ops: 3,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			files := []struct {
				name string
				text string
			}{
				{
					name: "main.qasm",
					text: `OPENQASM 3; include "lib/gates.inc"; qubit q; h q;`,
				},
				{
					name: "main31.qasm",
					text: `OPENQASM 3.1; include "lib/gates.inc"; qubit q; h q;`,
				},
				{
					name: "lib/gates.inc",
					text: `include "base.inc"; gate h q { U(pi/2, 0, pi) q; gphase(-pi/4); }`,
				},
				{
					name: "lib/base.inc",
					text: `gate x q { U(pi, 0, pi) q; gphase(-pi/2); }`,
				},
				{
					name: "absolute.qasm",
					text: fmt.Sprintf(`include %q; qubit q; x q;`, filepath.Join(dir, "lib", "base.inc")),
				},
			}

			if err := os.Mkdir(filepath.Join(dir, "lib"), 0700); err != nil {
				t.Fatalf("os.Mkdir: %v", err)
			}

			for _, file := range files {
				if err := os.WriteFile(filepath.Join(dir, file.name), []byte(file.text), 0600); err != nil {
					t.Fatalf("os.WriteFile: %v", err)
				}
			}

			circuit, err := compiler.CompileFile(filepath.Join(dir, c.path))
			if err != nil {
				t.Fatalf("compiler.CompileFile: %v", err)
			}

			if got := len(circuit.Ops); got != c.want.Ops {
				t.Errorf("got=%d operations, want=%d", got, c.want.Ops)
			}

			if circuit.Version != c.want.Version {
				t.Errorf("version=%q, want=%q", circuit.Version, c.want.Version)
			}
		})
	}
}

func TestCompileFile_includeError(t *testing.T) {
	cases := []struct {
		name        string
		text        string
		options     []compiler.Option
		wantErr     error
		wantMessage string
	}{
		{
			name:        "cycle",
			text:        `include "cycle.qasm";`,
			wantMessage: "cyclic include",
		},
		{
			name:        "missing",
			text:        `include "missing.inc";`,
			wantMessage: "include",
		},
		{
			name:        "version",
			text:        `include "version.inc";`,
			wantMessage: "version declaration",
		},
		{
			name:    "disabled",
			text:    `include "private.inc";`,
			options: []compiler.Option{compiler.WithFileIncludes(false)},
			wantErr: compiler.ErrIncludeNotAllowed,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(
				filepath.Join(dir, "version.inc"),
				[]byte("OPENQASM 3;"),
				0600,
			); err != nil {
				t.Fatalf("os.WriteFile: %v", err)
			}

			if err := os.WriteFile(filepath.Join(dir, "private.inc"), []byte(`gate private q {}`), 0600); err != nil {
				t.Fatalf("os.WriteFile: %v", err)
			}

			path := filepath.Join(dir, c.name+".qasm")
			if err := os.WriteFile(path, []byte(c.text), 0600); err != nil {
				t.Fatalf("os.WriteFile: %v", err)
			}

			circuit, err := compiler.CompileFile(path, c.options...)
			if circuit != nil {
				t.Error("returned partial circuit")
			}
			if c.wantErr != nil {
				if !errors.Is(err, c.wantErr) {
					t.Errorf("got=%v, want=%v", err, c.wantErr)
				}
			} else if err == nil || !strings.Contains(err.Error(), c.wantMessage) {
				t.Errorf("got=%v, want=%v", err, c.wantMessage)
			}
		})
	}
}

func TestCompileFile_withFileIncludes(t *testing.T) {
	cases := []struct {
		name    string
		path    string
		options []compiler.Option
	}{
		{
			name: "built-in standard library overrides source relative file",
			path: "builtin.qasm",
			options: []compiler.Option{
				compiler.WithFileIncludes(false),
			},
		},
		{
			name: "file includes enabled by default",
			path: "file.qasm",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := []struct {
				name string
				text string
			}{
				{
					name: "stdgates.inc",
					text: `include "private.inc";`,
				},
				{
					name: "private.inc",
					text: `gate private q {}`,
				},
				{
					name: "builtin.qasm",
					text: `include "stdgates.inc"; qubit q; h q;`,
				},
				{
					name: "file.qasm",
					text: `include "private.inc"; qubit q; private q;`,
				},
			}

			dir := t.TempDir()
			for _, file := range files {
				if err := os.WriteFile(filepath.Join(dir, file.name), []byte(file.text), 0600); err != nil {
					t.Fatalf("os.WriteFile: %v", err)
				}
			}

			if _, err := compiler.CompileFile(filepath.Join(dir, c.path), c.options...); err != nil {
				t.Errorf("compiler.CompileFile: %v", err)
			}
		})
	}
}

func TestCompileFile_fixtures(t *testing.T) {
	const pattern = "testdata/*.qasm"
	want := map[string]int{
		"error_correction.qasm": 3,
	}

	t.Chdir("..")
	paths, err := filepath.Glob(pattern)
	if err != nil || len(paths) == 0 {
		t.Fatalf("glob %q: paths=%v, err=%v", pattern, paths, err)
	}

	for _, path := range paths {
		name := filepath.Base(path)
		if strings.HasPrefix(name, "invalid") {
			continue
		}

		circuit, err := compiler.CompileFile(path)
		if err != nil {
			t.Errorf("%s: compiler.CompileFile: %v", name, err)
			continue
		}

		if err := ir.Validate(circuit); err != nil {
			t.Errorf("%s: ir.Validate: %v", name, err)
		}

		var branches int
		for _, op := range circuit.Ops {
			if _, ok := op.(*ir.If); ok {
				branches++
			}
		}

		if branches != want[name] {
			t.Errorf("%s: got=%d branches, want=%d", name, branches, want[name])
		}
	}
}
