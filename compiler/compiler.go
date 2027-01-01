// Package compiler translates a subset of OpenQASM 3.0 and 3.1 into structured
// circuit IR. Expressions, control flow, register broadcasting, and gate
// definitions are preserved for later optimization or execution; compilation
// does not evaluate the program.
package compiler

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/itsubaki/qasm/internal/constant"
	"github.com/itsubaki/qasm/internal/value"
	"github.com/itsubaki/qasm/ir"
	xparser "github.com/itsubaki/qasm/parser"
)

var (
	ErrNotSupported      = errors.New("not supported by circuit compiler")
	ErrIncludeNotAllowed = errors.New("include is not allowed")
)

type symbol struct {
	kind   string
	params int
	qubits int
}

type scope struct {
	outer   *scope
	symbols map[string]symbol
}

func (s *scope) get(name string) (symbol, bool) {
	if sym, ok := s.symbols[name]; ok {
		return sym, true
	}

	if s.outer != nil {
		return s.outer.get(name)
	}

	return symbol{}, false
}

func (s *scope) declare(name string, sym symbol) error {
	if _, ok := s.symbols[name]; ok {
		return fmt.Errorf("%q redeclared", name)
	}

	s.symbols[name] = sym
	return nil
}

func newScope(outer *scope) *scope {
	return &scope{
		outer:   outer,
		symbols: make(map[string]symbol),
	}
}

type compiler struct {
	env          *scope
	dir          string
	includes     map[string]bool
	fileIncludes bool
	inGate       bool
	inFunction   bool
	inLoop       bool
}

// Compile parses source and builds IR. Version declarations may specify 3,
// 3.0, or 3.1, or be omitted. Relative includes use the current directory;
// CompileFile additionally supports source-relative include paths.
// Use WithFileIncludes(false) to allow only the built-in standard library.
func Compile(text string, options ...Option) (*ir.Circuit, error) {
	return compile(text, ".", "", options...)
}

// CompileFile resolves includes relative to the source file, falling back to
// the current directory for existing project-relative include paths.
// WithFileIncludes(false) disables file includes but still reads the source file.
func CompileFile(path string, options ...Option) (*ir.Circuit, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	symlinks, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, err
	}

	text, err := os.ReadFile(symlinks)
	if err != nil {
		return nil, err
	}

	return compile(string(text), filepath.Dir(symlinks), symlinks, options...)
}

func compile(text, dir, path string, options ...Option) (*ir.Circuit, error) {
	c := newCompiler(dir, options...)
	if path != "" {
		c.includes[path] = true
	}

	return c.compile(text)
}

func newCompiler(dir string, options ...Option) *compiler {
	c := &compiler{
		env:          newScope(nil),
		dir:          dir,
		includes:     make(map[string]bool),
		fileIncludes: true,
	}

	for _, option := range options {
		option(c)
	}

	for name, sig := range ir.BuiltinGates {
		c.env.symbols[name] = symbol{
			kind:   "gate",
			params: sig.Parameters,
			qubits: sig.Targets,
		}
	}

	for name := range constant.Numbers() {
		c.env.symbols[name] = symbol{
			kind: "constant",
		}
	}

	c.env.symbols["sizeof"] = symbol{kind: "function"}
	for name, arity := range value.Builtins {
		c.env.symbols[name] = symbol{
			kind:   "function",
			params: arity,
		}
	}

	return c
}

func (c *compiler) compile(text string) (*ir.Circuit, error) {
	program, err := xparser.Parse(text)
	if err != nil {
		return nil, err
	}

	var version string
	if program.Version() != nil {
		version = program.Version().VersionSpecifier().GetText()
		if version != "3" && version != "3.0" && version != "3.1" {
			return nil, fmt.Errorf("OpenQASM version %q: %w", version, ErrNotSupported)
		}
	}

	ops, err := c.statements(program.AllStatementOrScope())
	if err != nil {
		return nil, err
	}

	circuit := &ir.Circuit{
		Version: version,
		Ops:     ops,
	}

	if err := ir.Validate(circuit); err != nil {
		return nil, err
	}

	return circuit, nil
}

func (c *compiler) enclosed() *compiler {
	enclosed := *c
	enclosed.env = newScope(c.env)
	return &enclosed
}
