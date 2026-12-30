package compiler

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/ir"
	xparser "github.com/itsubaki/qasm/parser"
)

func (c *compiler) include(ctx *parser.IncludeStatementContext) ([]ir.Op, error) {
	// StringLiteral allows either delimiter and has no escape sequences.
	literal := ctx.StringLiteral().GetText()
	name := literal[1 : len(literal)-1]

	if !c.fileIncludes {
		if name != "stdgates.inc" {
			return nil, fmt.Errorf("include %q: %w", name, ErrIncludeNotAllowed)
		}

		return c.includeStandardGates()
	}

	text, path, err := func(dir, name string) ([]byte, string, error) {
		path := name
		if !filepath.IsAbs(name) {
			path = filepath.Join(dir, name)
		}

		text, err := os.ReadFile(path)
		if err != nil && path != name {
			text, err := os.ReadFile(name)
			return text, name, err
		}

		return text, path, err
	}(c.dir, name)
	if errors.Is(err, os.ErrNotExist) && name == "stdgates.inc" {
		return c.includeStandardGates()
	}

	if err != nil {
		return nil, fmt.Errorf("include %q: %w", name, err)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	symlinks, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, err
	}

	if c.includes[symlinks] {
		return nil, fmt.Errorf("cyclic include %q", name)
	}

	c.includes[symlinks] = true
	defer delete(c.includes, symlinks)

	program, err := xparser.Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("include %q: %w", name, err)
	}

	if program.Version() != nil {
		return nil, fmt.Errorf("include %q contains a version declaration", name)
	}

	included := *c
	included.dir = filepath.Dir(symlinks)
	return included.statements(program.AllStatementOrScope())
}

func (c *compiler) includeStandardGates() ([]ir.Op, error) {
	program, err := xparser.Parse(standardGates)
	if err != nil {
		return nil, err
	}

	return c.statements(program.AllStatementOrScope())
}
