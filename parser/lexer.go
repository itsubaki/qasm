package parser

import (
	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/listener"
)

// Lex lexes the input text and returns the list of tokens.
func Lex(text string) []antlr.Token {
	lexer := parser.Newqasm3Lexer(antlr.NewInputStream(text))
	return lexer.GetAllTokens()
}

// LexWithError returns all tokens or the first lexical error.
// It does not check whether the tokens form a valid program.
func LexWithError(text string) ([]antlr.Token, error) {
	errs := &listener.ErrorListener{}
	lexer := parser.Newqasm3Lexer(antlr.NewInputStream(text))
	setErrorListener(lexer, errs)

	tokens := lexer.GetAllTokens()
	if len(errs.Errors) > 0 {
		return nil, errs.Errors[0]
	}

	return tokens, nil
}

func setErrorListener(r antlr.Recognizer, errs *listener.ErrorListener) {
	r.RemoveErrorListeners()
	r.AddErrorListener(errs)
}
