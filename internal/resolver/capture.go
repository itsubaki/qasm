package resolver

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/ir"
)

// Each operation owns its substitutions. Capture the result of the actual
// read so a subscript with side effects is never evaluated a second time.
func (r *resolver) record(expr ir.Expr, v any) {
	if r.labels == nil {
		r.labels = make(exprtext.Values)
	}

	r.labels[expr] = v
}

func (r *resolver) wireName(name string) string {
	r.wireNames[name]++
	if count := r.wireNames[name]; count > 1 {
		return fmt.Sprintf("%s#%d", name, count)
	}

	return name
}

func loopSource(labels exprtext.Values, op *ir.For, i int, convert bool) string {
	var selection ir.Expr
	if set, ok := op.Iterable.(*ir.SetExpr); ok {
		selection = set.Values[i]
	} else {
		selection = &ir.IndexExpr{
			Value: op.Iterable,
			Indices: []ir.Expr{
				&ir.Literal{
					Value: int64(i),
				},
			},
		}
	}

	// Preserve both the conversion and the precedence of a set element
	// when it is substituted into a larger expression.
	_, binary := selection.(*ir.BinaryExpr)
	_, unary := selection.(*ir.UnaryExpr)
	if binary || unary || convert {
		selection = &ir.CastExpr{
			Type:  op.Type,
			Value: selection,
		}
	}

	return labels.Text(selection)
}
