package executor

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

// Normalize nonnegative labels so signed and unsigned values compare equally.
func (e *executor) lookupConstant(name string) (bool, bool) {
	sym, ok := e.env.get(name)
	return ok && sym.compileTime, ok
}

func (e *executor) constantExpr(exprs ...ir.Expr) bool {
	return constant.Lookup(e.lookupConstant).Expr(exprs...)
}

// Check the destination before measurement changes the state or consumes randomness.
func (e *executor) destinationValue(expr ir.Expr, typ ir.Type) (any, error) {
	m, ok := expr.(*ir.MeasureExpr)
	if !ok {
		return e.expr(expr)
	}

	if e.collect != nil {
		return nil, fmt.Errorf("measurement in a gate")
	}

	if typ.Kind != "bit" && !isBitArray(typ) {
		return nil, fmt.Errorf("measurement requires a bit destination")
	}

	reg, err := e.quantum(m.Operand)
	if err != nil {
		return nil, err
	}

	size := typ.Size
	if isBitArray(typ) {
		size = typ.Dimensions[0]
	}

	if reg.array != (size != nil) {
		return nil, fmt.Errorf("measurement size mismatch: expected scalar bit for a scalar qubit and bit register for a qubit register")
	}

	if size != nil {
		n, err := e.size(size)
		if err != nil {
			return nil, err
		}

		if n != len(reg.qubits) {
			return nil, fmt.Errorf("measurement size mismatch: got=%d, want=%d", len(reg.qubits), n)
		}
	}

	return e.measureRegister(reg)
}

func (e *executor) measureRegister(reg register) (any, error) {
	if err := semantic.UniqueQubits(reg.qubits); err != nil {
		return nil, err
	}

	bits := e.measure(reg.qubits)
	if !reg.array {
		return value.Bit(bits[0]), nil
	}

	return bits, nil
}

func (e *executor) declaration(op *ir.Declaration) error {
	if _, ok := e.env.symbols[op.Name]; ok {
		return fmt.Errorf("%q redeclared", op.Name)
	}

	if e.env.outer == nil {
		if op.Type.Kind == "qubit" && e.state.result.Qubits[op.Name] != nil {
			return fmt.Errorf("declaration %q conflicts with resolved qubit", op.Name)
		}

		if op.Type.Kind == "bit" && e.state.resolvedClbits[op.Name] != nil {
			return fmt.Errorf("declaration %q conflicts with resolved clbit", op.Name)
		}
	}

	if op.Constant && (!e.constantExpr(op.Value) || !constant.Lookup(e.lookupConstant).Type(op.Type)) {
		return fmt.Errorf("const %q requires a constant expression", op.Name)
	}

	if op.Type.Kind == "qubit" && !e.constantExpr(op.Type.Size) {
		return fmt.Errorf("qubit size requires a constant expression")
	}

	typ, err := e.resolveType(op.Type)
	if err != nil {
		return err
	}

	if typ.Kind == "qubit" {
		size := 1
		if typ.Size != nil {
			n, err := e.size(typ.Size)
			if err != nil {
				return err
			}

			size = n
		}

		qubits, err := e.allocate(size)
		if err != nil {
			return err
		}

		if err := e.env.declare(op.Name, &binding{
			value: register{
				qubits: qubits,
				array:  typ.Size != nil,
			},
			typ:      typ,
			constant: true,
		}); err != nil {
			return err
		}

		if e.env.outer == nil {
			e.state.result.QubitOrder = append(e.state.result.QubitOrder, op.Name)
		}

		return nil
	}

	var val any
	if op.Input {
		input, ok := e.state.inputs[op.Name]
		if !ok || input == nil {
			return fmt.Errorf("missing input %q", op.Name)
		}

		val = input
	} else if op.Value != nil {
		val, err = e.destinationValue(op.Value, typ)
		if err != nil {
			return err
		}
	}

	converted, err := e.cast(val, typ)
	if err != nil {
		return err
	}

	if typ.Kind == "bit" {
		converted = classical(converted, typ.Size != nil)
	}

	return e.env.declare(op.Name, &binding{
		value:       converted,
		typ:         typ,
		constant:    op.Constant || op.Input,
		compileTime: op.Constant,
	})
}
