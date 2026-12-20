package optimizer_test

import (
	"testing"

	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestSimplifyModifiers(t *testing.T) {
	type want struct {
		Modifiers int
		Changed   bool
	}

	cases := []struct {
		name string
		op   ir.Op
		want want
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
			want: want{
				Changed: true,
			},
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
			want: want{
				Changed: true,
			},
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
			want: want{
				Modifiers: 3,
			},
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
			want: want{
				Changed: true,
			},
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
			want: want{
				Changed: true,
			},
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
			want: want{
				Modifiers: 1,
			},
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
			want: want{
				Modifiers: 1,
			},
		},
	}

	for _, c := range cases {
		circuit := &ir.Circuit{
			Ops: []ir.Op{c.op},
		}

		changed, err := optimizer.SimplifyModifiers(circuit)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if changed != c.want.Changed {
			t.Errorf("%s: changed=%v, want=%v", c.name, changed, c.want.Changed)
		}

		switch op := circuit.Ops[0].(type) {
		case *ir.Gate:
			if len(op.Modifiers) != c.want.Modifiers {
				t.Errorf("%s: modifiers=%v, want length=%d", c.name, op.Modifiers, c.want.Modifiers)
			}
		case *ir.GateCall:
			if len(op.Modifiers) != c.want.Modifiers {
				t.Errorf("%s: modifiers=%v, want length=%d", c.name, op.Modifiers, c.want.Modifiers)
			}
		}
	}
}
