package optimizer_test

import (
	"testing"

	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestOptimize_sharedScopes(t *testing.T) {
	cases := []struct {
		name   string
		source func() *ir.Circuit
		want   int64
	}{
		{
			name: "sharedExpression",
			source: func() *ir.Circuit {
				expr := &ir.BinaryExpr{
					Operator: "+",
					Left: &ir.Identifier{
						Name: "n",
					},
					Right: &ir.Literal{
						Value: int64(1),
					},
				}

				return &ir.Circuit{
					Ops: []ir.Op{
						&ir.Declaration{
							Name: "n",
							Type: ir.Type{
								Kind: "int",
							},
							Value: &ir.Literal{
								Value: int64(2),
							},
							Constant: true,
						},
						&ir.Declaration{
							Name: "result",
							Type: ir.Type{
								Kind: "int",
							},
							Value: expr,
						},
						&ir.Block{
							Body: []ir.Op{
								&ir.Declaration{
									Name: "n",
									Type: ir.Type{
										Kind: "int",
									},
									Value: &ir.Literal{
										Value: int64(5),
									},
									Constant: true,
								},
								&ir.Assignment{
									Target: &ir.Identifier{
										Name: "result",
									},
									Operator: "=",
									Value:    expr,
								},
							},
						},
					},
				}
			},
			want: 6,
		},
	}

	for _, c := range cases {
		circuit := c.source()
		before, err := ir.Clone(circuit)
		if err != nil {
			t.Fatal(err)
		}

		optimized, err := optimizer.Optimize(circuit)
		if err != nil {
			t.Fatal(err)
		}

		got, err := executor.Execute(optimized)
		if err != nil {
			t.Fatal(err)
		}

		if got.Variables["result"] != c.want {
			t.Errorf("%s: got=%v, want=%v", c.name, got.Variables["result"], c.want)
		}

		if !ir.Equal(circuit, before) {
			t.Errorf("%s: shared input was modified", c.name)
		}
	}
}
