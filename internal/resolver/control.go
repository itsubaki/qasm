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
		return fmt.Errorf("if condition %s is not statically known", r.values.expressionText(op.Condition))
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
		return fmt.Errorf("switch value %s is not statically known", r.values.expressionText(op.Value))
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

	run := func(v any) (bool, error) {
		if r.iterations >= r.maxExpansion {
			return false, r.expansionError()
		}

		r.iterations++

		item, err := typ.convert(v)
		if err != nil {
			return false, err
		}

		err = r.block(op.Body, op.Variable, &variable{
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

		return !r.ended, err
	}

	if bounds, ok := op.Iterable.(*ir.RangeExpr); ok {
		indices, err := eval.Range(bounds, r.number)
		if err != nil {
			return err
		}

		for i := range indices {
			if more, err := run(i); err != nil || !more {
				return err
			}
		}

		return nil
	}

	items, err := r.loopItems(op.Iterable)
	if err != nil {
		return err
	}

	for _, item := range items {
		if more, err := run(item); err != nil || !more {
			return err
		}
	}

	return nil
}

// Take a snapshot before any iteration can change the source.
func (r *resolver) loopItems(expr ir.Expr) ([]any, error) {
	if set, ok := expr.(*ir.SetExpr); ok {
		items := make([]any, len(set.Values))
		for i, x := range set.Values {
			v, err := r.readOperand(x)
			if err != nil {
				return nil, err
			}

			items[i] = v
		}

		return items, nil
	}

	v, err := r.readOperand(expr)
	if err != nil {
		return nil, err
	}

	switch src := v.(type) {
	case []bool:
		items := make([]any, len(src))
		for i, b := range src {
			items[i] = value.Bit(b)
		}

		return items, nil
	case runtimeValue:
		if src.array != nil && len(src.array.shape) == 1 && src.array.shape[0] >= 0 {
			n := src.array.shape[0]
			// Keep one extra item so run reports the limit only when the
			// loop reaches it. A break or end may stop iteration sooner.
			if remaining := r.maxExpansion - r.iterations; n > remaining {
				n = remaining + 1
			}

			items := make([]any, n)
			for i := range items {
				items[i] = src.cell([]int{i})
			}

			return items, nil
		}
	}

	return nil, fmt.Errorf("for loop requires a static range, set or one-dimensional array")
}
