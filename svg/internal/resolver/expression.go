package resolver

import (
	"errors"
	"fmt"
	"slices"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (r *resolver) readOperand(x ir.Expr) (any, error) {
	v, err := r.eval(x)
	if err != nil {
		return nil, err
	}

	return readBits(v), nil
}

// A partially known word can prove truth, but missing bits never prove false.
func knownBoolean(v any) (bool, bool, error) {
	if isStatic(v) {
		b, err := value.Boolean(v)
		return b, err == nil, err
	}

	src, ok := v.(runtimeValue)
	if ok && src.isNonzero() {
		return true, true, nil
	}

	return false, false, nil
}

var errUnknownCondition = errors.New("runtime short-circuit evaluation is unsupported during static resolution")

func staticCondition(v any) (bool, error) {
	b, known, err := knownBoolean(v)
	if err != nil {
		return false, err
	}

	if !known {
		return false, errUnknownCondition
	}

	return b, nil
}

func binary(op string, left, right any) (any, error) {
	if !isStatic(left) || !isStatic(right) {
		return runtimeBinary(op, left, right)
	}

	return value.Binary(op, left, right)
}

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

		width, err = eval.Size(size)
		if err != nil {
			return nil, err
		}
	}

	dst := runtimeScalar(typ.Kind, width)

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

	if isStatic(number) && !dst.typ.DynamicWidth {
		return value.CastOperand(number, dst.typ.Kind, dst.typ.Width)
	}

	if err := value.CheckCast(src.scalar(), dst.scalar()); err != nil {
		return nil, err
	}

	conversion := src.typ.BitConversion(dst.typ)
	switch conversion.Kind {
	case value.ConversionTruth:
		b, known, err := knownBoolean(number)
		if err != nil || !known {
			return dst, err
		}

		if dst.typ.ScalarBit() {
			return value.Bit(b), nil
		}

		return b, nil
	case value.ConversionPreserve:
		dst.knownValue = src.knownValue
	case value.ConversionResize:
		dst.knownValue = src.resize(conversion.From, conversion.To, conversion.Signed)
		return dst.resolveBits()
	}

	return dst, nil
}

// Runtime values retain type information for validating casts but cannot
// determine a wire count or a control modifier.
type runtimeValue struct {
	typ   value.Type // For arrays this describes the element.
	array *arrayValue
	knownValue
}

func runtimeScalar(kind string, width int) runtimeValue {
	return runtimeValue{
		typ: value.Type{
			Kind:  kind,
			Width: width,
		},
	}
}

// An unknown vector width must remain distinct from a scalar bit.
func runtimeVector(width int) runtimeValue {
	v := runtimeScalar("bit", width)
	v.typ.DynamicWidth = width == value.Unsized
	return v
}

// Use the executor's default conversion to check numeric widths without
// allocating a bit register or assuming the value itself is zero.
func (v runtimeValue) validateWidth() error {
	if v.typ.Kind == "bit" || v.typ.Width == value.Unsized {
		return nil
	}

	if _, err := value.Cast(nil, v.typ.Kind, v.typ.Width); err != nil {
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

	if runtimeOperand(v).typ.Kind == "bit" {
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
		return nil, fmt.Errorf("expression %s is not a static number", exprtext.Text(expr))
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
			n := variable.load()
			if variable.substituted && isStatic(n) {
				r.record(expr, n)
			} else if variable.label != "" {
				r.record(expr, exprtext.Reference(variable.label))
			}

			return n, nil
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

		if err := value.CheckAngleCast(runtimeOperand(readBits(v)).typ, value.Type{Kind: expr.Type.Kind}); err != nil {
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
		// semantic.Check has inspected cast widths even on skipped operands.
		v, err := eval.Binary(expr, r.readOperand, staticCondition, binary)
		if err == nil && r.loopDepth > 0 && (expr.Operator == "&&" || expr.Operator == "||") && isStatic(v) {
			// A skipped operand may contain a loop name that has no binding
			// outside this iteration. Never visit it just to construct a label.
			r.record(expr, v)
		}

		return v, err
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
				row.arrayWrites = &arrayWrites{
					writes: slices.Clone(src.array.writes),
				}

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
		v, _, err := r.evalIndex(expr, &arrayRef{}, false)
		return v, err
	}

	return nil, nil
}

// Track a word slice through chained indices so negative indices continue
// to count from the end without changing the rules for ordinary registers.
func (r *resolver) evalIndex(expr *ir.IndexExpr, ref *arrayRef, hasNext bool) (any, bool, error) {
	v, word, err := r.evalReference(expr.Value, ref, true)
	if err != nil {
		return nil, false, err
	}

	src, dynamic := v.(runtimeValue)
	if dynamic && src.array != nil {
		out, err := r.indexArray(src, expr.Indices, ref)
		if err == nil && ref.base != nil && ref.base.substituted && isStatic(out) {
			r.record(expr, out)
		}

		return out, false, err
	}

	if len(expr.Indices) != 1 {
		return nil, false, fmt.Errorf("expected one register index")
	}

	src = runtimeOperand(v)
	first := src.isWord()
	if !first && !src.isBitVector() {
		return nil, false, fmt.Errorf("cannot index %s", exprtext.Text(expr.Value))
	}

	word = word || first
	if src.typ.DynamicWidth {
		result := runtimeScalar("bit", value.Unsized)
		switch expr.Indices[0].(type) {
		case *ir.RangeExpr, *ir.SetExpr:
			result = runtimeVector(value.Unsized)
		default:
			if first && hasNext {
				result = runtimeVector(1)
			}
		}

		return result, word, r.evalAll(expr.Indices)
	}

	indices, multiple, err := r.indices(expr.Indices[0], src.typ.Width)
	if err != nil {
		return nil, false, err
	}

	// An index expression can mutate the register or its containing array.
	v = ref.read(v)
	src = runtimeOperand(v)
	_, dynamic = v.(runtimeValue)
	ref.selectBits(indices)

	multiple = multiple || (first && hasNext)
	if src.bits != nil {
		return src.selectBits(indices, multiple), word, nil
	}

	if dynamic {
		width := value.Unsized
		if multiple {
			width = len(indices)
		}

		return runtimeScalar("bit", width), word, nil
	}

	if first {
		v, err = value.Cast(v, "bit", src.typ.Width)
		if err != nil {
			return nil, false, err
		}
	}

	bits := v.([]bool)
	if !multiple {
		return value.Bit(bits[indices[0]]), word, nil
	}

	return selectIndices(bits, indices), word, nil
}

func (v runtimeValue) isWord() bool {
	return (v.typ.Kind == "int" || v.typ.Kind == "uint" || v.typ.Kind == "angle") && (v.typ.DynamicWidth || v.typ.Width > 0)
}

func (r *resolver) evalAll(exprs []ir.Expr) error {
	for _, expr := range exprs {
		if _, err := r.eval(expr); err != nil {
			return err
		}
	}

	return nil
}
