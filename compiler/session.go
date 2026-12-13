package compiler

import (
	"maps"

	"github.com/itsubaki/qasm/ir"
)

// Session compiles successive source fragments in one global scope. Its zero
// value is ready to use. Copy a Session before Compile to keep a checkpoint;
// failed compilations leave it unchanged. Includes use the current directory.
type Session struct {
	compiler *compiler
}

// NewSession starts an empty compilation session with the given options.
// Options apply to every fragment compiled in the session.
func NewSession(options ...Option) *Session {
	return &Session{compiler: newCompiler(".", options...)}
}

func (s *Session) Compile(text string) (*ir.Circuit, error) {
	base := s.compiler
	if base == nil {
		base = newCompiler(".")
	}

	next := *base
	next.includes = maps.Clone(base.includes)
	next.env = &scope{
		symbols: maps.Clone(base.env.symbols),
	}

	circuit, err := next.compile(text)
	if err != nil {
		return nil, err
	}

	s.compiler = &next
	return circuit, nil
}

// Retain keeps only the named globals and the compiler's built-ins. It can
// synchronize name resolution with an interpreter when end stops execution
// before every declaration in a compiled fragment has run.
func (s *Session) Retain(names []string) {
	if s.compiler == nil {
		return
	}

	keep := newCompiler(".").env.symbols
	for _, name := range names {
		keep[name] = symbol{}
	}

	next := *s.compiler
	next.env = &scope{
		symbols: make(map[string]symbol),
	}

	for name, sym := range s.compiler.env.symbols {
		if _, ok := keep[name]; ok {
			next.env.symbols[name] = sym
		}
	}

	s.compiler = &next
}
