package constant_test

import (
	"testing"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/ir"
)

func TestShortCircuitWidth(t *testing.T) {
	lookup := constant.Lookup(func(name string) (bool, bool) { return name == "width", true })
	for _, name := range []string{"width", "variable"} {
		cast := &ir.CastExpr{Type: ir.Type{Kind: "uint", Size: &ir.Identifier{Name: name}}, Value: &ir.Literal{Value: int64(1)}}
		expr := &ir.BinaryExpr{Operator: "&&", Left: &ir.Literal{Value: false}, Right: cast}
		want := name == "width"
		if lookup.Expr(expr) != want || (lookup.CheckCasts(nil, expr) == nil) != want {
			t.Errorf("short-circuit operand with %s: expected constant=%t", name, want)
		}
	}
}

func TestBuiltinShadow(t *testing.T) {
	for _, bound := range []bool{false, true} {
		lookup := constant.Lookup(func(string) (bool, bool) { return false, bound })
		call := &ir.CallExpr{Name: "sin", Args: []ir.Expr{&ir.Literal{Value: 0.0}}}
		if lookup.Expr(call) == bound {
			t.Errorf("sin bound=%t: wrong constant classification", bound)
		}
	}
}
