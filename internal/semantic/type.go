package semantic

import (
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// inferredType keeps expression widths separate from array shape and storage.
// A temporary bit view can be indexed but cannot back an array parameter.
type inferredType struct {
	value.Type
	array     *ir.Type
	temporary bool
}

func declared(t ir.Type) inferredType {
	result := inferredType{
		Type: value.Type{
			Kind:         t.Kind,
			Width:        value.Unsized,
			DynamicWidth: t.Size != nil,
		},
	}

	if t.Kind == "array" {
		result.array = &t
	}

	// An omitted angle width still contributes its default precision
	// to an integer quotient.
	if t.Kind == "angle" && t.Size == nil {
		result.Width = value.DefaultAngleWidth
	}

	return result
}

// Computed bit vectors have their own cells, detached from the source.
func computed(t value.Type) inferredType {
	return inferredType{
		Type:      t,
		temporary: t.BitVector(),
	}
}

func (t inferredType) arrayReference() bool {
	return !t.temporary && (t.Kind == "" || t.Kind == "array" || t.BitVector())
}

// Switch subjects, array arguments and subscripts share one inference path.
// Preserve a possible integer result when the exponent is unknown.
func (e checker) expressionType(expr ir.Expr) (inferredType, error) {
	switch x := expr.(type) {
	case *ir.Literal:
		v, err := value.Literal(x.Kind, x.Value)
		if err != nil {
			return inferredType{}, err
		}

		kind, width := value.OperandType(v)
		return inferredType{
			Type: value.Type{
				Kind:  kind,
				Width: width,
			},
		}, nil
	case *ir.Identifier:
		if sym, ok := e.Lookup(x.Name); ok {
			return declared(sym.Type), nil
		}
	case *ir.CastExpr:
		return declared(x.Type), nil
	case *ir.IndexExpr:
		return e.indexedType(x)
	case *ir.CallExpr:
		sym, defined := e.Lookup(x.Name)
		if !defined {
			if x.Name == "mod" && len(x.Args) == 2 {
				return e.binaryType("mod", x.Args[0], x.Args[1])
			}

			return declared(ir.Type{Kind: "float"}), nil
		}

		if sym.Function != nil {
			if sym.Function.ReturnType == nil {
				return declared(ir.Type{Kind: "void"}), nil
			}

			return declared(*sym.Function.ReturnType), nil
		}
	case *ir.UnaryExpr:
		operand, err := e.expressionType(x.Value)
		if err != nil || operand.Kind == "" {
			return operand, err
		}

		result, err := value.UnaryType(x.Operator, operand.Type)
		return computed(result), err
	case *ir.BinaryExpr:
		return e.binaryType(x.Operator, x.Left, x.Right)
	case *ir.MeasureExpr:
		return inferredType{Type: scalarBit()}, nil
	case *ir.ArrayExpr, *ir.SetExpr:
		return declared(ir.Type{Kind: "array"}), nil
	}

	return inferredType{}, nil
}

func (e checker) binaryType(op string, lhs, rhs ir.Expr) (inferredType, error) {
	left, err := e.expressionType(lhs)
	if err != nil {
		return inferredType{}, err
	}

	right, err := e.expressionType(rhs)
	if err != nil {
		return inferredType{}, err
	}

	if left.Kind == "" || right.Kind == "" {
		return inferredType{}, nil
	}

	b := value.Operand{Type: right.Type}
	if op == "**" && e.constantExpr(rhs) {
		b.Constant, _ = e.Eval(rhs)
	}

	result, err := value.BinaryType(op, value.Operand{Type: left.Type}, b)
	return computed(result), err
}
