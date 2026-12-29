package svg

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/itsubaki/qasm/ir"
)

func gateName(gate *ir.Gate, name string) string {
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

func phaseText(gate *ir.GateCall) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		b.WriteString(string(mod.Kind))
		if mod.Argument != nil {
			b.WriteByte('(')
			b.WriteString(expressionText(mod.Argument))
			b.WriteByte(')')
		}

		b.WriteByte('@')
	}

	b.WriteString("gphase(")
	b.WriteString(expressionList(gate.Params))
	b.WriteByte(')')
	return b.String()
}

func expressionList(exprs []ir.Expr) string {
	parts := make([]string, len(exprs))
	for i, expr := range exprs {
		parts[i] = expressionText(expr)
	}

	return strings.Join(parts, ",")
}

func typeText(t ir.Type) string {
	if t.Kind == "array" && t.Element != nil {
		return "array[" + typeText(*t.Element) + "," + expressionList(t.Dimensions) + "]"
	}

	if t.Size != nil {
		return t.Kind + "[" + expressionText(t.Size) + "]"
	}

	return t.Kind
}

func expressionText(expr ir.Expr) string {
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
		text := expressionText(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			text = "(" + text + ")"
		}

		return expr.Operator + text
	case *ir.BinaryExpr:
		left, right := expressionText(expr.Left), expressionText(expr.Right)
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
		base := expressionText(expr.Value)
		switch expr.Value.(type) {
		case *ir.BinaryExpr, *ir.UnaryExpr:
			base = "(" + base + ")"
		}

		return base + "[" + expressionList(expr.Indices) + "]"
	case *ir.RangeExpr:
		step := ""
		if expr.Step != nil {
			step = expressionText(expr.Step) + ":"
		}

		return expressionText(expr.Start) + ":" + step + expressionText(expr.Stop)
	case *ir.SetExpr:
		return "{" + expressionList(expr.Values) + "}"
	case *ir.ArrayExpr:
		return "{" + expressionList(expr.Values) + "}"
	case *ir.HardwareQubit:
		return fmt.Sprintf("$%d", expr.Index)
	case *ir.CastExpr:
		return typeText(expr.Type) + "(" + expressionText(expr.Value) + ")"
	case *ir.CallExpr:
		return expr.Name + "(" + expressionList(expr.Args) + ")"
	case *ir.MeasureExpr:
		return "measure " + expressionText(expr.Operand)
	case *ir.ConcatExpr:
		var parts []string
		for _, part := range expr.Values {
			parts = append(parts, expressionText(part))
		}

		return strings.Join(parts, "++")
	default:
		return "?"
	}
}
