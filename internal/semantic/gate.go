package semantic

import (
	"github.com/itsubaki/qasm/internal/gatecheck"
	"github.com/itsubaki/qasm/ir"
)

// GateModifiers resolves arguments once in source order. Each control
// consumes leading operands before the next modifier is checked.
func GateModifiers(call *ir.GateCall, control func(ir.Expr) (int64, error), power func(ir.Expr) (float64, error)) ([]ir.Modifier, int, error) {
	var mods []ir.Modifier
	var controls int
	for _, src := range call.Modifiers {
		mod := ir.Modifier{
			Kind: src.Kind,
		}

		switch src.Kind {
		case ir.Ctrl, ir.NegCtrl:
			n, err := control(src.Argument)
			if err != nil {
				return nil, 0, err
			}

			mod.Count, err = gatecheck.Control(n, len(call.Operands)-controls)
			if err != nil {
				return nil, 0, err
			}

			controls += mod.Count
		case ir.Pow:
			n, err := power(src.Argument)
			if err != nil {
				return nil, 0, err
			}

			mod.Power = n
		}

		mods = append(mods, mod)
	}

	return mods, controls, nil
}

// GateOperands pairs register cells by position and repeats scalar operands.
// A one-cell register still constrains the broadcast size.
type GateOperands[T ~int] struct {
	broadcast Broadcast
	operands [][]T
}

func (g *GateOperands[T]) Add(ids []T, array bool) bool {
	if array && !g.broadcast.Add(len(ids)) {
		return false
	}

	g.operands = append(g.operands, ids)
	return true
}

func (g GateOperands[T]) Size() int {
	return g.broadcast.Size()
}

// At returns independent storage so a resolved gate can retain its wires.
func (g GateOperands[T]) At(i int) []T {
	ids := make([]T, len(g.operands))
	for j, wires := range g.operands {
		// During a multi-step broadcast only scalars have length one.
		if len(wires) == 1 {
			ids[j] = wires[0]
			continue
		}

		ids[j] = wires[i]
	}

	return ids
}
