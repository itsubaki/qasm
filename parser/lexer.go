package parser

import (
	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/listener"
)

func lexerFor(text string, errs *listener.ErrorListener) interface {
	antlr.Lexer
	GetAllTokens() []antlr.Token
} {
	lexer := parser.Newqasm3Lexer(antlr.NewInputStream(text))
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(errs)
	return lexer
}

// Lex returns all tokens or the first lexical error.
// It does not check whether the tokens form a valid program.
func Lex(text string) ([]antlr.Token, error) {
	errs := &listener.ErrorListener{}
	lexer := lexerFor(text, errs)
	tokens := lexer.GetAllTokens()
	if len(errs.Errors) > 0 {
		return nil, errs.Errors[0]
	}

	return tokens, nil
}
