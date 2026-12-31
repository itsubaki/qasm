// Package exprtext formats IR expressions for diagnostics and circuit labels.
package exprtext

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Values holds substitutions for individual expression occurrences.
type Values map[ir.Expr]any

// Reference names a wire or a selection whose value is unknown.
type Reference string

// Text formats an expression using its original identifiers.
func Text(expr ir.Expr) string {
	return Values(nil).Text(expr)
}

func literal(v any) string {
	switch n := v.(type) {
	case Reference:
		return string(n)
	case *angle.Angle:
		return fmt.Sprintf("angle[%d](%q)", n.Bits, n.BitString())
	case value.Bit:
		return fmt.Sprintf("bit(%t)", n)
	case []bool:
		var bits strings.Builder
		bits.WriteByte('"')
		for _, bit := range n {
			if bit {
				bits.WriteByte('1')
			} else {
				bits.WriteByte('0')
			}
		}
		bits.WriteByte('"')
		return bits.String()
	}

	text := Text(&ir.Literal{Value: value.Unwrap(v)})
	typ := value.OperandOf(v)
	if typ.Width > 0 && (typ.Kind == "uint" || typ.Kind == "int") {
		return fmt.Sprintf("%s[%d](%s)", typ.Kind, typ.Width, text)
	}

	if typ.Kind == "uint" {
		return "uint(" + text + ")"
	}

	if strings.HasPrefix(text, "-") {
		return "(" + text + ")"
	}

	return text
}

func (r Values) List(exprs []ir.Expr) string {
	parts := make([]string, len(exprs))
	for i, expr := range exprs {
		parts[i] = r.Text(expr)
	}

	return strings.Join(parts, ",")
}

func (r Values) typeText(t ir.Type) string {
	if t.Kind == "array" && t.Element != nil {
		return "array[" + r.typeText(*t.Element) + "," + r.List(t.Dimensions) + "]"
	}

	if t.Size != nil {
		return t.Kind + "[" + r.Text(t.Size) + "]"
	}

	return t.Kind
}

func (r Values) Text(expr ir.Expr) string {
	if v, ok := r[expr]; ok {
		return literal(v)
	}

	switch expr := expr.(type) {
	case nil:
		return ""
	case *ir.Literal:
		if expr.Kind == "bitstring" {
			return strconv.Quote(fmt.Sprint(expr.Value))
		}

		if n, ok := expr.Value.(float64); ok {
			text := strconv.FormatFloat(n, 'g', -1, 64)
			if !strings.ContainsAny(text, ".eE") {
				text += ".0"
			}

			return text
		}

		return fmt.Sprint(expr.Value)
	case *ir.Identifier:
		return expr.Name
	case *ir.UnaryExpr:
		text := r.Text(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			text = "(" + text + ")"
		}

		return expr.Operator + text
	case *ir.BinaryExpr:
		left, right := r.Text(expr.Left), r.Text(expr.Right)
		_, binary := expr.Left.(*ir.BinaryExpr)
		_, unary := expr.Left.(*ir.UnaryExpr)
		if binary || (unary && expr.Operator == "**") {
			left = "(" + left + ")"
		}

		switch expr.Right.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			right = "(" + right + ")"
		}

		return left + expr.Operator + right
	case *ir.IndexExpr:
		base := r.Text(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			base = "(" + base + ")"
		}

		return base + "[" + r.List(expr.Indices) + "]"
	case *ir.RangeExpr:
		step := ""
		if expr.Step != nil {
			step = r.Text(expr.Step) + ":"
		}

		return r.Text(expr.Start) + ":" + step + r.Text(expr.Stop)
	case *ir.SetExpr:
		return "{" + r.List(expr.Values) + "}"
	case *ir.ArrayExpr:
		return "{" + r.List(expr.Values) + "}"
	case *ir.HardwareQubit:
		return fmt.Sprintf("$%d", expr.Index)
	case *ir.CastExpr:
		return r.typeText(expr.Type) + "(" + r.Text(expr.Value) + ")"
	case *ir.CallExpr:
		return expr.Name + "(" + r.List(expr.Args) + ")"
	case *ir.MeasureExpr:
		return "measure " + r.Text(expr.Operand)
	case *ir.ConcatExpr:
		var parts []string
		for _, part := range expr.Values {
			parts = append(parts, r.Text(part))
		}

		return strings.Join(parts, "++")
	default:
		return "?"
	}
}
