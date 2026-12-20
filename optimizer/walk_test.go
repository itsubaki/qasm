package optimizer_test

import (
	"testing"

	"github.com/itsubaki/qasm/executor"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/optimizer"
)

func TestOptimize_sharedScopes(t *testing.T) {
	expr := &ir.BinaryExpr{
		Operator: "+",
		Left: &ir.Identifier{
			Name: "n",
		},
		Right: &ir.Literal{
			Value: int64(1),
		},
	}

	circuit := &ir.Circuit{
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

	want := int64(6)

	before, err := ir.Clone(circuit)
	if err != nil {
		t.Fatalf("ir.Clone: %v", err)
	}

	optimized, err := optimizer.Optimize(circuit)
	if err != nil {
		t.Fatalf("optimizer.Optimize: %v", err)
	}

	got, err := executor.Execute(optimized)
	if err != nil {
		t.Fatalf("executor.Execute: %v", err)
	}

	if got.Variables["result"] != want {
		t.Errorf("got=%v, want=%v", got.Variables["result"], want)
	}

	if !ir.Equal(circuit, before) {
		t.Error("shared input was modified")
	}
}
