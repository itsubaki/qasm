package svg

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/internal/resolver"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func modifiedName(gate *ir.Gate, name string) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		switch mod.Kind {
		case ir.Inv:
			b.WriteString("inv @ ")
		case ir.Pow:
			fmt.Fprintf(&b, "pow(%g) @ ", mod.Power)
		}
	}

	b.WriteString(name)
	return b.String()
}

type bindings map[string]any

func (r bindings) phaseText(gate *ir.GateCall) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		b.WriteString(string(mod.Kind))
		if mod.Argument != nil {
			b.WriteByte('(')
			b.WriteString(r.expressionText(mod.Argument))
			b.WriteByte(')')
		}

		b.WriteByte('@')
	}

	b.WriteString("gphase(")
	b.WriteString(r.expressionList(gate.Params))
	b.WriteByte(')')
	return b.String()
}

func (r bindings) expressionList(exprs []ir.Expr) string {
	parts := make([]string, len(exprs))
	for i, expr := range exprs {
		parts[i] = r.expressionText(expr)
	}

	return strings.Join(parts, ",")
}

func (r bindings) typeText(t ir.Type) string {
	if t.Kind == "array" && t.Element != nil {
		return "array[" + r.typeText(*t.Element) + "," + r.expressionList(t.Dimensions) + "]"
	}

	if t.Size != nil {
		return t.Kind + "[" + r.expressionText(t.Size) + "]"
	}

	return t.Kind
}

func (r bindings) expressionText(expr ir.Expr) string {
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
		if v, ok := r[expr.Name]; ok {
			switch n := v.(type) {
			case *angle.Angle:
				return fmt.Sprintf("angle[%d](%q)", n.Bits, n.BitString)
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

			text := r.expressionText(&ir.Literal{Value: value.Unwrap(v)})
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

		return expr.Name
	case *ir.UnaryExpr:
		text := r.expressionText(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			text = "(" + text + ")"
		}

		return expr.Operator + text
	case *ir.BinaryExpr:
		left, right := r.expressionText(expr.Left), r.expressionText(expr.Right)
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
		base := r.expressionText(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			base = "(" + base + ")"
		}

		return base + "[" + r.expressionList(expr.Indices) + "]"
	case *ir.RangeExpr:
		step := ""
		if expr.Step != nil {
			step = r.expressionText(expr.Step) + ":"
		}

		return r.expressionText(expr.Start) + ":" + step + r.expressionText(expr.Stop)
	case *ir.SetExpr:
		return "{" + r.expressionList(expr.Values) + "}"
	case *ir.ArrayExpr:
		return "{" + r.expressionList(expr.Values) + "}"
	case *ir.HardwareQubit:
		return fmt.Sprintf("$%d", expr.Index)
	case *ir.CastExpr:
		return r.typeText(expr.Type) + "(" + r.expressionText(expr.Value) + ")"
	case *ir.CallExpr:
		return expr.Name + "(" + r.expressionList(expr.Args) + ")"
	case *ir.MeasureExpr:
		return "measure " + r.expressionText(expr.Operand)
	case *ir.ConcatExpr:
		var parts []string
		for _, part := range expr.Values {
			parts = append(parts, r.expressionText(part))
		}

		return strings.Join(parts, "++")
	default:
		return "?"
	}
}

func subroutineLabel(op *resolver.Subroutine) string {
	if len(op.Params) == 0 {
		return op.Name
	}

	return op.Name + "(" + bindings(op.Values).expressionList(op.Params) + ")"
}

func phaseLabel(p resolver.Phase) string {
	if p.Source != nil {
		return bindings(p.Values).phaseText(p.Source)
	}

	return modifiedName(p.Gate, p.Gate.Name) + numericParams(p.Gate)
}
