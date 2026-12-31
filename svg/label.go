package svg

import (
	"fmt"
	"strings"

	"github.com/itsubaki/qasm/internal/exprtext"
	"github.com/itsubaki/qasm/ir"
	"github.com/itsubaki/qasm/svg/internal/resolver"
)

func modifiedName(gate *ir.Gate, name string) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		switch mod.Kind {
		case ir.Inv:
			b.WriteString("inv @ ")
		case ir.Pow:
			fmt.Fprintf(&b, "pow(%g) @ ", mod.Power)
		}
	}

	b.WriteString(name)
	return b.String()
}

func phaseText(r exprtext.Values, gate *ir.GateCall) string {
	var b strings.Builder
	for _, mod := range gate.Modifiers {
		b.WriteString(string(mod.Kind))
		if mod.Argument != nil {
			b.WriteByte('(')
			b.WriteString(r.Text(mod.Argument))
			b.WriteByte(')')
		}

		b.WriteByte('@')
	}

	b.WriteString("gphase(")
	b.WriteString(r.List(gate.Params))
	b.WriteByte(')')
	return b.String()
}

func subroutineLabel(op *resolver.Subroutine) string {
	if len(op.Params) == 0 {
		return op.Name
	}

	return op.Name + "(" + op.Values.List(op.Params) + ")"
}

func phaseLabel(p resolver.Phase) string {
	if p.Source != nil {
		return phaseText(p.Values, p.Source)
	}

	return modifiedName(p.Gate, p.Gate.Name) + numericParams(p.Gate)
}
