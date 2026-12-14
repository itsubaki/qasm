package ir_test

import (
	"fmt"
	"testing"

	"github.com/itsubaki/qasm/ir"
)

var _ ir.Op = (*customOp)(nil)

type customOp struct{}

func (*customOp) QubitIDs() []ir.Qubit {
	return nil
}

type customExpr struct {
	ir.Expr
}

func ExampleClone() {
	source := &ir.Circuit{
		Ops: []ir.Op{
			&ir.Gate{
				Name: "x",
			},
		},
	}

	cloned, err := ir.Clone(source)
	if err != nil {
		fmt.Println(err)
		return
	}

	cloned.Ops[0].(*ir.Gate).Name = "h"

	fmt.Println(source.Ops[0].(*ir.Gate).Name)
	fmt.Println(cloned.Ops[0].(*ir.Gate).Name)

	// Output:
	// x
	// h
}

func TestClone_mutation(t *testing.T) {
	cases := []struct {
		name   string
		source *ir.Circuit
		mutate func(*ir.Circuit)
	}{
		{
			name: "nestedGate",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "custom",
						Body: []ir.Op{
							&ir.Gate{
								Name: "x",
							},
						},
					},
				},
			},
			mutate: func(circuit *ir.Circuit) {
				circuit.Ops[0].(*ir.Gate).Body[0].(*ir.Gate).Name = "h"
			},
		},
		{
			name: "literal",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Return{
						Value: &ir.Literal{
							Value: int64(2),
						},
					},
				},
			},
			mutate: func(circuit *ir.Circuit) {
				circuit.Ops[0].(*ir.Return).Value.(*ir.Literal).Value = int64(3)
			},
		},
		{
			name: "wireIndex",
			source: &ir.Circuit{
				Qubits: []ir.Wire{
					{
						Index: new(1),
					},
				},
			},
			mutate: func(circuit *ir.Circuit) {
				*circuit.Qubits[0].Index = 9
			},
		},
	}

	for _, c := range cases {
		before, beforeErr := ir.Clone(c.source)
		if beforeErr != nil {
			t.Fatal(beforeErr)
		}

		cloned, err := ir.Clone(c.source)
		if err != nil {
			t.Fatal(err)
		}

		c.mutate(cloned)

		if !ir.Equal(c.source, before) {
			t.Errorf("%s: mutating clone changed source", c.name)
		}

		if ir.Equal(cloned, before) {
			t.Errorf("%s: clone was not mutated", c.name)
		}
	}
}

func TestClone_sharedNodes(t *testing.T) {
	cases := []struct {
		name   string
		source func() *ir.Circuit
		refs   func(*ir.Circuit) (any, any)
	}{
		{
			name: "gate",
			source: func() *ir.Circuit {
				gate := &ir.Gate{
					Name: "x",
				}

				return &ir.Circuit{
					Ops: []ir.Op{gate, gate},
				}
			},
			refs: func(circuit *ir.Circuit) (any, any) {
				return circuit.Ops[0], circuit.Ops[1]
			},
		},
		{
			name: "expression",
			source: func() *ir.Circuit {
				literal := &ir.Literal{
					Value: int64(2),
				}

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.Return{
							Value: literal,
						},
						&ir.Return{
							Value: literal,
						},
					},
				}
			},
			refs: func(circuit *ir.Circuit) (any, any) {
				return circuit.Ops[0].(*ir.Return).Value, circuit.Ops[1].(*ir.Return).Value
			},
		},
		{
			name: "type",
			source: func() *ir.Circuit {
				typ := &ir.Type{
					Kind: "int",
					Size: &ir.Literal{
						Value: int64(2),
					},
				}

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.Declaration{
							Type: ir.Type{
								Element: typ,
							},
						},
						&ir.FunctionDefinition{
							ReturnType: typ,
						},
					},
				}
			},
			refs: func(circuit *ir.Circuit) (any, any) {
				return circuit.Ops[0].(*ir.Declaration).Type.Element, circuit.Ops[1].(*ir.FunctionDefinition).ReturnType
			},
		},
		{
			name: "wireIndex",
			source: func() *ir.Circuit {
				index := new(0)

				return &ir.Circuit{
					Qubits: []ir.Wire{
						{
							Index: index,
						},
					},
					Clbits: []ir.Wire{
						{
							Index: index,
						},
					},
				}
			},
			refs: func(circuit *ir.Circuit) (any, any) {
				return circuit.Qubits[0].Index, circuit.Clbits[0].Index
			},
		},
	}

	for _, c := range cases {
		source := c.source()
		cloned, err := ir.Clone(source)
		if err != nil {
			t.Fatal(err)
		}

		left, right := c.refs(cloned)
		if left != right {
			t.Errorf("%s: shared references were not preserved", c.name)
		}

		if original, _ := c.refs(source); left == original {
			t.Errorf("%s: clone shares reference with source", c.name)
		}
	}
}

