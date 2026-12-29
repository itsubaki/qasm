package executor

import (
	"errors"
	"fmt"
	"math"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (e *executor) run(ops []ir.Op) error {
	for i, op := range ops {
		if err := e.tick(); err != nil {
			return err
		}

		if err := e.operation(op); err != nil {
			if errors.Is(err, errEnd) || errors.Is(err, errBreak) || errors.Is(err, errContinue) {
				return err
			}

			if _, ok := errors.AsType[*returned](err); ok {
				return err
			}

			return fmt.Errorf("operation[%d]: %w", i, err)
		}
	}

	return nil
}

func (e *executor) operation(op ir.Op) error {
	// A function computing a gate parameter must not contribute instructions
	// to the enclosing gate's unitary.
	if e.inGateFunction {
		switch op.(type) {
		case *ir.GateCall, *ir.Gate, *ir.Barrier, *ir.Nop:
			return fmt.Errorf("quantum operation in a function called from a gate")
		}
	}

	switch op := op.(type) {
	case *ir.Declaration:
		return e.declaration(op)
	case *ir.GateDefinition:
		return e.env.declare(op.Name, &binding{
			value: &definition{
				gate: op,
				env:  e.env.definitionScope(),
			},
			constant: true,
		})
	case *ir.FunctionDefinition:
		def := &definition{function: op}
		if err := e.env.declare(op.Name, &binding{
			value:    def,
			constant: true,
		}); err != nil {
			return err
		}

		// A function is visible in its own body for recursion.
		def.env = e.env.definitionScope()
		return nil
	case *ir.GateCall:
		return e.gateCall(op)
	case *ir.Gate:
		plan, err := e.resolvedGate(op, e.gateTargets)
		if err != nil {
			return err
		}

		return e.emit(plan)
	case *ir.Measurement:
		if e.collect != nil {
			return fmt.Errorf("measurement in a gate")
		}

		qubits := make([]q.Qubit, len(op.Qubits))
		for i, id := range op.Qubits {
			qubits[i] = q.Qubit(id)
		}

		if err := uniqueQubits(qubits); err != nil {
			return err
		}

		bits := e.measure(qubits)
		for i, bit := range op.Clbits {
			*e.state.clbits[bit] = bits[i]
		}

		return nil
	case *ir.Reset:
		if e.collect != nil {
			return fmt.Errorf("reset in a gate")
		}

		var qubits []q.Qubit
		if op.Operand != nil {
			reg, err := e.quantum(op.Operand)
			if err != nil {
				return err
			}

			qubits = reg.qubits
		} else {
			for _, id := range op.Qubits {
				qubits = append(qubits, q.Qubit(id))
			}
		}

		if err := uniqueQubits(qubits); err != nil {
			return err
		}

		e.state.result.Q.Reset(qubits...)
		return nil
	case *ir.Nop:
		for _, operand := range op.Operands {
			if _, err := e.quantum(operand); err != nil {
				return err
			}
		}

		return nil
	case *ir.Barrier:
		var qubits []q.Qubit
		for _, operand := range op.Operands {
			reg, err := e.quantum(operand)
			if err != nil {
				return err
			}

			qubits = append(qubits, reg.qubits...)
		}

		return uniqueQubits(qubits)
	case *ir.Alias:
		if e.env.outer == nil && e.state.result.Qubits[op.Name] != nil {
			return fmt.Errorf("alias %q conflicts with resolved qubit", op.Name)
		}

		reg, err := e.quantum(op.Value)
		if err != nil {
			return err
		}

		return e.env.declare(op.Name, &binding{
			value:    reg,
			constant: true,
			typ: ir.Type{
				Kind: "qubit",
			},
		})
	case *ir.Assignment:
		return e.assignment(op)
	case *ir.ExpressionStatement:
		if call, ok := op.Expression.(*ir.CallExpr); ok {
			_, err := e.call(call)
			return err
		}

		if _, err := e.expr(op.Expression); err != nil {
			return err
		}

		return nil
	case *ir.Block:
		return e.enclosed().run(op.Body)
	case *ir.If:
		condition, err := e.condition(op.Condition)
		if err != nil {
			return err
		}

		if condition {
			return e.enclosed().run(op.Then)
		}

		return e.enclosed().run(op.Else)
	case *ir.While:
		for {
			if err := e.tick(); err != nil {
				return err
			}

			condition, err := e.condition(op.Condition)
			if err != nil || !condition {
				return err
			}

			if err := e.enclosed().run(op.Body); err != nil && !errors.Is(err, errContinue) {
				if errors.Is(err, errBreak) {
					return nil
				}

				return err
			}
		}
	case *ir.For:
		return e.forLoop(op)
	case *ir.Switch:
		subject, err := e.expr(op.Value)
		if err != nil {
			return err
		}

		key, err := semantic.SwitchKey(read(subject))
		if err != nil {
			return err
		}

		cases, err := semantic.SwitchCases(staticScope{e}, op)
		if err != nil {
			return err
		}

		body, matched := cases[key]
		if !matched {
			body = cases[nil]
		}

		return e.enclosed().run(body)
	case *ir.Return:
		var value any
		if op.Value != nil {
			v, err := e.destinationValue(op.Value, e.returnType)
			if err != nil {
				return err
			}

			value = v
		}

		return &returned{
			value: read(value),
		}
	case *ir.Break:
		return errBreak
	case *ir.Continue:
		return errContinue
	case *ir.End:
		if e.collect != nil {
			return fmt.Errorf("end in a gate")
		}

		return errEnd
	default:
		return fmt.Errorf("unsupported operation %T", op)
	}
}

func (e *executor) forLoop(op *ir.For) error {
	typ, err := e.resolveType(op.Type)
	if err != nil {
		return err
	}

	run := func(value any) error {
		if err := e.tick(); err != nil {
			return err
		}

		child := e.enclosed()
		value, err := child.cast(value, typ)
		if err != nil {
			return err
		}

		if typ.Kind == "bit" {
			value = classical(value, typ.Size != nil)
		}

		child.env.symbols[op.Variable] = &binding{
			value: value,
			typ:   typ,
		}

		return child.run(op.Body)
	}

	if bounds, ok := op.Iterable.(*ir.RangeExpr); ok {
		start, step, stopValue, err := e.loopBounds(bounds)
		if err != nil {
			return err
		}

		for i := start; step > 0 && i <= stopValue || step < 0 && i >= stopValue; i += step {
			if err := run(i); err != nil && !errors.Is(err, errContinue) {
				if errors.Is(err, errBreak) {
					return nil
				}

				return err
			}

			if step > 0 && i > math.MaxInt64-step || step < 0 && i < math.MinInt64-step {
				break
			}
		}

		return nil
	}

	values, err := e.expr(op.Iterable)
	if err != nil {
		return err
	}

	var items []any
	switch iterable := read(values).(type) {
	case []any:
		items = iterable
	case []bool:
		for _, bit := range iterable {
			items = append(items, value.Bit(bit))
		}
	case *array:
		// Read bit registers before the loop body can change their cells.
		for _, item := range iterable.items {
			items = append(items, read(item.value))
		}
	default:
		return fmt.Errorf("invalid loop iterable %T", values)
	}

	for _, item := range items {
		if err := run(item); err != nil && !errors.Is(err, errContinue) {
			if errors.Is(err, errBreak) {
				return nil
			}

			return err
		}
	}

	return nil
}
