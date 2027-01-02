package executor

import (
	"errors"
	"fmt"

	"github.com/itsubaki/q"
	"github.com/itsubaki/qasm/internal/eval"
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
		return e.measureOp(op)
	case *ir.Reset:
		return e.reset(op)
	case *ir.Nop:
		for _, operand := range op.Operands {
			if _, err := e.quantum(operand); err != nil {
				return err
			}
		}

		return nil
	case *ir.Barrier:
		return e.barrier(op)
	case *ir.Alias:
		return e.alias(op)
	case *ir.Assignment:
		return e.assignment(op)
	case *ir.ExpressionStatement:
		if call, ok := op.Expression.(*ir.CallExpr); ok {
			_, err := e.call(call, false)
			return err
		}

		if _, err := e.expr(op.Expression); err != nil {
			return err
		}

		return nil
	case *ir.Block:
		return e.enclosed().run(op.Body)
	case *ir.If:
		return e.branch(op)
	case *ir.While:
		return e.whileLoop(op)
	case *ir.For:
		return e.forLoop(op)
	case *ir.Switch:
		return e.switchStatement(op)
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
		indices, err := eval.Range(bounds, e.operand)
		if err != nil {
			return err
		}

		for i := range indices {
			if err := run(i); err != nil && !errors.Is(err, errContinue) {
				if errors.Is(err, errBreak) {
					return nil
				}

				return err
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

func (e *executor) measureOp(op *ir.Measurement) error {
	if e.collect != nil {
		return fmt.Errorf("measurement in a gate")
	}

	qubits := make([]q.Qubit, len(op.Qubits))
	for i, id := range op.Qubits {
		qubits[i] = q.Qubit(id)
	}

	if err := semantic.UniqueQubits(qubits); err != nil {
		return err
	}

	bits := e.measure(qubits)
	for i, bit := range op.Clbits {
		*e.state.clbits[bit] = bits[i]
	}

	return nil
}

func (e *executor) reset(op *ir.Reset) error {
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

	if err := semantic.UniqueQubits(qubits); err != nil {
		return err
	}

	e.state.result.Q.Reset(qubits...)
	return nil
}

func (e *executor) barrier(op *ir.Barrier) error {
	var qubits []q.Qubit
	for _, operand := range op.Operands {
		reg, err := e.quantum(operand)
		if err != nil {
			return err
		}

		qubits = append(qubits, reg.qubits...)
	}

	return semantic.UniqueQubits(qubits)
}

func (e *executor) alias(op *ir.Alias) error {
	if e.env.outer == nil && e.state.result.Qubits[op.Name] != nil {
		return fmt.Errorf("alias %q conflicts with resolved qubit", op.Name)
	}

	reg, err := e.quantum(op.Value)
	if err != nil {
		return err
	}

	if err := semantic.UniqueQubits(reg.qubits); err != nil {
		return err
	}

	typ := ir.Type{Kind: "qubit"}
	if reg.array {
		typ.Size = &ir.Literal{Value: int64(len(reg.qubits))}
	}

	return e.env.declare(op.Name, &binding{
		value:    reg,
		constant: true,
		typ:      typ,
	})
}

func (e *executor) branch(op *ir.If) error {
	condition, err := e.condition(op.Condition)
	if err != nil {
		return err
	}

	if condition {
		return e.enclosed().run(op.Then)
	}

	return e.enclosed().run(op.Else)
}

func (e *executor) whileLoop(op *ir.While) error {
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
}

func (e *executor) switchStatement(op *ir.Switch) error {
	subject, err := e.expr(op.Value)
	if err != nil {
		return err
	}

	body, err := semantic.SwitchBody(staticScope{e}, op, read(subject))
	if err != nil {
		return err
	}

	return e.enclosed().run(body)
}
