package executor

import (
	"maps"
	"slices"

	"github.com/itsubaki/q"
)

// cloner preserves shared cells, array references, and lexical definition scopes.
type cloner struct {
	cells    map[*bool]*bool
	bindings map[*binding]*binding
	arrays   map[*array]*array
	scopes   map[*scope]*scope
}

func newCloner() *cloner {
	return &cloner{
		cells:    make(map[*bool]*bool),
		bindings: make(map[*binding]*binding),
		arrays:   make(map[*array]*array),
		scopes:   make(map[*scope]*scope),
	}
}

func (c *cloner) executor(e *executor) *executor {
	next := *e
	next.state = c.state(e.state)
	next.env = c.scope(e.env)
	return &next
}

func (c *cloner) state(s *state) *state {
	next := *s
	next.result = cloneResult(s.result)
	next.clbits = make([]*bool, len(s.clbits))
	next.resolvedClbits = make(map[string][]*bool)

	for i, cell := range s.clbits {
		next.clbits[i] = c.cell(cell)
	}

	return &next
}

func cloneResult(r *Result) *Result {
	next := *r
	next.Q = r.Q.Clone()
	// Binding snapshots are rebuilt by executor.result after execution.
	next.Qubits = make(map[string][]q.Qubit)
	next.Clbits = make(map[string][]bool)
	next.Variables = make(map[string]any)
	next.HardwareQubits = maps.Clone(r.HardwareQubits)
	next.QubitOrder = slices.Clone(r.QubitOrder)
	return &next
}

func (c *cloner) scope(s *scope) *scope {
	if s == nil {
		return nil
	}

	if scope, ok := c.scopes[s]; ok {
		return scope
	}

	next := &scope{captureLimit: s.captureLimit}
	if s.symbols != nil {
		next.symbols = make(map[string]*binding, len(s.symbols))
	}

	c.scopes[s] = next
	next.outer = c.scope(s.outer)
	for name, sym := range s.symbols {
		next.symbols[name] = c.binding(sym)
	}

	return next
}

func (c *cloner) binding(b *binding) *binding {
	if sym, ok := c.bindings[b]; ok {
		return sym
	}

	next := *b
	c.bindings[b] = &next
	switch value := b.value.(type) {
	case register:
		next.value = c.register(value)
	case *array:
		next.value = c.array(value)
	case *definition:
		next.value = c.definition(value)
	}

	return &next
}

func (c *cloner) definition(d *definition) *definition {
	next := *d
	next.env = c.scope(d.env)
	return &next
}

func (c *cloner) register(r register) register {
	next := r
	next.qubits = slices.Clone(r.qubits)
	if r.clbits != nil {
		next.clbits = make([]*bool, len(r.clbits))
		for i, cell := range r.clbits {
			next.clbits[i] = c.cell(cell)
		}
	}

	return next
}

func (c *cloner) array(a *array) *array {
	if next, ok := c.arrays[a]; ok {
		return next
	}

	next := &array{
		typ:   a.typ,
		items: make([]*binding, len(a.items)),
	}

	c.arrays[a] = next
	for i, sym := range a.items {
		next.items[i] = c.binding(sym)
	}

	return next
}

func (c *cloner) cell(old *bool) *bool {
	if cell, ok := c.cells[old]; ok {
		return cell
	}

	cell := new(bool)
	*cell = *old
	c.cells[old] = cell
	return cell
}
