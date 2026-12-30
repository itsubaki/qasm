package executor

import (
	"fmt"
	"strings"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Indexed reads and writes to a fixed-width value use a temporary register. Nested indices select
// cells in the same register, so each index expression is evaluated once.
type wordView struct {
	single bool
	word   *binding
	bits   register
}

// Populate the selected cells only after all index expressions have run.
// They may mutate the underlying word via a mutable array argument.
func (dst *wordView) refresh() error {
	current, err := value.Cast(dst.word.value, "bit", len(dst.bits.clbits))
	if err != nil {
		return err
	}

	for i, bit := range current.([]bool) {
		*dst.bits.clbits[i] = bit
	}

	return nil
}

func (e *executor) reference(expr ir.Expr, dst *wordView, write bool) (*binding, error) {
	switch expr := expr.(type) {
	case *ir.Identifier:
		sym, ok := e.env.get(expr.Name)
		if !ok {
			if write {
				return nil, fmt.Errorf("undefined assignment target %q", expr.Name)
			}

			return nil, fmt.Errorf("undefined identifier %q", expr.Name)
		}

		if write && sym.constant {
			return nil, fmt.Errorf("cannot assign to constant %q", expr.Name)
		}

		return sym, nil
	case *ir.IndexExpr:
		sym, err := e.reference(expr.Value, dst, write)
		if err != nil {
			return nil, err
		}

		if kind, width := value.OperandType(sym.value); (kind == "uint" || kind == "int" || kind == "angle") && width > 0 {
			dst.word = sym
			dst.bits = classical(make([]bool, width), true)
			item, err := e.index(dst.bits, wordIndex, expr.Indices...)
			if err != nil {
				return nil, err
			}
			// A single bit slice is still a register of width one.
			reg := item.value.(register)
			dst.single = !reg.array
			reg.array = true
			item.value = reg
			return item, nil
		}

		if dst.word != nil {
			dst.single = false
			return e.index(sym.value, wordIndex, expr.Indices...)
		}

		return e.index(sym.value, registerIndex, expr.Indices...)
	default:
		if write {
			return nil, fmt.Errorf("invalid assignment target %T", expr)
		}

		val, err := e.expr(expr)
		if err != nil {
			return nil, err
		}

		return &binding{value: val}, nil
	}
}

type assignmentTarget struct {
	target   *binding
	view     wordView
	typ      ir.Type
	bitArray bool
	operator string
	left     any
}

func (e *executor) assignment(op *ir.Assignment) error {
	_, measuring := op.Value.(*ir.MeasureExpr)
	return eval.Assign(op.Target, op.Value, func(expr ir.Expr) (*assignmentTarget, error) {
		return e.assignmentTarget(expr, op.Operator, measuring)
	}, e.assignmentValue, e.writeAssignment)
}

func (e *executor) assignmentTarget(expr ir.Expr, operator string, measuring bool) (*assignmentTarget, error) {
	var dst wordView
	target, err := e.reference(expr, &dst, true)
	if err != nil {
		return nil, err
	}

	a, ok := target.value.(*array)
	bitArray := ok && isBitArray(a.typ)
	if bitArray {
		target = &binding{
			value: a.bitRegister(),
		}
	}

	typ := target.typ
	reg, isBit := target.value.(register)
	if dst.single {
		// A single indexed destination also accepts scalar measurements.
		reg.array = false
		target.value = reg
	}

	if isBit {
		typ = reg.bitType()
	}

	if len(reg.clbits) > 1 {
		seen := make(map[*bool]int, len(reg.clbits))
		for i, bit := range reg.clbits {
			if first, ok := seen[bit]; ok {
				if measuring {
					return nil, fmt.Errorf("duplicate measurement target at positions %d and %d", first, i)
				}

				return nil, fmt.Errorf("duplicate assignment target at positions %d and %d", first, i)
			}

			seen[bit] = i
		}
	}

	var left any
	if operator != "=" {
		if dst.word != nil {
			if err := dst.refresh(); err != nil {
				return nil, err
			}
		}

		left = read(target.value)
	}

	if measuring {
		switch operator {
		case "=", "&=", "|=", "^=":
		default:
			return nil, fmt.Errorf("unsupported measurement assignment %s", operator)
		}
	}

	return &assignmentTarget{
		target:   target,
		view:     dst,
		typ:      typ,
		bitArray: bitArray,
		operator: operator,
		left:     left,
	}, nil
}

func (e *executor) assignmentValue(expr ir.Expr, dst *assignmentTarget) (any, error) {
	val, err := e.destinationValue(expr, dst.typ)
	if err != nil {
		return nil, err
	}

	if dst.operator != "=" {
		return value.Binary(strings.TrimSuffix(dst.operator, "="), dst.left, read(val))
	}

	return val, nil
}

func (e *executor) writeAssignment(dst *assignmentTarget, val any) error {
	if dst.bitArray {
		val = read(val)
		if _, ok := val.([]bool); !ok {
			return fmt.Errorf("expected array, got %T", val)
		}
	}

	if dst.view.word == nil {
		return e.store(dst.target, val)
	}

	// Preserve updates to unselected bits made while evaluating the RHS.
	if err := dst.view.refresh(); err != nil {
		return err
	}

	if err := e.store(dst.target, val); err != nil {
		return err
	}

	return e.store(dst.view.word, dst.view.bits)
}

func (e *executor) store(target *binding, val any) error {
	if reg, ok := target.value.(register); ok {
		if reg.qubits != nil {
			return fmt.Errorf("cannot assign a quantum register")
		}

		converted, err := e.cast(val, reg.bitType())
		if err != nil {
			return err
		}

		bits, ok := converted.([]bool)
		if !ok {
			bits = []bool{value.Unwrap(converted).(bool)}
		}

		for i, bit := range bits {
			*reg.clbits[i] = bit
		}

		return nil
	}

	if dst, ok := target.value.(*array); ok {
		var src []any
		switch val := val.(type) {
		case *array:
			if err := checkArrayType(dst.typ, val.typ); err != nil {
				return err
			}

			for _, item := range val.items {
				src = append(src, item.value)
			}
		case []any:
			src = val
		default:
			return fmt.Errorf("expected array assignment, got %T", val)
		}

		if len(dst.items) != len(src) {
			return fmt.Errorf("array assignment size mismatch")
		}

		// Convert into a temporary array before changing any referenced cells.
		converted := make([]any, len(src))
		for i, item := range src {
			value, err := e.cast(item, dst.items[i].typ)
			if err != nil {
				return err
			}

			converted[i] = value
		}

		for i, item := range converted {
			if err := e.store(dst.items[i], item); err != nil {
				return err
			}
		}

		return nil
	}

	converted, err := e.cast(val, target.typ)
	if err != nil {
		return err
	}

	target.value = converted
	return nil
}
