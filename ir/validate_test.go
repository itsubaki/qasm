package ir_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/ir"
)

func ExampleValidate() {
	circuit := &ir.Circuit{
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
					&ir.Reset{
						Operand: &ir.Identifier{
							Name: "q",
						},
					},
				},
			},
		},
	}

	fmt.Println(ir.Validate(circuit))

	// Output:
	// <nil>
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
	}{
		{
			name: "physicalQubitInSubroutineReset",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.Reset{
								Operand: &ir.HardwareQubit{
									Index: 0,
								},
							},
						},
					},
				},
			},
		},
		{
			name:    "empty",
			circuit: &ir.Circuit{},
		},
		{
			name: "resolved",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "a",
					},
					{
						Name: "b",
					},
					{
						Name: "c",
					},
					{
						Name: "d",
					},
				},
				Clbits: []ir.Wire{
					{
						Name: "c0",
					},
					{
						Name: "c1",
					},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{3, 0, 2},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.Ctrl,
								Count: 1,
							},
						},
						Body: []ir.Op{
							&ir.Gate{
								Name:   "h",
								Qubits: []ir.Qubit{0},
							},
							&ir.Barrier{},
							&ir.Gate{
								Name:   "cx",
								Qubits: []ir.Qubit{0, 1},
							},
						},
					},
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{1, 3},
						Body: []ir.Op{
							&ir.Gate{
								Name:   "h",
								Qubits: []ir.Qubit{0},
							},
							&ir.Barrier{},
							&ir.Gate{
								Name:   "cx",
								Qubits: []ir.Qubit{0, 1},
							},
						},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{2, 0},
						Clbits: []ir.Clbit{1, 0},
					},
					&ir.Measurement{
						Qubits: []ir.Qubit{3},
					},
					&ir.Reset{
						Qubits: []ir.Qubit{2, 1},
					},
					&ir.Barrier{
						Qubits: []ir.Qubit{0, 3},
					},
					&ir.Barrier{},
					&ir.Gate{
						Name:   "gphase",
						Params: []float64{math.Pi},
					},
					&ir.Gate{
						Name:   "gphase",
						Params: []float64{math.Pi / 2},
						Qubits: []ir.Qubit{2, 0},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.NegCtrl,
								Count: 2,
							},
						},
					},
					&ir.Gate{
						Name:   "identity",
						Qubits: []ir.Qubit{2, 3},
						Body:   []ir.Op{},
					},
				},
			},
		},
		{
			name: "nopRepeatedWires",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{
						Qubits: []ir.Qubit{0, 0},
					},
				},
			},
		},
		{
			name: "nopSymbolic",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{
						Operands: []ir.Expr{
							&ir.Identifier{
								Name: "q",
							},
						},
					},
				},
			},
		},
		{
			name: "nopEmpty",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{},
				},
			},
		},
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestValidate_invalid(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name: "qubitInitializer",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "qubit",
						},
						Value: &ir.Literal{Value: int64(1)},
					},
				},
			},
			want: "qubit declaration",
		},
		{
			name: "qubitInput",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "qubit",
						},
						Input: true,
					},
				},
			},
			want: "qubit declaration",
		},
		{
			name: "qubitOutput",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "qubit",
						},
						Output: true,
					},
				},
			},
			want: "qubit declaration",
		},
		{
			name: "constantQubit",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "qubit",
						},
						Constant: true,
						Value:    &ir.Literal{Value: int64(1)},
					},
				},
			},
			want: "qubit declaration",
		},
		{
			name: "constantInput",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "int",
						},
						Constant: true,
						Input:    true,
						Value:    &ir.Literal{Value: int64(1)},
					},
				},
			},
			want: "invalid declaration",
		},
		{
			name: "inputInitializer",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "int",
						},
						Input: true,
						Value: &ir.Literal{Value: int64(1)},
					},
				},
			},
			want: "invalid declaration",
		},
		{
			name: "constantOutput",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Declaration{
						Name: "v",
						Type: ir.Type{
							Kind: "int",
						},
						Output:   true,
						Constant: true,
						Value:    &ir.Literal{Value: int64(1)},
					},
				},
			},
			want: "invalid declaration",
		},
		{
			name: "blockLocalArray",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Block{
						Body: []ir.Op{
							&ir.Declaration{
								Name: "a",
								Type: ir.Type{
									Kind: "array",
									Element: &ir.Type{
										Kind: "int",
									},
									Dimensions: []ir.Expr{
										&ir.Literal{Value: int64(2)},
									},
								},
							},
						},
					},
				},
			},
			want: "requires global scope",
		},
		{
			name: "blockLocalGate",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Block{
						Body: []ir.Op{
							&ir.GateDefinition{
								Name:   "g",
								Qubits: []string{"a"},
							},
						},
					},
				},
			},
			want: "requires global scope",
		},
		{
			name: "breakInFunction",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.Break{},
						},
					},
				},
			},
			want: "break outside loop",
		},
		{
			name: "functionCapturesResolvedQubit",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{Name: "q"},
				},
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.Gate{
								Name:   "x",
								Qubits: []ir.Qubit{0},
							},
						},
					},
				},
			},
			want: "qubit 0 out of range",
		},
		{
			name: "localOutput",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.Declaration{
								Name:   "n",
								Output: true,
								Type: ir.Type{
									Kind: "int",
								},
							},
						},
					},
				},
			},
			want: "requires global scope",
		},
		{
			name: "localInput",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.If{
						Condition: &ir.Literal{Value: false},
						Then: []ir.Op{
							&ir.Declaration{
								Name:  "n",
								Input: true,
								Type: ir.Type{
									Kind: "int",
								},
							},
						},
					},
				},
			},
			want: "requires global scope",
		},
		{
			name: "functionLocalQubit",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{
							&ir.Declaration{
								Name: "q",
								Type: ir.Type{
									Kind: "qubit",
								},
							},
						},
					},
				},
			},
			want: "requires global scope",
		},
		{
			name: "symbolicNopInResolvedGate",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{Name: "q"},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "custom",
						Qubits: []ir.Qubit{0},
						Body: []ir.Op{
							&ir.Nop{
								Operands: []ir.Expr{
									&ir.Literal{Value: int64(1)},
								},
							},
						},
					},
				},
			},
			want: "symbolic nop operands",
		},
		{
			name: "symbolicBarrierInResolvedGate",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{Name: "q"},
				},
				Ops: []ir.Op{
					&ir.Gate{
						Name:   "custom",
						Qubits: []ir.Qubit{0},
						Body: []ir.Op{
							&ir.Barrier{
								Operands: []ir.Expr{
									&ir.Literal{Value: int64(1)},
								},
							},
						},
					},
				},
			},
			want: "symbolic barrier operands",
		},
		{
			name: "duplicateFunctionParameter",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Params: []ir.Parameter{
							{Name: "a", Type: ir.Type{Kind: "int"}},
							{Name: "a", Type: ir.Type{Kind: "int"}},
						},
					},
				},
			},
			want: "duplicate function parameter",
		},
		{
			name: "duplicateGateQubit",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.GateDefinition{
						Name:   "g",
						Qubits: []string{"a", "a"},
					},
				},
			},
			want: "duplicate gate parameter",
		},
		{
			name: "gateParameterShadowsQubit",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.GateDefinition{
						Name:   "g",
						Params: []string{"a"},
						Qubits: []string{"a"},
					},
				},
			},
			want: "duplicate gate parameter",
		},
		{
			name: "physicalQubitInGate",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.GateDefinition{
						Name:   "g",
						Qubits: []string{"a"},
						Body: []ir.Op{
							&ir.GateCall{
								Name: "x",
								Operands: []ir.Expr{
									&ir.HardwareQubit{Index: 0},
								},
							},
						},
					},
				},
			},
			want: "physical qubit",
		},
		{
			name: "breakInFunctionNestedInLoop",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.While{
						Condition: &ir.Literal{Value: true},
						Body: []ir.Op{
							&ir.FunctionDefinition{
								Name: "f",
								Body: []ir.Op{&ir.Break{}},
							},
						},
					},
				},
			},
			want: "requires global scope",
		},
		{
			name: "continueInCalledFunction",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Body: []ir.Op{&ir.Continue{}},
					},
					&ir.While{
						Condition: &ir.Literal{Value: true},
						Body: []ir.Op{
							&ir.ExpressionStatement{
								Expression: &ir.CallExpr{Name: "f"},
							},
						},
					},
				},
			},
			want: "continue outside loop",
		},
		{
			name: "returnOutsideFunction",
			circuit: &ir.Circuit{
				Ops: []ir.Op{&ir.Return{}},
			},
			want: "return outside function",
		},
		{
			name:    "nilCircuit",
			circuit: nil,
			want:    "nil circuit",
		},
		{
			name: "nilOperation",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					nil,
				},
			},
			want: "operation[1]: unsupported operation <nil>",
		},
		{
			name: "unknownOperation",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&unknownOp{},
				},
			},
			want: "operation[1]: unsupported operation *ir_test.unknownOp",
		},
		{
			name: "nilGate",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					(*ir.Gate)(nil),
				},
			},
			want: "operation[1]: nil gate",
		},
		{
			name: "unnamedGate",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{},
				},
			},
			want: "operation[1]: gate has no name",
		},
		{
			name: "negativeGateQubit",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{-1},
					},
				},
			},
			want: "operation[1]: qubit -1 out of range for size 3",
		},
		{
			name: "gateQubitOutOfBounds",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{3},
					},
				},
			},
			want: "operation[1]: qubit 3 out of range for size 3",
		},
		{
			name: "repeatedGateQubit",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{0, 0},
					},
				},
			},
			want: "operation[1]: duplicate qubit 0",
		},
		{
			name: "infiniteParameter",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Params: []float64{math.Inf(-1)},
					},
				},
			},
			want: `operation[1]: gate "g" parameter must be finite`,
		},
		{
			name: "nanParameter",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Params: []float64{math.NaN()},
					},
				},
			},
			want: `operation[1]: gate "g" parameter must be finite`,
		},
		{
			name: "zeroControlCount",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name: "g",
						Modifiers: []ir.Modifier{
							{
								Kind: ir.Ctrl,
							},
						},
					},
				},
			},
			want: "operation[1]: invalid ctrl count 0",
		},
		{
			name: "nilMeasurement",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					(*ir.Measurement)(nil),
				},
			},
			want: "operation[1]: nil measurement",
		},
		{
			name: "missingMeasurementQubits",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{},
				},
			},
			want: "operation[1]: measurement has no qubits",
		},
		{
			name: "measurementOutOfBounds",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{
						Qubits: []ir.Qubit{3},
					},
				},
			},
			want: "operation[1]: qubit 3 out of range for size 3",
		},
		{
			name: "repeatedMeasurementQubit",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{
						Qubits: []ir.Qubit{0, 0},
					},
				},
			},
			want: "operation[1]: duplicate qubit 0",
		},
		{
			name: "measurementWidthMismatch",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{
						Qubits: []ir.Qubit{0, 1},
						Clbits: []ir.Clbit{0},
					},
				},
			},
			want: "operation[1]: measurement size mismatch: qubits=2, clbits=1",
		},
		{
			name: "negativeClbit",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{-1},
					},
				},
			},
			want: "operation[1]: clbit -1 out of range for size 2",
		},
		{
			name: "clbitOutOfBounds",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{
						Qubits: []ir.Qubit{0},
						Clbits: []ir.Clbit{2},
					},
				},
			},
			want: "operation[1]: clbit 2 out of range for size 2",
		},
		{
			name: "repeatedClbit",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Measurement{
						Qubits: []ir.Qubit{0, 1},
						Clbits: []ir.Clbit{0, 0},
					},
				},
			},
			want: "operation[1]: duplicate clbit 0",
		},
		{
			name: "nilReset",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					(*ir.Reset)(nil),
				},
			},
			want: "operation[1]: nil reset",
		},
		{
			name: "missingResetQubits",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Reset{},
				},
			},
			want: "operation[1]: reset has no qubits",
		},
		{
			name: "resetOutOfBounds",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Reset{
						Qubits: []ir.Qubit{3},
					},
				},
			},
			want: "operation[1]: qubit 3 out of range for size 3",
		},
		{
			name: "nilBarrier",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					(*ir.Barrier)(nil),
				},
			},
			want: "operation[1]: nil barrier",
		},
		{
			name: "repeatedBarrierQubit",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Barrier{
						Qubits: []ir.Qubit{2, 2},
					},
				},
			},
			want: "operation[1]: duplicate qubit 2",
		},
		{
			name: "controlledGateBodyOutOfBounds",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{0, 1},
						Modifiers: []ir.Modifier{
							{
								Kind:  ir.Ctrl,
								Count: 1,
							},
						},
						Body: []ir.Op{
							&ir.Gate{
								Name:   "h",
								Qubits: []ir.Qubit{1},
							},
						},
					},
				},
			},
			want: `operation[1]: gate "g" body[0]: qubit 1 out of range for size 1`,
		},
		{
			name: "barrierInGateOutOfBounds",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name:   "g",
						Qubits: []ir.Qubit{0},
						Body: []ir.Op{
							&ir.Barrier{
								Qubits: []ir.Qubit{1},
							},
						},
					},
				},
			},
			want: `operation[1]: gate "g" body[0]: qubit 1 out of range for size 1`,
		},
		{
			name: "resetInGate",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name: "g",
						Body: []ir.Op{
							&ir.Reset{
								Qubits: []ir.Qubit{0},
							},
						},
					},
				},
			},
			want: `operation[1]: gate "g" body[0]: non-unitary gate operation *ir.Reset`,
		},
		{
			name: "measurementInGate",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name: "g",
						Body: []ir.Op{
							&ir.Measurement{
								Qubits: []ir.Qubit{0},
							},
						},
					},
				},
			},
			want: `operation[1]: gate "g" body[0]: non-unitary gate operation *ir.Measurement`,
		},
		{
			name: "nilGateOperation",
			circuit: &ir.Circuit{
				Qubits: make([]ir.Wire, 3),
				Clbits: make([]ir.Wire, 2),
				Ops: []ir.Op{
					&ir.Barrier{},
					&ir.Gate{
						Name: "g",
						Body: []ir.Op{nil},
					},
				},
			},
			want: `operation[1]: gate "g" body[0]: non-unitary gate operation <nil>`,
		},
		{
			name: "nopNil",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					(*ir.Nop)(nil),
				},
			},
			want: "operation[0]: nil nop",
		},
		{
			name: "nopMixedOperands",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{
						Qubits: []ir.Qubit{0},
						Operands: []ir.Expr{
							&ir.Identifier{
								Name: "q",
							},
						},
					},
				},
			},
			want: "operation[0]: nop mixes resolved and symbolic operands",
		},
		{
			name: "nopNilOperand",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{
						Operands: []ir.Expr{nil},
					},
				},
			},
			want: "operation[0]: unsupported operation <nil>",
		},
		{
			name: "nopNegativeWire",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{
						Qubits: []ir.Qubit{-1},
					},
				},
			},
			want: "operation[0]: qubit -1 out of range for size 1",
		},
		{
			name: "nopOutOfBoundsWire",
			circuit: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Name: "q",
					},
				},
				Ops: []ir.Op{
					&ir.Nop{
						Qubits: []ir.Qubit{1},
					},
				},
			},
			want: "operation[0]: qubit 1 out of range for size 1",
		},
		{
			name: "direct recursion",
			circuit: func() *ir.Circuit {
				self := &ir.Gate{
					Name:   "self",
					Qubits: []ir.Qubit{0},
				}
				self.Body = []ir.Op{self}

				return &ir.Circuit{
					Qubits: []ir.Wire{
						{
							Name: "q",
						},
					},
					Ops: []ir.Op{self},
				}
			}(),
			want: `recursive gate "self"`,
		},
		{
			name: "indirect recursion",
			circuit: func() *ir.Circuit {
				g := &ir.Gate{
					Name:   "g",
					Qubits: []ir.Qubit{0},
				}
				h := &ir.Gate{
					Name:   "h",
					Qubits: []ir.Qubit{0},
				}
				g.Body = []ir.Op{h}
				h.Body = []ir.Op{g}

				return &ir.Circuit{
					Qubits: []ir.Wire{
						{
							Name: "q",
						},
					},
					Ops: []ir.Op{g},
				}
			}(),
			want: `recursive gate "g"`,
		},
		{
			name: "block",
			circuit: func() *ir.Circuit {
				block := &ir.Block{}
				block.Body = []ir.Op{block}

				return &ir.Circuit{
					Ops: []ir.Op{block},
				}
			}(),
			want: "recursive IR node",
		},
		{
			name: "expression",
			circuit: func() *ir.Circuit {
				expr := &ir.UnaryExpr{
					Operator: "!",
				}
				expr.Value = expr

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.If{
							Condition: expr,
						},
					},
				}
			}(),
			want: "recursive IR node",
		},
		{
			name: "type",
			circuit: func() *ir.Circuit {
				typ := &ir.Type{
					Kind: "array",
				}
				typ.Element = typ

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.FunctionDefinition{
							Name:       "f",
							ReturnType: typ,
						},
					},
				}
			}(),
			want: "recursive IR node",
		},
		{
			name: "missingCondition",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.If{},
				},
			},
			want: "unsupported operation <nil>",
		},
		{
			name: "typedNilIdentifier",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.ExpressionStatement{
						Expression: (*ir.Identifier)(nil),
					},
				},
			},
			want: "nil *ir.Identifier",
		},
		{
			name: "unknownOperator",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.If{
						Condition: &ir.BinaryExpr{
							Operator: "???",
						},
					},
				},
			},
			want: "unsupported binary operator",
		},
		{
			name: "literalTarget",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Assignment{
						Target: &ir.Literal{
							Value: int64(0),
						},
						Operator: "=",
					},
				},
			},
			want: "invalid assignment target",
		},
		{
			name: "missingModifierArgument",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.GateCall{
						Name: "g",
						Modifiers: []ir.GateModifier{
							{
								Kind: ir.Pow,
							},
						},
					},
				},
			},
			want: "unsupported operation <nil>",
		},
		{
			name: "nonUnitaryGate",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.GateDefinition{
						Name:   "g",
						Qubits: []string{"a"},
						Body: []ir.Op{
							&ir.Reset{
								Operand: &ir.Identifier{
									Name: "a",
								},
							},
						},
					},
				},
			},
			want: "non-unitary gate operation",
		},
		{
			name: "mixedReset",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Reset{
						Qubits: []ir.Qubit{0},
						Operand: &ir.Identifier{
							Name: "q",
						},
					},
				},
			},
			want: "mixes resolved and symbolic",
		},
		{
			name: "mixedBarrier",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Barrier{
						Qubits: []ir.Qubit{0},
						Operands: []ir.Expr{
							&ir.Identifier{
								Name: "q",
							},
						},
					},
				},
			},
			want: "mixes resolved and symbolic",
		},
		{
			name: "caseAfterDefault",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Switch{
						Value: &ir.Literal{
							Value: int64(0),
						},
						Cases: []ir.SwitchCase{
							{
								Default: true,
							},
							{
								Values: []ir.Expr{
									&ir.Literal{
										Value: int64(0),
									},
								},
							},
						},
					},
				},
			},
			want: "default must be last",
		},
		{
			name: "invalidCase",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Switch{
						Value: &ir.Literal{
							Value: int64(0),
						},
						Cases: []ir.SwitchCase{
							{
								Default: true,
							},
							{
								Default: true,
							},
						},
					},
				},
			},
			want: "invalid switch case",
		},
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error=%v, want containing %q", c.name, err, c.want)
		}
	}
}

func TestValidate_sharedNodes(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    int
	}{
		{
			name: "sharedBranch",
			circuit: func() *ir.Circuit {
				branch := &ir.If{
					Condition: &ir.Identifier{
						Name: "m",
					},
					Then: []ir.Op{
						&ir.End{},
					},
				}

				return &ir.Circuit{
					Ops: []ir.Op{branch, branch},
				}
			}(),
			want: 2,
		},
		{
			name: "sharedCondition",
			circuit: func() *ir.Circuit {
				condition := &ir.Identifier{
					Name: "m",
				}

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.If{
							Condition: condition,
						},
						&ir.While{
							Condition: condition,
						},
					},
				}
			}(),
			want: 2,
		},
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}

		if got := len(c.circuit.Ops); got != c.want {
			t.Errorf("%s: got=%d operations, want=%d", c.name, got, c.want)
			continue
		}

		if got := c.circuit.Ops[0].(*ir.If).Condition.(*ir.Identifier).Name; got != "m" {
			t.Errorf("%s: got=%s, want=m", c.name, got)
		}
	}
}

type unknownOp struct{}

func (*unknownOp) QubitIDs() []ir.Qubit {
	return nil
}
