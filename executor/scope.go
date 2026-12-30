package executor

import (
	"fmt"

	"github.com/itsubaki/qasm/ir"
)

type binding struct {
	order       int
	value       any
	typ         ir.Type
	constant    bool
	compileTime bool
}

type definition struct {
	gate     *ir.GateDefinition
	function *ir.FunctionDefinition
	env      *scope
}

type scope struct {
	// A definition sees only constants and callables through this declaration.
	captureLimit int
	outer        *scope
	symbols      map[string]*binding
}

func (s *scope) get(name string) (*binding, bool) {
	if s.symbols == nil {
		sym, ok := s.outer.symbols[name]
		if !ok || sym.order > s.captureLimit {
			return nil, false
		}

		if _, callable := sym.value.(*definition); !callable && !sym.compileTime {
			return nil, false
		}

		return sym, true
	}

	if sym, ok := s.symbols[name]; ok {
		return sym, true
	}

	if s.outer != nil {
		return s.outer.get(name)
	}

	return nil, false
}

func (s *scope) declare(name string, sym *binding) error {
	if _, ok := s.symbols[name]; ok {
		return fmt.Errorf("%q redeclared", name)
	}

	sym.order = len(s.symbols) + 1
	s.symbols[name] = sym
	return nil
}

func newScope(outer *scope) *scope {
	return &scope{
		outer:   outer,
		symbols: make(map[string]*binding),
	}
}

// Match the compiler's definition scope for circuits supplied directly as IR.
// Only constants and definitions already in scope can be captured.
func (s *scope) definitionScope() *scope {
	// Scopes are append-only. Share the table instead of copying its prefix
	// for every definition and every subsequent session fragment.
	return &scope{
		outer:        s,
		captureLimit: len(s.symbols),
	}
}
