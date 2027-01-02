package semantic

import (
	"fmt"

	"github.com/itsubaki/qasm/internal/index"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

func (t inferredType) qubitRegister() bool {
	return t.Kind == "qubit" && (t.Width != value.Unsized || t.DynamicWidth)
}

func (e checker) checkMeasurement(dst inferredType, m *ir.MeasureExpr) error {
	src, err := e.expressionType(m.Operand)
	if err != nil {
		return err
	}

	target := dst.operandType()
	if dst.wordBit {
		target = scalarBit()
	}

	if target.Kind != "bit" {
		return fmt.Errorf("measurement requires a bit destination")
	}

	if src.Kind == "" {
		return nil
	}

	if target.BitVector() != src.qubitRegister() {
		return fmt.Errorf("measurement size mismatch: expected scalar bit for a scalar qubit and bit register for a qubit register")
	}

	if differentSizes(target.Width, src.Width) {
		return fmt.Errorf("measurement size mismatch: got=%d, want=%d", src.Width, target.Width)
	}

	return nil
}

func (e checker) checkQubitArgument(param ir.Parameter, arg ir.Expr) error {
	src, err := e.expressionType(arg)
	if err != nil || src.Kind == "" {
		return err
	}

	if src.Kind != "qubit" {
		return fmt.Errorf("expected qubit, got %s", src.Kind)
	}

	dst := e.declared(param.Type)
	if !dst.qubitRegister() && src.qubitRegister() {
		return fmt.Errorf("expected scalar qubit for %q", param.Name)
	}

	if dst.qubitRegister() && (!src.qubitRegister() || differentSizes(dst.Width, src.Width)) {
		return fmt.Errorf("qubit array size mismatch for %q", param.Name)
	}

	return nil
}

func (e checker) wires(expr ir.Expr) (wireView, error) {
	switch x := expr.(type) {
	case *ir.HardwareQubit:
		return wireView{{
			source: wireSource{name: "$"},
			Selection: index.Selection{
				Start: x.Index,
				Count: 1,
			},
		}}, nil
	case *ir.Identifier:
		if view, ok := e.aliases[x.Name]; ok {
			return view, nil
		}

		t, err := e.expressionType(x)
		if err != nil || t.Kind == "" {
			return nil, err
		}

		if t.Kind != "qubit" {
			return nil, fmt.Errorf("expected qubit, got %s", t.Kind)
		}

		if t.qubitRegister() {
			return registerView(x.Name, t.Width), nil
		}

		return registerView(x.Name, 1), nil
	case *ir.ConcatExpr:
		var result wireView
		for _, part := range x.Values {
			view, err := e.wires(part)
			if err != nil {
				return nil, err
			}

			result = append(result, view...)
		}

		return result, nil
	case *ir.IndexExpr:
		base, err := e.wires(x.Value)
		if err != nil || base == nil || len(x.Indices) != 1 {
			return nil, err
		}

		return e.selectView(base, x.Indices[0])
	}

	return nil, nil
}

// Functions, aliases and measurements require all wires to be distinct.
func (e checker) uniqueWires(args ...ir.Expr) error {
	var seen wireView
	for _, arg := range args {
		view, err := e.wires(arg)
		if err != nil {
			return err
		}

		seen = append(seen, view...)
	}

	return seen.unique("qubit")
}

// Gates pair operands by position. Only a collision within the same
// broadcast lane is invalid. Scalars repeat in every lane.
func (e checker) checkGateWires(args []ir.Expr) error {
	var broadcast Broadcast
	var minimum int
	var operands []registerOperand
	for _, arg := range args {
		t, err := e.expressionType(arg)
		if err != nil {
			return err
		}

		if t.qubitRegister() && !t.DynamicWidth && !broadcast.Add(t.Width) {
			return fmt.Errorf("gate broadcast size mismatch")
		}

		view, err := e.wires(arg)
		if err != nil {
			return err
		}

		if t.qubitRegister() && t.DynamicWidth {
			minimum = max(minimum, view.minimumWidth())
		}

		operands = append(operands, registerOperand{
			view:   view,
			scalar: !t.qubitRegister(),
		})
	}

	if broadcast.set && broadcast.Size() < minimum {
		return fmt.Errorf("gate broadcast size mismatch: got=%d, need at least %d", broadcast.Size(), minimum)
	}

	for i, operand := range operands {
		for _, prev := range operands[:i] {
			if id, match := operand.collision(prev); match == overlap {
				return fmt.Errorf("duplicate gate operand %d", id)
			}
		}
	}

	return nil
}
