package svg

import (
	"fmt"
	"math"
	"slices"

	"github.com/itsubaki/qasm/constant"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

func (r *resolver) integer(expr ir.Expr) (int64, error) {
	number, err := r.number(expr)
	if err != nil {
		return 0, err
	}

	n, err := value.Integer(number)
	if err != nil {
		return 0, fmt.Errorf("expected a static integer: %w", err)
	}

	return n, nil
}

func (r *resolver) cast(number any, typ ir.Type) (any, error) {
	width := value.Unsized
	if typ.Size != nil {
		size, err := r.integer(typ.Size)
		if err != nil {
			return nil, err
		}

		if size < 0 || size > math.MaxInt {
			return nil, fmt.Errorf("invalid size %d", size)
		}

		width = int(size)
	}

	dst := runtimeValue{
		kind:  typ.Kind,
		width: width,
	}

	return dst.convert(number)
}

func (dst runtimeValue) convert(number any) (any, error) {
	number = readBits(number)
	src := runtimeOperand(number)
	if src.array != nil {
		return nil, fmt.Errorf("expected scalar, got array")
	}

	if err := dst.validateWidth(); err != nil {
		return nil, err
	}

	if err := value.CheckCast(src.scalar(), dst.scalar()); err != nil {
		return nil, err
	}

	if isStatic(number) && !dst.dynamicWidth {
		return value.CastOperand(number, dst.kind, dst.width)
	}

	if src.width == dst.width && (src.kind == dst.kind || src.kind == "bit" && dst.isWord() || dst.kind == "bit" && src.isWord()) {
		dst.bits = src.bits
	}

	return dst, nil
}

// Runtime values retain type information for validating casts but cannot
// determine a wire count or a control modifier.
type runtimeValue struct {
	kind         string
	width        int
	array        *arrayValue
	bits         []any // Individual known and runtime bits of a partially written word.
	dynamicWidth bool  // An explicit width whose value is not yet known.
}

// Use the executor's default conversion to check numeric widths without
// allocating a bit register or assuming the value itself is zero.
func (v runtimeValue) validateWidth() error {
	if v.kind == "bit" || v.width == value.Unsized {
		return nil
	}

	if _, err := value.Cast(nil, v.kind, v.width); err != nil {
		return err
	}

	return nil
}

func (v runtimeValue) canBeInteger() bool {
	return v.scalar().CanBeInteger()
}

func (v runtimeValue) isBitVector() bool {
	return v.scalar().BitVector()
}

func isStatic(v any) bool {
	_, dynamic := v.(runtimeValue)
	return v != nil && !dynamic
}

// Gate and builtin arguments may be numeric without being statically known.
func (r *resolver) numericArgument(expr ir.Expr) (any, error) {
	v, err := r.eval(expr)
	if err != nil {
		return nil, err
	}

	if src, ok := v.(runtimeValue); ok && src.array != nil {
		return nil, fmt.Errorf("expected a number, got array")
	}

	if runtimeOperand(v).kind == "bit" {
		return nil, fmt.Errorf("bit register is not a numeric argument")
	}

	if isStatic(v) {
		if _, err := value.Number(v); err != nil {
			return nil, err
		}
	}

	return v, nil
}

func (r *resolver) number(expr ir.Expr) (any, error) {
	v, err := r.eval(expr)
	if err == nil && !isStatic(v) {
		return nil, fmt.Errorf("expression %s is not a static number", expressionText(expr))
	}

	return v, err
}

// eval records quantum calls in evaluation order. Their return values
// are unknown because the renderer does not simulate function bodies.
func (r *resolver) eval(expr ir.Expr) (any, error) {
	switch expr := expr.(type) {
	case *ir.Literal:
		return value.Literal(expr.Kind, expr.Value)
	case *ir.Identifier:
		v, ok := r.values[expr.Name]
		if variable, mutable := v.(*variable); mutable {
			return variable.load(), nil
		}

		if !ok && len(r.registers[expr.Name].qubits) > 0 {
			return nil, fmt.Errorf("expected a number, got qubit %q", expr.Name)
		}

		return v, nil
	case *ir.HardwareQubit, *ir.ConcatExpr:
		return nil, fmt.Errorf("expected a number, got quantum operand")
	case *ir.CastExpr:
		if err := constant.Lookup(r.lookupConstant).CheckWidth(expr.Type, nil); err != nil {
			return nil, err
		}

		if expr.Type.Kind == "array" {
			return r.arrayValue(expr.Type, expr.Value, false, true)
		}

		v, err := r.eval(expr.Value)
		if err != nil {
			return nil, err
		}

		return r.cast(v, expr.Type)
	case *ir.UnaryExpr:
		v, err := r.eval(expr.Value)
		if err != nil {
			return nil, err
		}

		v = readBits(v)
		if !isStatic(v) {
			return runtimeUnary(expr.Operator, runtimeOperand(v))
		}

		return value.Unary(expr.Operator, v)
	case *ir.BinaryExpr:
		left, err := r.eval(expr.Left)
		if err != nil {
			return nil, err
		}

		left = readBits(left)
		if expr.Operator == "&&" || expr.Operator == "||" {
			if !isStatic(left) {
				return nil, fmt.Errorf("runtime short-circuit evaluation is unsupported in SVG")
			}

			condition, err := value.Boolean(left)
			if err != nil {
				return nil, err
			}

			if expr.Operator == "&&" && !condition || expr.Operator == "||" && condition {
				return condition, constant.Lookup(r.lookupConstant).CheckCasts(r.arraySize, expr.Right)
			}
		}

		right, err := r.eval(expr.Right)
		if err != nil {
			return nil, err
		}

		right = readBits(right)
		if !isStatic(left) || !isStatic(right) {
			return runtimeBinary(expr.Operator, left, right)
		}

		return value.Binary(expr.Operator, left, right)
	case *ir.CallExpr:
		return r.call(expr, true)
	case *ir.ArrayExpr:
		items := make([]any, len(expr.Values))
		for i, expr := range expr.Values {
			v, err := r.eval(expr)
			if err != nil {
				return nil, err
			}

			if src, ok := v.(runtimeValue); ok && src.array != nil {
				row := *src.array
				row.arrayWrites = &arrayWrites{writes: slices.Clone(src.array.writes)}
				src.array = &row
				v = src
			}

			items[i] = v
		}

		return items, nil
	case *ir.SetExpr:
		return nil, r.evalAll(expr.Values)
	case *ir.RangeExpr:
		return nil, r.evalAll([]ir.Expr{
			expr.Start,
			expr.Step,
			expr.Stop,
		})
	case *ir.IndexExpr:
		v, _, err := r.evalIndex(expr, nil)
		return v, err
	}

	return nil, nil
}

// Track a word slice through chained indices so negative indices continue
// to count from the end without changing the rules for ordinary registers.
func (r *resolver) evalIndex(expr *ir.IndexExpr, ref *arrayRef) (any, bool, error) {
	var v any
	var word bool
	var err error
	if parent, ok := expr.Value.(*ir.IndexExpr); ok {
		v, word, err = r.evalIndex(parent, ref)
	} else {
		v, err = r.eval(expr.Value)
	}

	if err != nil {
		return nil, false, err
	}

	src, dynamic := v.(runtimeValue)
	if dynamic && src.array != nil {
		if ref != nil && src.kind == "bit" && ref.source.array == nil {
			ref.source = src
		}

		out, err := r.indexArray(src, expr.Indices, ref)
		return out, false, err
	}

	if len(expr.Indices) != 1 {
		return nil, false, fmt.Errorf("expected one register index")
	}

	src = runtimeOperand(v)
	first := src.isWord()
	if !first && !src.isBitVector() {
		return nil, false, fmt.Errorf("cannot index %s", expressionText(expr.Value))
	}

	word = word || first
	if src.dynamicWidth {
		return runtimeValue{
			kind:         "bit",
			width:        value.Unsized,
			dynamicWidth: true,
		}, word, r.evalAll(expr.Indices)
	}

	indices, multiple, err := r.indices(expr.Indices[0], src.width, word)
	if err != nil {
		return nil, false, err
	}

	if ref != nil && !word {
		if ref.bits != nil {
			next := make([]int64, len(indices))
			for i, n := range indices {
				next[i] = ref.bits[n]
			}

			ref.bits = next
		} else {
			ref.bits = indices
		}
	}

	multiple = multiple || first
	if src.bits != nil {
		return selectBits(src.bits, indices, multiple), word, nil
	}

	if dynamic {
		width := value.Unsized
		if multiple {
			width = len(indices)
		}

		return runtimeValue{
			kind:  "bit",
			width: width,
		}, word, nil
	}

	if first {
		v, err = value.Cast(v, "bit", src.width)
		if err != nil {
			return nil, false, err
		}
	}

	bits := v.([]bool)
	if !multiple {
		return value.Bit(bits[indices[0]]), word, nil
	}

	result := make([]bool, len(indices))
	for i, index := range indices {
		result[i] = bits[index]
	}

	return result, word, nil
}

func (v runtimeValue) isWord() bool {
	return (v.kind == "int" || v.kind == "uint" || v.kind == "angle") && (v.dynamicWidth || v.width > 0)
}

func (r *resolver) evalAll(exprs []ir.Expr) error {
	for _, expr := range exprs {
		if _, err := r.eval(expr); err != nil {
			return err
		}
	}

	return nil
}
