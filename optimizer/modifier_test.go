package optimizer_test

import (
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestSimplifyModifiers(t *testing.T) {
	cases := []struct {
		name    string
		op      ir.Op
		want    int
		changed bool
	}{
		{
			name: "doubleInverse",
			op: &ir.Gate{
				Name: "x",
				Modifiers: []ir.Modifier{
					{
						Kind: ir.Inv,
					},
					{
						Kind: ir.Inv,
					},
				},
			},
			changed: true,
		},
		{
			name: "unitPower",
			op: &ir.Gate{
				Name: "x",
				Modifiers: []ir.Modifier{
					{
						Kind:  ir.Pow,
						Power: 1,
					},
				},
			},
			changed: true,
		},
		{
			name: "fractionalPowerOrder",
			op: &ir.Gate{
				Name: "x",
				Modifiers: []ir.Modifier{
					{
						Kind: ir.Inv,
					},
					{
						Kind:  ir.Pow,
						Power: 0.5,
					},
					{
						Kind: ir.Inv,
					},
				},
			},
			want: 3,
		},
		{
			name: "structuredDoubleInverse",
			op: &ir.GateCall{
				Name: "custom",
				Modifiers: []ir.GateModifier{
					{
						Kind: ir.Inv,
					},
					{
						Kind: ir.Inv,
					},
				},
			},
			changed: true,
		},
		{
			name: "structuredUnitPower",
			op: &ir.GateCall{
				Name: "custom",
				Modifiers: []ir.GateModifier{
					{
						Kind: ir.Pow,
						Argument: &ir.Literal{
							Value: int64(1),
						},
					},
				},
			},
			changed: true,
		},
		{
			name: "structuredZeroPower",
			op: &ir.GateCall{
				Name: "custom",
				Modifiers: []ir.GateModifier{
					{
						Kind: ir.Pow,
						Argument: &ir.Literal{
							Value: int64(0),
						},
					},
				},
			},
			want: 1,
		},
		{
			name: "dynamicPower",
			op: &ir.GateCall{
				Name: "custom",
				Modifiers: []ir.GateModifier{
					{
						Kind: ir.Pow,
						Argument: &ir.CallExpr{
							Name: "f",
						},
					},
				},
			},
			want: 1,
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: []ir.Op{c.op},
		}

		changed, err := optimizer.SimplifyModifiers(circuit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if changed != c.changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.changed)
		}

		switch op := circuit.Ops[0].(type) {
		case *ir.Gate:
			if len(op.Modifiers) != c.want {
				t.Errorf("%s: modifiers=%v, want length=%d", c.name, op.Modifiers, c.want)
			}
		case *ir.GateCall:
			if len(op.Modifiers) != c.want {
				t.Errorf("%s: modifiers=%v, want length=%d", c.name, op.Modifiers, c.want)
			}
		}
	}
}
