package ir_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/itsubaki/qasm/ir"
)

type unknownOp struct{}

func (*unknownOp) QubitIDs() []ir.Qubit {
	return nil
}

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
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestValidate_invalid(t *testing.T) {
	cases := []struct {
		circuit *ir.Circuit
		want    string
	}{
		{
			circuit: nil,
			want:    "nil circuit",
		},
		{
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
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err == nil || err.Error() != c.want {
			t.Errorf("got=%v, want=%v", err, c.want)
		}
	}
}

func TestValidate_recursive(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
		{
			name: "direct",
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
			name: "indirect",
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
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want)
		}
	}
}

func TestValidate_cycles(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    string
	}{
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
	}

	for _, c := range cases {
		if err := ir.Validate(c.circuit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got=%v, want=%v", c.name, err, c.want)
		}
	}
}

func TestValidate_structured(t *testing.T) {
	cases := []struct {
		op   ir.Op
		want string
	}{
		{
			op:   &ir.If{},
			want: "unsupported operation <nil>",
		},
		{
			op: &ir.ExpressionStatement{
				Expression: (*ir.Identifier)(nil),
			},
			want: "nil *ir.Identifier",
		},
		{
			op: &ir.If{
				Condition: &ir.BinaryExpr{
					Operator: "???",
				},
			},
			want: "unsupported binary operator",
		},
		{
			op: &ir.Assignment{
				Target: &ir.Literal{
					Value: int64(0),
				},
				Operator: "=",
			},
			want: "invalid assignment target",
		},
		{
			op: &ir.GateCall{
				Name: "g",
				Modifiers: []ir.GateModifier{
					{
						Kind: ir.Pow,
					},
				},
			},
			want: "unsupported operation <nil>",
		},
		{
			op: &ir.GateDefinition{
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
			want: "non-unitary gate operation",
		},
		{
			op: &ir.Reset{
				Qubits: []ir.Qubit{0},
				Operand: &ir.Identifier{
					Name: "q",
				},
			},
			want: "mixes resolved and symbolic",
		},
		{
			op: &ir.Barrier{
				Qubits: []ir.Qubit{0},
				Operands: []ir.Expr{
					&ir.Identifier{
						Name: "q",
					},
				},
			},
			want: "mixes resolved and symbolic",
		},
		{
			op: &ir.Switch{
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
			want: "invalid switch case",
		},
	}

	for _, c := range cases {
		if err := ir.Validate(&ir.Circuit{Ops: []ir.Op{c.op}}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: got=%v, want=%v", c.op, err, c.want)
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

func TestValidate_nop(t *testing.T) {
	cases := []struct {
		name string
		op   *ir.Nop
	}{
		{
			name: "repeatedWires",
			op: &ir.Nop{
				Qubits: []ir.Qubit{0, 0},
			},
		},
		{
			name: "symbolic",
			op: &ir.Nop{
				Operands: []ir.Expr{
					&ir.Identifier{
						Name: "q",
					},
				},
			},
		},
		{
			name: "empty",
			op:   &ir.Nop{},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Qubits: []ir.Wire{
				{
					Name: "q",
				},
			},
			Ops: []ir.Op{c.op},
		}

		if err := ir.Validate(circuit); err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
		}
	}
}

func TestValidate_invalidNop(t *testing.T) {
	cases := []struct {
		name string
		op   *ir.Nop
	}{
		{
			name: "nil",
			op:   nil,
		},
		{
			name: "mixedOperands",
			op: &ir.Nop{
				Qubits: []ir.Qubit{0},
				Operands: []ir.Expr{
					&ir.Identifier{
						Name: "q",
					},
				},
			},
		},
		{
			name: "nilOperand",
			op: &ir.Nop{
				Operands: []ir.Expr{nil},
			},
		},
		{
			name: "negativeWire",
			op: &ir.Nop{
				Qubits: []ir.Qubit{-1},
			},
		},
		{
			name: "outOfBoundsWire",
			op: &ir.Nop{
				Qubits: []ir.Qubit{1},
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Qubits: []ir.Wire{
				{
					Name: "q",
				},
			},
			Ops: []ir.Op{c.op},
		}

		if err := ir.Validate(circuit); err == nil {
			t.Errorf("%s: expected validation error", c.name)
		}
	}
}