func TestClone_cycles(t *testing.T) {
	cases := []struct {
		name string
		op   func() ir.Op
		refs func(ir.Op) (any, any)
	}{
		{
			name: "gate",
			op: func() ir.Op {
				gate := &ir.Gate{
					Name: "recursive",
				}
				gate.Body = []ir.Op{gate}

				return gate
			},
			refs: func(op ir.Op) (any, any) {
				gate := op.(*ir.Gate)
				return gate, gate.Body[0]
			},
		},
		{
			name: "expression",
			op: func() ir.Op {
				expr := &ir.UnaryExpr{
					Operator: "-",
				}
				expr.Value = expr

				return &ir.Return{
					Value: expr,
				}
			},
			refs: func(op ir.Op) (any, any) {
				expr := op.(*ir.Return).Value.(*ir.UnaryExpr)
				return expr, expr.Value
			},
		},
		{
			name: "type",
			op: func() ir.Op {
				typ := &ir.Type{
					Kind: "array",
				}
				typ.Element = typ

				return &ir.FunctionDefinition{
					ReturnType: typ,
				}
			},
			refs: func(op ir.Op) (any, any) {
				typ := op.(*ir.FunctionDefinition).ReturnType
				return typ, typ.Element
			},
		},
	}

	for _, c := range cases {
		source := &ir.Circuit{
			Ops: []ir.Op{c.op()},
		}

		cloned, err := ir.Clone(source)

		if err != nil {

			t.Fatal(err)

		}

		parent, child := c.refs(cloned.Ops[0])
		if parent != child {
			t.Errorf("%s: cycle was not preserved", c.name)
		}

		if original, _ := c.refs(source.Ops[0]); parent == original {
			t.Errorf("%s: clone shares reference with source", c.name)
		}
	}
}

func TestClone_invalid(t *testing.T) {
	cases := []struct {
		name   string
		source *ir.Circuit
		want   string
	}{
		{
			name: "unsupportedOp",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&customOp{},
				},
			},
			want: "ir.Clone: unsupported op *ir_test.customOp",
		},
		{
			name: "unsupportedGateBodyOp",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Gate{
						Name: "custom",
						Body: []ir.Op{
							&ir.Gate{
								Name: "x",
							},
							&customOp{},
						},
					},
				},
			},
			want: "ir.Clone: unsupported op *ir_test.customOp",
		},
		{
			name: "unsupportedBlockOp",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Block{
						Body: []ir.Op{
							&customOp{},
						},
					},
				},
			},
			want: "ir.Clone: unsupported op *ir_test.customOp",
		},
		{
			name: "unsupportedExpr",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Return{
						Value: &customExpr{},
					},
				},
			},
			want: "ir.Clone: unsupported expr *ir_test.customExpr",
		},
		{
			name: "unsupportedCallArgument",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.ExpressionStatement{
						Expression: &ir.CallExpr{
							Name: "f",
							Args: []ir.Expr{
								&customExpr{},
							},
						},
					},
				},
			},
			want: "ir.Clone: unsupported expr *ir_test.customExpr",
		},
		{
			name: "unsupportedModifierArgument",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.GateCall{
						Name: "x",
						Modifiers: []ir.GateModifier{
							{
								Kind:     ir.Pow,
								Argument: &customExpr{},
							},
						},
					},
				},
			},
			want: "ir.Clone: unsupported expr *ir_test.customExpr",
		},
		{
			name: "unsupportedParameterTypeSize",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						Params: []ir.Parameter{
							{
								Name: "a",
								Type: ir.Type{
									Kind: "int",
									Size: &customExpr{},
								},
							},
						},
					},
				},
			},
			want: "ir.Clone: unsupported expr *ir_test.customExpr",
		},
		{
			name: "unsupportedSwitchCaseValue",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Switch{
						Cases: []ir.SwitchCase{
							{
								Values: []ir.Expr{
									&customExpr{},
								},
							},
						},
					},
				},
			},
			want: "ir.Clone: unsupported expr *ir_test.customExpr",
		},
		{
			name: "unsupportedElementTypeSize",
			source: &ir.Circuit{
				Ops: []ir.Op{
					&ir.FunctionDefinition{
						Name: "f",
						ReturnType: &ir.Type{
							Kind: "array",
							Element: &ir.Type{
								Kind: "int",
								Size: &customExpr{},
							},
						},
					},
				},
			},
			want: "ir.Clone: unsupported expr *ir_test.customExpr",
		},
	}

	for _, c := range cases {
		cloned, err := ir.Clone(c.source)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: err=%v, want=%v", c.name, err, c.want)
		}

		if cloned != nil {
			t.Errorf("%s: got=%v, want=nil", c.name, cloned)
		}
	}
}

func TestClone_nop(t *testing.T) {
	cases := []struct {
		name    string
		circuit *ir.Circuit
		want    *ir.Circuit
		mutate  func(*ir.Circuit)
	}{
		{
			name: "resolved",
			circuit: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Nop{
						Qubits: []ir.Qubit{0, 0},
					},
				},
			},
			want: &ir.Circuit{
				Ops: []ir.Op{
					&ir.Nop{
						Qubits: []ir.Qubit{0, 0},
					},
				},
			},
			mutate: func(circuit *ir.Circuit) {
				circuit.Ops[0].(*ir.Nop).Qubits[0] = 1
			},
		},
		{
			name: "symbolic",
			circuit: &ir.Circuit{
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
			want: &ir.Circuit{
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
			mutate: func(circuit *ir.Circuit) {
				circuit.Ops[0].(*ir.Nop).Operands[0].(*ir.Identifier).Name = "changed"
			},
		},
	}

	for _, c := range cases {
		cloned, err := ir.Clone(c.circuit)
		if err != nil {
			t.Errorf("%s: clone: %v", c.name, err)
			continue
		}

		if !ir.Equal(cloned, c.want) {
			t.Errorf("%s: clone differs", c.name)
		}

		c.mutate(cloned)

		if !ir.Equal(c.circuit, c.want) {
			t.Errorf("%s: mutating clone changed source", c.name)
		}

		if ir.Equal(cloned, c.want) {
			t.Errorf("%s: clone was not mutated", c.name)
		}
	}
}
