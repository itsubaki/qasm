package executor

import (
	"fmt"
	"reflect"

	"github.com/itsubaki/qasm/angle"
	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (e *executor) size(expr ir.Expr) (int, error) {
	value, err := e.expr(expr)
	if err != nil {
		return 0, err
	}

	n, err := integer(value)
	if err != nil {
		return 0, err
	}

	return eval.Size(n)
}

func (e *executor) resolveType(typ ir.Type) (ir.Type, error) {
	if typ.Size != nil {
		size, err := e.size(typ.Size)
		if err != nil {
			return ir.Type{}, err
		}

		typ.Size = &ir.Literal{
			Value: int64(size),
		}
	}

	if typ.Element != nil {
		element, err := e.resolveType(*typ.Element)
		if err != nil {
			return ir.Type{}, err
		}

		typ.Element = &element
	}

	dimensions := make([]ir.Expr, len(typ.Dimensions))
	for i, expr := range typ.Dimensions {
		size, err := e.size(expr)
		if err != nil {
			return ir.Type{}, err
		}

		dimensions[i] = &ir.Literal{
			Value: int64(size),
		}
	}

	typ.Dimensions = dimensions
	return typ, nil
}

func (e *executor) cast(val any, typ ir.Type) (any, error) {
	return e.convert(val, typ, false)
}

func (e *executor) convert(val any, typ ir.Type, explicit bool) (any, error) {
	if phase, ok := val.(*angle.Angle); ok {
		if phase == nil {
			return nil, fmt.Errorf("nil angle")
		}

		if typ.Kind == "angle" {
			// An input with the declared precision can pass through Cast unchanged.
			owned := *phase
			val = &owned
		}
	}

	if typ.Kind == "array" {
		if _, ok := val.(*array); !ok {
			val = read(val)
		}

		var values []any
		switch val := val.(type) {
		case nil:
		case []any:
			// Only an omitted initializer may request zero-filled storage.
			for i, item := range val {
				if item == nil {
					return nil, fmt.Errorf("nil array element at index %d", i)
				}
			}

			values = val
		case []bool:
			if !isBitArray(typ) {
				return nil, fmt.Errorf("expected array, got %T", val)
			}

			for _, bit := range val {
				values = append(values, bit)
			}
		case *array:
			if explicit {
				if err := e.checkCastShape(typ, val.typ); err != nil {
					return nil, err
				}
			} else if err := checkArrayType(typ, val.typ); err != nil {
				return nil, err
			}

			for _, item := range val.items {
				values = append(values, item.value)
			}
		default:
			return nil, fmt.Errorf("expected array, got %T", val)
		}

		if len(typ.Dimensions) == 0 || typ.Element == nil {
			return nil, fmt.Errorf("array requires dimensions and element type")
		}

		size, err := e.size(typ.Dimensions[0])
		if err != nil {
			return nil, err
		}

		if val != nil && len(values) != size {
			return nil, fmt.Errorf("array size mismatch: got=%d, want=%d", len(values), size)
		}

		element := *typ.Element
		if len(typ.Dimensions) > 1 {
			element = typ
			element.Dimensions = typ.Dimensions[1:]
		}

		items := make([]*binding, size)
		for i := range size {
			var item any
			if val != nil {
				item = values[i]
			}

			value, err := e.convert(item, element, explicit)
			if err != nil {
				return nil, err
			}

			if element.Kind == "bit" {
				value = classical(value, element.Size != nil)
			}

			items[i] = &binding{
				value: value,
				typ:   element,
			}
		}

		return &array{
			items: items,
			typ:   typ,
		}, nil
	}

	val = read(val)
	if typ.Kind == "qubit" {
		reg, ok := val.(register)
		if !ok || reg.qubits == nil {
			return nil, fmt.Errorf("expected qubit, got %T", val)
		}

		if typ.Size == nil && (reg.array || len(reg.qubits) != 1) {
			return nil, fmt.Errorf("expected scalar qubit")
		}

		if typ.Size != nil {
			size, err := e.size(typ.Size)
			if err != nil {
				return nil, err
			}

			if !reg.array || len(reg.qubits) != size {
				return nil, fmt.Errorf("qubit array size mismatch")
			}
		}

		return reg, nil
	}

	scalar, err := e.scalarType(typ)
	if err != nil {
		return nil, err
	}

	if explicit {
		if err := value.CheckAngleCast(value.OperandOf(val), scalar); err != nil {
			return nil, err
		}
	}

	return value.CastOperand(val, scalar.Kind, scalar.Width)
}

// Compare resolved dimensions before visiting any cells. A cast can pack
// a row of scalar bits into one bit register or unpack a bit register into a row.
func (e *executor) checkCastShape(dst, src ir.Type) error {
	source, target := *src.Element, *dst.Element
	from, to := src.Dimensions, dst.Dimensions

	input, err := e.scalarType(source)
	if err != nil {
		return err
	}

	output, err := e.scalarType(target)
	if err != nil {
		return err
	}

	if err := value.CheckArrayCast(input, len(from), output, len(to)); err != nil {
		return err
	}

	switch {
	case len(from) > len(to):
		input.Width, err = e.size(from[len(to)])
		if err != nil {
			return err
		}

		from = from[:len(to)]
	case len(to) > len(from):
		if !reflect.DeepEqual(source.Size, to[len(from)]) {
			return fmt.Errorf("array size mismatch")
		}

		input.Width = value.Unsized
		to = to[:len(from)]
	}

	if !reflect.DeepEqual(from, to) {
		return fmt.Errorf("array size mismatch")
	}

	return value.CheckCast(input, output)
}

func (e *executor) scalarType(typ ir.Type) (value.Type, error) {
	width := value.Unsized
	if typ.Size != nil {
		n, err := e.size(typ.Size)
		if err != nil {
			return value.Type{}, err
		}

		width = n
	}

	return value.Type{
		Kind:  typ.Kind,
		Width: width,
	}, nil
}

func checkArrayType(dst, src ir.Type) error {
	if !reflect.DeepEqual(dst.Element, src.Element) {
		return fmt.Errorf("array element type or width mismatch")
	}

	if !reflect.DeepEqual(dst.Dimensions, src.Dimensions) {
		return fmt.Errorf("array assignment size mismatch")
	}

	return nil
}
