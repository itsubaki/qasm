package resolver

import (
	"maps"

	"github.com/itsubaki/qasm/internal/semantic"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
)

type staticScope struct {
	*resolver
	symbols map[string]semantic.Symbol
}

func (s staticScope) Child(sizes semantic.Sizes) semantic.Scope {
	r := *s.resolver
	r.sizes = sizes

	// Validation must not reserve names in the rendered diagram.
	r.wireNames = make(map[string]int)
	r.values = maps.Clone(r.values)
	r.registers = maps.Clone(r.registers)
	return staticScope{
		resolver: &r,
		symbols:  maps.Clone(s.symbols),
	}
}

func (s staticScope) Lookup(name string) (semantic.Symbol, bool) {
	if sym, ok := s.symbols[name]; ok {
		return sym, true
	}

	c, ok := s.lookupConstant(name)
	t := value.OperandOf(s.values[name])
	typ := ir.Type{Kind: t.Kind}
	if t.Width != value.Unsized {
		typ.Size = &ir.Literal{Value: int64(t.Width)}
	}

	return semantic.Symbol{
		Constant: c,
		Type:     typ,
	}, ok
}

func (s staticScope) Bind(name string, sym semantic.Symbol) {
	s.symbols[name] = sym
	s.values[name] = &variable{}
}

func (s staticScope) Declare(d *ir.Declaration) error {
	s.symbols[d.Name] = semantic.Symbol{
		Type:     d.Type,
		Constant: true,
	}

	return s.declaration(d)
}

func (s staticScope) Eval(x ir.Expr) (any, error) {
	return s.readOperand(x)
}
