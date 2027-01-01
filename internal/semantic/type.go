package semantic

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// inferredType keeps expression widths separate from array shape and storage.
// A temporary bit view can be indexed but cannot back an array parameter.
type inferredType struct {
	value.Type
	element   *ir.Type
	rank      int
	shape     []int
	temporary bool
}

func (e checker) declared(t ir.Type) inferredType {
	result := inferredType{
		Type: value.Type{
			Kind:         t.Kind,
			Width:        value.Unsized,
			DynamicWidth: t.Size != nil,
		},
	}

	if t.Size != nil && e.constantExpr(t.Size) {
		if width, err := e.size(t.Size); err == nil && width != value.Unsized {
			result.Width = width
			result.DynamicWidth = false
		}
	}

	if t.Kind == "array" {
		result.element = t.Element
		result.rank = e.arrayRank(t)
		for _, dim := range t.Dimensions {
			n := value.Unsized
			if e.constantExpr(dim) {
				if size, err := e.size(dim); err == nil {
					n = size
				}
			}

			result.shape = append(result.shape, n)
		}
	}

	// An omitted angle width still contributes its default precision
	// to an integer quotient.
	if t.Kind == "angle" && t.Size == nil {
		result.Width = value.DefaultAngleWidth
	}

	return result
}

func (e checker) arrayRank(t ir.Type) int {
	if t.Rank == nil {
		return len(t.Dimensions)
	}

	if !e.constantExpr(t.Rank) {
		return value.Unsized
	}

	rank, err := e.size(t.Rank)
	if err != nil {
		return value.Unsized
	}

	return rank
}

func (t inferredType) extent(axis int) int {
	if t.Kind == "array" {
		if axis >= len(t.shape) {
			return value.Unsized
		}

		return t.shape[axis]
	}

	if t.BitVector() || t.Kind == "qubit" {
		return t.Width
	}

	return value.Unsized
}

// Operators read scalar bit rows as vectors. Indexing and array arguments
// still use the original shape and reference category.
func (t inferredType) operandType() value.Type {
	if t.element != nil && value.IsBitArray(t.rank, t.element.Kind, t.element.Size != nil) {
		return vector("bit", t.extent(0))
	}

	return t.Type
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
			return e.declared(sym.Type), nil
		}
	case *ir.ConcatExpr:
		var width int
		for _, item := range x.Values {
			t, err := e.expressionType(item)
			if err != nil {
				return inferredType{}, err
			}

			if t.DynamicWidth || t.Kind == "" {
				width = value.Unsized
				break
			}

			width += max(1, t.Width)
		}

		return inferredType{Type: vector("qubit", width)}, nil
	case *ir.CastExpr:
		return e.declared(x.Type), nil
	case *ir.IndexExpr:
		return e.indexedType(x)
	case *ir.CallExpr:
		sym, defined := e.Lookup(x.Name)
		if !defined {
			if x.Name == "sizeof" {
				return e.declared(ir.Type{Kind: "uint"}), nil
			}

			if value.IsBitBuiltin(x.Name) {
				args := make([]value.Type, len(x.Args))
				for i, arg := range x.Args {
					t, err := e.expressionType(arg)
					if err != nil {
						return inferredType{}, err
					}

					args[i] = t.operandType()
				}

				t, err := value.BitBuiltinType(x.Name, args)
				return computed(t), err
			}

			if x.Name == "mod" && len(x.Args) == 2 {
				return e.binaryType("mod", x.Args[0], x.Args[1])
			}

			return e.declared(ir.Type{Kind: "float"}), nil
		}

		if sym.Function != nil {
			if sym.Function.ReturnType == nil {
				return e.declared(ir.Type{Kind: "void"}), nil
			}

			return e.declared(*sym.Function.ReturnType), nil
		}
	case *ir.UnaryExpr:
		operand, err := e.expressionType(x.Value)
		if err != nil || operand.Kind == "" {
			return operand, err
		}

		result, err := value.UnaryType(x.Operator, operand.operandType())
		return computed(result), err
	case *ir.BinaryExpr:
		return e.binaryType(x.Operator, x.Left, x.Right)
	case *ir.MeasureExpr:
		return inferredType{Type: scalarBit()}, nil
	case *ir.ArrayExpr, *ir.SetExpr:
		return e.declared(ir.Type{Kind: "array"}), nil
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

	b := value.Operand{Type: right.operandType()}
	if op == "**" && e.constantExpr(rhs) && !e.needsShape(rhs) {
		b.Constant, _ = e.Eval(rhs)
	}

	result, err := value.BinaryType(op, value.Operand{Type: left.operandType()}, b)
	return computed(result), err
}

// Integer literals can take their width from the context. An integer
// declared without a width remains distinct from every sized integer.
func (e checker) checkBitOperand(expr ir.Expr) error {
	if _, literal := expr.(*ir.Literal); literal {
		return nil
	}

	src, err := e.expressionType(expr)
	if err != nil {
		return err
	}

	if src.UnsizedInteger() {
		return fmt.Errorf("bit operation requires an explicit %s width", src.Kind)
	}

	return nil
}

func (e checker) checkBitOperation(op string, left, right ir.Expr) error {
	switch op {
	case "<<", ">>", "<<=", ">>=":
		return e.checkBitOperand(left)
	case "&", "|", "^", "&=", "|=", "^=":
		if err := e.checkBitOperand(left); err != nil {
			return err
		}

		return e.checkBitOperand(right)
	}

	return nil
}

// Check implicit bit conversions only when both types are known.
// Measurements have a separate shape check against the quantum operand.
func (e checker) checkConversion(dst value.Type, expr ir.Expr) error {
	if expr == nil || dst.Kind == "" || dst.Kind == "array" || dst.Kind == "qubit" {
		return nil
	}

	if _, ok := expr.(*ir.MeasureExpr); ok {
		return nil
	}

	src, err := e.expressionType(expr)
	if err != nil {
		return err
	}

	if dst.Kind != "bit" && src.Kind != "bit" {
		return nil
	}

	return value.CheckCast(src.operandType(), dst)
}

func (e checker) checkCast(cast *ir.CastExpr) error {
	dst := e.declared(cast.Type)
	if dst.element != nil {
		src, err := e.expressionType(cast.Value)
		if err != nil || src.element == nil || src.rank == value.Unsized {
			return err
		}

		from, to := e.declared(*src.element).Type, e.declared(*dst.element).Type
		if err := value.CheckArrayCast(from, src.rank, to, dst.rank); err != nil {
			return err
		}

		if src.rank == dst.rank {
			return value.CheckCast(from, to)
		}

		return nil
	}

	if dst.BitVector() {
		if err := e.checkBitOperand(cast.Value); err != nil {
			return err
		}
	}

	src, err := e.expressionType(cast.Value)
	if err != nil {
		return err
	}

	if dst.UnsizedInteger() && src.operandType().BitVector() {
		return fmt.Errorf("bit register cast requires an explicit %s width", dst.Kind)
	}

	if err := value.CheckAngleCast(src.operandType(), dst.Type); err != nil {
		return err
	}

	return value.CheckCast(src.operandType(), dst.Type)
}
