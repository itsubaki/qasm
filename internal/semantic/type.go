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
	wordBit   bool
}

// Captured dimensions can be unknown when only #dim was declared.
func (e checker) capturedSize(x ir.Expr) (int, error) {
	if literal, ok := x.(*ir.Literal); ok && literal.Value == int64(value.Unsized) {
		return value.Unsized, nil
	}

	return e.size(x)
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
		if width, err := e.capturedSize(t.Size); err == nil && width != value.Unsized {
			result.Width = width
			result.DynamicWidth = false
		}
	}

	if t.Kind == "array" {
		result.element = t.Element
		result.rank = e.arrayRank(t)

		// Preserve trailing axes of partial slices even when only #dim is known.
		if result.rank > 0 {
			result.shape = make([]int, result.rank)
		}

		for i := range result.shape {
			result.shape[i] = value.Unsized
			if i >= len(t.Dimensions) || !e.constantExpr(t.Dimensions[i]) {
				continue
			}

			if size, err := e.capturedSize(t.Dimensions[i]); err == nil {
				result.shape[i] = size
			}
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

	rank, err := e.capturedSize(t.Rank)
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

// Array elements retain the distinction between omitted and explicit
// precision, even for angles with a default arithmetic width.
func (e checker) elementType(t ir.Type) value.Type {
	if t.Size == nil {
		return value.Type{
			Kind:  t.Kind,
			Width: value.Unsized,
		}
	}

	return e.declared(t).Type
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
	if t, ok := e.types[expr]; ok {
		return t, nil
	}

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
	case *ir.HardwareQubit:
		return e.declared(ir.Type{Kind: "qubit"}), nil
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

		if operand.Kind == "qubit" {
			return inferredType{}, fmt.Errorf("unexpected qubit operand for %s", x.Operator)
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

	return e.binaryResult(op, left, rhs)
}

func (e checker) binaryResult(op string, left inferredType, rhs ir.Expr) (inferredType, error) {
	right, err := e.expressionType(rhs)
	if err != nil {
		return inferredType{}, err
	}

	a := value.Operand{Type: left.operandType()}
	b := value.Operand{Type: right.operandType()}
	if a.Type.Kind == "qubit" || b.Type.Kind == "qubit" {
		return inferredType{}, fmt.Errorf("unexpected qubit operand for %s", op)
	}

	// A known array is invalid even if the other operand is unresolved.
	if (a.Type.Kind == "" || b.Type.Kind == "") && a.Type.Kind != "array" && b.Type.Kind != "array" {
		return inferredType{}, nil
	}

	if op == "**" && e.constantExpr(rhs) && !e.needsShape(rhs) {
		b.Constant, _ = e.Eval(rhs)
	}

	result, err := value.BinaryType(op, a, b)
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

// Check known array extents and implicit bit conversions.
// Measurements have a separate shape check against the quantum operand.
func (e checker) checkConversion(dst inferredType, expr ir.Expr) error {
	if expr == nil || dst.Kind == "" || dst.Kind == "qubit" {
		return nil
	}

	if m, ok := expr.(*ir.MeasureExpr); ok {
		return e.checkMeasurement(dst, m)
	}

	src, err := e.expressionType(expr)
	if err != nil {
		return err
	}

	if src.Kind == "qubit" {
		return fmt.Errorf("expected a number, got qubit")
	}

	if src.Kind == "" || (src.Kind == "array" && src.element == nil) {
		// Array literals are checked against the destination during initialization.
		return nil
	}

	if dst.element != nil && src.element != nil {
		if !e.elementType(*dst.element).MatchesElement(e.elementType(*src.element)) {
			return fmt.Errorf("array element type or width mismatch")
		}

		if dst.rank != value.Unsized && src.rank != value.Unsized && (dst.rank != src.rank || !sameExtents(dst, src)) {
			return fmt.Errorf("array assignment size mismatch")
		}

		return nil
	}

	from, to := src.operandType(), dst.operandType()
	if dst.element != nil && (!to.BitVector() || !from.BitVector()) {
		return fmt.Errorf("expected array assignment")
	}

	if from.Kind == "array" {
		return fmt.Errorf("expected scalar %s, unexpected array operand", to.Kind)
	}

	if to.Kind != "bit" && from.Kind != "bit" {
		return nil
	}

	return value.CheckCast(from, to)
}

// Compare only known axes. A bit register can also represent the
// final axis of a scalar-bit array in an explicit cast.
func sameExtents(a, b inferredType) bool {
	for i := 0; i < min(a.rank, b.rank); i++ {
		if differentSizes(a.extent(i), b.extent(i)) {
			return false
		}
	}

	return true
}

func differentSizes(a, b int) bool {
	return a != value.Unsized && b != value.Unsized && a != b
}

func (e checker) checkCast(cast *ir.CastExpr) error {
	dst := e.declared(cast.Type)
	src, err := e.expressionType(cast.Value)
	if err != nil || src.Kind == "" {
		return err
	}

	if src.Kind == "qubit" {
		return fmt.Errorf("expected a number, got qubit")
	}

	if dst.element != nil {
		if src.BitVector() && dst.operandType().BitVector() {
			return value.CheckCast(src.Type, dst.operandType())
		}

		if src.Kind != "array" {
			return fmt.Errorf("expected array initializer, got %s", src.Kind)
		}

		if src.element == nil || src.rank == value.Unsized {
			return nil
		}

		from, to := e.declared(*src.element).Type, e.declared(*dst.element).Type
		if err := value.CheckArrayCast(from, src.rank, to, dst.rank); err != nil {
			return err
		}

		if !sameExtents(src, dst) {
			return fmt.Errorf("array size mismatch")
		}

		switch {
		case src.rank == dst.rank:
			return value.CheckCast(from, to)
		case src.rank > dst.rank:
			if differentSizes(src.extent(dst.rank), to.Width) {
				return fmt.Errorf("bit array size mismatch")
			}
		case dst.rank > src.rank:
			if differentSizes(dst.extent(src.rank), from.Width) {
				return fmt.Errorf("array size mismatch")
			}
		}

		return nil
	}

	if dst.BitVector() {
		if err := e.checkBitOperand(cast.Value); err != nil {
			return err
		}
	}

	if src.operandType().Kind == "array" {
		return fmt.Errorf("expected scalar, got array")
	}

	if dst.UnsizedInteger() && src.operandType().BitVector() {
		return fmt.Errorf("bit register cast requires an explicit %s width", dst.Kind)
	}

	if err := value.CheckAngleCast(src.operandType(), dst.Type); err != nil {
		return err
	}

	return value.CheckCast(src.operandType(), dst.Type)
}
