package emitter

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/itsubaki/qasm/ir"
)

func number(n float64) string {
	s := strconv.FormatFloat(n, 'g', -1, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}

	return s
}

func expressions(values []ir.Expr) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = expression(v)
	}

	return strings.Join(parts, ", ")
}

func expression(value ir.Expr) string {
	switch v := value.(type) {
	case nil:
		return ""
	case *ir.Literal:
		switch n := v.Value.(type) {
		case string:
			if v.Kind == "bitstring" {
				return strconv.Quote(n)
			}

			return n
		case float64:
			if math.Signbit(n) {
				return "(" + number(n) + ")"
			}

			return number(n)
		case int64:
			// The compiler parses the magnitude before applying unary minus.
			if n == math.MinInt64 {
				return "(-9223372036854775807 - 1)"
			}

			if n < 0 {
				return fmt.Sprintf("(%d)", n)
			}
		}

		return fmt.Sprint(v.Value)
	case *ir.Identifier:
		return v.Name
	case *ir.HardwareQubit:
		return fmt.Sprintf("$%d", v.Index)
	case *ir.UnaryExpr:
		return "(" + v.Operator + expression(v.Value) + ")"
	case *ir.BinaryExpr:
		return "(" + expression(v.Left) + " " + v.Operator + " " + expression(v.Right) + ")"
	case *ir.IndexExpr:
		return expression(v.Value) + "[" + expressions(v.Indices) + "]"
	case *ir.RangeExpr:
		s := expression(v.Start) + ":"
		if v.Step != nil {
			s += expression(v.Step) + ":"
		}

		return s + expression(v.Stop)
	case *ir.ArrayExpr:
		return "{" + expressions(v.Values) + "}"
	case *ir.SetExpr:
		return "{" + expressions(v.Values) + "}"
	case *ir.ConcatExpr:
		parts := make([]string, len(v.Values))
		for i, part := range v.Values {
			parts[i] = expression(part)
		}

		return strings.Join(parts, " ++ ")
	case *ir.CallExpr:
		return v.Name + "(" + expressions(v.Args) + ")"
	case *ir.CastExpr:
		return typeName(v.Type) + "(" + expression(v.Value) + ")"
	case *ir.MeasureExpr:
		return "measure " + expression(v.Operand)
	}

	panic("unhandled validated expression")
}

func designator(size ir.Expr) string {
	if size == nil {
		return ""
	}

	return "[" + expression(size) + "]"
}

func typeName(t ir.Type) string {
	if t.Kind == "array" {
		dims := expressions(t.Dimensions)
		if t.Rank != nil {
			dims = "#dim = " + expression(t.Rank)
		}
		return "array[" + typeName(*t.Element) + ", " + dims + "]"
	}

	if t.Element != nil {
		return t.Kind + "[" + typeName(*t.Element) + "]"
	}

	return t.Kind + designator(t.Size)
}
