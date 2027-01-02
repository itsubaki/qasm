package resolver

import (
	"errors"
	"fmt"
	"maps"

	"github.com/itsubaki/qasm/internal/eval"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

var (
	errEnd      = errors.New("end")
	errBreak    = errors.New("break outside loop")
	errContinue = errors.New("continue outside loop")
)

// Clone the name tables, sharing outer variable cells and the output stream.
func (r *resolver) block(body []ir.Op, name string, binding *variable) error {
	registers, values, functions, gates := r.registers, r.values, r.functions, r.gates
	defer func() {
		r.registers, r.values, r.functions, r.gates = registers, values, functions, gates
	}()

	r.registers = maps.Clone(registers)
	r.values = maps.Clone(values)
	r.functions = maps.Clone(functions)
	r.gates = maps.Clone(gates)

	if binding != nil {
		r.loopDepth++
		defer func() { r.loopDepth-- }()

		delete(r.registers, name)
		r.values[name] = binding
	}

	return r.resolve(body)
}

func (r *resolver) branch(op *ir.If) error {
	v, err := r.readOperand(op.Condition)
	if err != nil {
		return err
	}

	yes, known, err := knownBoolean(v)
	if err != nil {
		return err
	}

	if !known {
		return fmt.Errorf("if condition %s is not statically known", r.labels.Text(op.Condition))
	}

	if yes {
		return r.block(op.Then, "", nil)
	}

	return r.block(op.Else, "", nil)
}

func (r *resolver) switchBlock(op *ir.Switch) error {
	v, err := r.readOperand(op.Value)
	if err != nil {
		return err
	}

	if !isStatic(v) {
		return fmt.Errorf("switch value %s is not statically known", r.labels.Text(op.Value))
	}

	body, err := semantic.SwitchBody(staticScope{resolver: r}, op, v)
	if err != nil {
		return err
	}

	return r.block(body, "", nil)
}

func (r *resolver) forLoop(op *ir.For) error {
	typ, err := r.scalarType(op.Type)
	if err != nil {
		return err
	}

	run := func(v any, source string) (bool, error) {
		if err := r.limits.iteration(); err != nil {
			return false, err
		}

		item, err := typ.convert(v)
		if err != nil {
			return false, err
		}

		err = r.block(op.Body, op.Variable, &variable{
			label:       source,
			declared:    typ,
			value:       item,
			substituted: true,
		})

		switch err {
		case errBreak:
			return false, nil
		case errContinue:
			return true, nil
		}

		return err == nil, err
	}

	if bounds, ok := op.Iterable.(*ir.RangeExpr); ok {
		indices, err := eval.Range(bounds, r.number)
		if err != nil {
			return err
		}

		for i := range indices {
			if more, err := run(i, ""); err != nil || !more {
				return err
			}
		}

		return nil
	}

	items, err := r.loopItems(op.Iterable)
	if err != nil {
		return err
	}

	// A block starts a fresh set of expression substitutions for every
	// operation. Retain the iterable as it was read before the first block.
	labels := r.labels
	for i, item := range items {
		var source string
		if !isStatic(item) {
			source = loopSource(labels, op, i, runtimeOperand(item).scalar() != typ.scalar())
		}

		if more, err := run(item, source); err != nil || !more {
			return err
		}
	}

	return nil
}

// Take a snapshot before any iteration can change the source.
func (r *resolver) loopItems(expr ir.Expr) ([]any, error) {
	if set, ok := expr.(*ir.SetExpr); ok {
		items := make([]any, r.limits.loopSize(len(set.Values)))
		for i, x := range set.Values {
			v, err := r.readOperand(x)
			if err != nil {
				return nil, err
			}

			if i < len(items) {
				items[i] = v
			}
		}

		return items, nil
	}

	v, err := r.eval(expr)
	if err != nil {
		return nil, err
	}

	switch src := v.(type) {
	case []bool:
		items := make([]any, r.limits.loopSize(len(src)))
		for i := range items {
			items[i] = value.Bit(src[i])
		}

		return items, nil
	case runtimeValue:
		if src.array == nil && src.isBitVector() && !src.typ.DynamicWidth && src.typ.Width >= 0 {
			n := r.limits.loopSize(src.typ.Width)
			items := make([]any, n)
			for i := range items {
				items[i] = src.bits.at(i).scalar()
			}

			return items, nil
		}

		if src.array == nil || len(src.array.shape) == 0 || src.array.shape[0] < 0 {
			break
		}

		read := src.cell
		if len(src.array.shape) == 2 && src.typ.ScalarBit() {
			read = src.bitRow
		} else if len(src.array.shape) != 1 {
			break
		}

		items := make([]any, r.limits.loopSize(src.array.shape[0]))
		for i := range items {
			items[i] = read([]int{i})
		}

		return items, nil
	}

	return nil, fmt.Errorf("for loop requires a static range, set or one-dimensional array")
}
