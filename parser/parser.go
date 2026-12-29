package parser

import (
	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/listener"
)

// Program keeps the syntax tree and original tokens together for source tools.
type Program struct {
	Tree   parser.IProgramContext
	Tokens *antlr.CommonTokenStream
	parser antlr.Parser
}

func ParseProgram(text string) (*Program, error) {
	errs := &listener.ErrorListener{}
	stream := antlr.NewCommonTokenStream(lexerFor(text, errs), antlr.TokenDefaultChannel)
	p := parser.Newqasm3Parser(stream)
	p.RemoveErrorListeners()
	p.AddErrorListener(errs)
	tree := p.Program()
	if len(errs.Errors) > 0 {
		return nil, errs.Errors[0]
	}

	return &Program{
		Tree:   tree,
		Tokens: stream,
		parser: p,
	}, nil
}

// Parse returns the syntax tree of a program.
func Parse(text string) (parser.IProgramContext, error) {
	program, err := ParseProgram(text)
	if err != nil {
		return nil, err
	}

	return program.Tree, nil
}

// StringTree returns the tree in ANTLR's textual form.
func StringTree(text string) (string, error) {
	program, err := ParseProgram(text)
	if err != nil {
		return "", err
	}

	return program.Tree.ToStringTree(nil, program.parser), nil
}
