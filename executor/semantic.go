package executor

import (
	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

type staticScope struct{ *executor }

func (s staticScope) Child(sizes semantic.Sizes) semantic.Scope {
	child := s.enclosed()
	child.sizes = sizes
	return staticScope{child}
}

func (s staticScope) Lookup(name string) (semantic.Symbol, bool) {
	b, ok := s.env.get(name)
	if !ok {
		return semantic.Symbol{}, false
	}

	sym := semantic.Symbol{
		Type:     b.typ,
		Constant: b.compileTime,
	}

	// Inputs remain readonly in later session fragments, even though
	// their values are not compile-time constants.
	sym.Type.ReadOnly = sym.Type.ReadOnly || b.constant

	if d, ok := b.value.(*definition); ok {
		sym.Function = d.function
		sym.Gate = d.gate
	} else if sym.Type.Kind == "" {
		sym.Type.Kind, _ = value.OperandType(b.value)
	}

	return sym, true
}

func (s staticScope) Bind(name string, sym semantic.Symbol) {
	b := &binding{typ: sym.Type}
	if sym.Function != nil || sym.Gate != nil {
		b.value = &definition{
			function: sym.Function,
			gate:     sym.Gate,
		}
	}

	s.env.symbols[name] = b
}

func (s staticScope) Declare(d *ir.Declaration) error {
	return s.declaration(d)
}

func (s staticScope) Eval(x ir.Expr) (any, error) {
	return s.operand(x)
}
