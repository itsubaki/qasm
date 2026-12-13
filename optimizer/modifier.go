package optimizer

import "github.com/itsubaki/qasm/ir"

func simplifyModifiers(circuit *ir.Circuit) (bool, error) {
	r := &rewriter{
		operation: func(op ir.Op) (ir.Op, bool) {
			switch op := op.(type) {
			case *ir.Gate:
				out := *op
				if op.Modifiers == nil {
					return op, false
				}

				mods := make([]ir.Modifier, 0, len(op.Modifiers))
				for _, mod := range op.Modifiers {
					if mod.Kind == ir.Pow && mod.Power == 1 {
						continue
					}

					if mod.Kind == ir.Inv && len(mods) > 0 && mods[len(mods)-1].Kind == ir.Inv {
						mods = mods[:len(mods)-1]
						continue
					}

					mods = append(mods, mod)
				}

				out.Modifiers = mods
				return &out, len(mods) != len(op.Modifiers)
			case *ir.GateCall:
				out := *op
				if op.Modifiers == nil {
					return op, false
				}

				mods := make([]ir.GateModifier, 0, len(op.Modifiers))
				for _, mod := range op.Modifiers {
					if literal, ok := mod.Argument.(*ir.Literal); ok && literal.Kind == "" && mod.Kind == ir.Pow {
						if number, ok := numeric(literal.Value); ok && number == 1 {
							continue
						}
					}

					if mod.Kind == ir.Inv && len(mods) > 0 && mods[len(mods)-1].Kind == ir.Inv {
						mods = mods[:len(mods)-1]
						continue
					}

					mods = append(mods, mod)
				}

				out.Modifiers = mods
				return &out, len(mods) != len(op.Modifiers)
			default:
				return op, false
			}
		},
	}

	return r.circuit(circuit)
}
