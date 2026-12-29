package executor

import (
	"fmt"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/value"
)

func (e *executor) expr(expr ir.Expr) (any, error) {
	switch expr := expr.(type) {
	case *ir.Literal:
		return value.Literal(expr.Kind, expr.Value)
	case *ir.Identifier:
		sym, ok := e.env.get(expr.Name)
		if !ok {
			return nil, fmt.Errorf("undefined identifier %q", expr.Name)
		}

		return sym.value, nil
	case *ir.HardwareQubit:
		id, ok := e.state.result.HardwareQubits[expr.Index]
		if !ok {
			qubits, err := e.allocate(1)
			if err != nil {
				return nil, err
			}

			id = qubits[0]
			e.state.result.HardwareQubits[expr.Index] = id
		}

		return register{
			qubits: []q.Qubit{id},
		}, nil
	case *ir.UnaryExpr:
		val, err := e.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		return value.Unary(expr.Operator, read(val))
	case *ir.BinaryExpr:
		left, err := e.expr(expr.Left)
		if err != nil {
			return nil, err
		}

		// Read classical cells before the right operand can mutate them.
		left = read(left)
		if expr.Operator == "&&" || expr.Operator == "||" {
			condition, err := boolean(left)
			if err != nil {
				return nil, err
			}

			if expr.Operator == "&&" && !condition || expr.Operator == "||" && condition {
				return condition, nil
			}
		}

		right, err := e.expr(expr.Right)
		if err != nil {
			return nil, err
		}

		return value.Binary(expr.Operator, left, read(right))
	case *ir.IndexExpr:
		var view wordView
		item, err := e.reference(expr, &view, false)
		if err != nil {
			return nil, err
		}

		if view.word != nil {
			if err := view.refresh(); err != nil {
				return nil, err
			}

			return read(item.value), nil
		}

		return item.value, nil
	case *ir.ArrayExpr:
		return e.values(expr.Values)
	case *ir.SetExpr:
		return e.values(expr.Values)
	case *ir.ConcatExpr:
		qubits := make([]q.Qubit, 0)
		seen := make(map[q.Qubit]bool)
		for _, item := range expr.Values {
			reg, err := e.quantum(item)
			if err != nil {
				return nil, err
			}

			for _, id := range reg.qubits {
				if seen[id] {
					return nil, fmt.Errorf("duplicate qubit %d in register concatenation", id)
				}

				seen[id] = true
				qubits = append(qubits, id)
			}
		}

		return register{
			qubits: qubits,
			array:  true,
		}, nil
	case *ir.CallExpr:
		result, err := e.call(expr)
		if err != nil {
			return nil, err
		}

		if result == nil {
			return nil, fmt.Errorf("void function %q used as a value", expr.Name)
		}

		return result, nil
	case *ir.CastExpr:
		val, err := e.expr(expr.Value)
		if err != nil {
			return nil, err
		}

		typ, err := e.resolveType(expr.Type)
		if err != nil {
			return nil, err
		}

		return e.convert(val, typ, true)
	case *ir.MeasureExpr:
		if e.collect != nil {
			return nil, fmt.Errorf("measurement in a gate")
		}

		reg, err := e.quantum(expr.Operand)
		if err != nil {
			return nil, err
		}

		return e.measureRegister(reg)
	default:
		return nil, fmt.Errorf("unsupported expression %T", expr)
	}
}

func (e *executor) values(exprs []ir.Expr) ([]any, error) {
	values := make([]any, len(exprs))
	for i, expr := range exprs {
		value, err := e.expr(expr)
		if err != nil {
			return nil, err
		}

		// Later expressions may mutate a previously evaluated array or slice.
		if a, ok := value.(*array); ok {
			values[i] = newCloner().array(a)
		} else {
			values[i] = read(value)
		}
	}

	return values, nil
}

func (e *executor) condition(expr ir.Expr) (bool, error) {
	value, err := e.expr(expr)
	if err != nil {
		return false, err
	}

	return boolean(value)
}

func (e *executor) loopBounds(expr *ir.RangeExpr) (int64, int64, int64, error) {
	start, step, stop := int64(0), int64(1), int64(0)
	if expr.Start == nil || expr.Stop == nil {
		return 0, 0, 0, fmt.Errorf("loop range requires both endpoints")
	}

	values := []*int64{&start, &step, &stop}
	for i, item := range []ir.Expr{
		expr.Start,
		expr.Step,
		expr.Stop,
	} {
		if item == nil {
			continue
		}

		value, err := e.expr(item)
		if err != nil {
			return 0, 0, 0, err
		}

		n, err := integer(value)
		if err != nil {
			return 0, 0, 0, err
		}

		*values[i] = n
	}

	if step == 0 {
		return 0, 0, 0, fmt.Errorf("range step must not be zero")
	}

	return start, step, stop, nil
}
