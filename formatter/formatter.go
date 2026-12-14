// Package formatter formats OpenQASM source without evaluating it. Blocks use
// four-space indentation, statements occupy separate lines, and operators and
// comma-separated lists use consistent spacing. Explicit line breaks and blank
// lines between tokens are preserved. Comments, literals, directive payloads,
// and opaque calibration bodies retain their contents.
// Consecutive gate definitions and consecutive if statements are separated by
// at least one blank line.
package formatter

import (
	"strings"

	"github.com/antlr4-go/antlr/v4"
	"github.com/itsubaki/qasm/gen/parser"
	"github.com/itsubaki/qasm/listener"
)

type braceKind uint8

const (
	scopeOpen braceKind = iota + 1
	scopeClose
	calibrationOpen
	calibrationClose
)

type spacing uint8

const (
	adjacent spacing = iota
	space
	newline
)

// Formatter records syntax information while walking a parsed program. Use New
// with the program's token stream, walk the program with ParseTreeWalkerDefault,
// then call Format. The package-level Format function performs all three steps.
// A Formatter belongs to one program and is not safe for concurrent use.
type Formatter struct {
	*parser.Baseqasm3ParserListener
	tokens  *antlr.CommonTokenStream
	names   []string
	braces  map[int]braceKind
	unary   map[int]bool
	tight   map[int]bool
	before  map[int]bool
	after   map[int]bool
	blank   map[int]bool
	indents map[int]int
}

func New(tokens *antlr.CommonTokenStream) *Formatter {
	return &Formatter{
		Baseqasm3ParserListener: &parser.Baseqasm3ParserListener{},
		tokens:                  tokens,
		names:                   tokens.GetTokenSource().(antlr.Lexer).GetSymbolicNames(),
		braces:                  make(map[int]braceKind),
		unary:                   make(map[int]bool),
		tight:                   make(map[int]bool),
		before:                  make(map[int]bool),
		after:                   make(map[int]bool),
		blank:                   make(map[int]bool),
		indents:                 make(map[int]int),
	}
}

// Format returns formatted source, or an error for invalid lexical or syntactic
// input. It does not perform semantic checks or resolve includes. Nonempty
// output ends in a newline; formatting an empty program returns an empty string.
func Format(text string) (string, error) {
	errors := &listener.ErrorListener{}
	lexer := parser.Newqasm3Lexer(antlr.NewInputStream(text))
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(errors)

	stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
	p := parser.Newqasm3Parser(stream)
	p.RemoveErrorListeners()
	p.AddErrorListener(errors)

	tree := p.Program()
	if len(errors.Errors) > 0 {
		return "", errors.Errors[0]
	}

	f := New(stream)
	antlr.ParseTreeWalkerDefault.Walk(f, tree)
	return f.Format(), nil
}

// EnterEveryRule records the context that cannot be inferred from punctuation:
// block braces versus literal braces, unary operators, and unbraced bodies.
func (f *Formatter) EnterEveryRule(ctx antlr.ParserRuleContext) {
	switch ctx := ctx.(type) {
	case *parser.ProgramContext:
		f.separateStatements(ctx.AllStatementOrScope())
	case *parser.ScopeContext:
		f.scope(ctx.GetStart(), ctx.GetStop())
		f.separateStatements(ctx.AllStatementOrScope())
	case *parser.SwitchStatementContext:
		f.scope(ctx.LBRACE().GetSymbol(), ctx.RBRACE().GetSymbol())
	case *parser.CalStatementContext:
		f.calibration(ctx.LBRACE().GetSymbol(), ctx.RBRACE().GetSymbol())
	case *parser.DefcalStatementContext:
		f.calibration(ctx.LBRACE().GetSymbol(), ctx.RBRACE().GetSymbol())
	case *parser.UnaryExpressionContext:
		f.unary[ctx.GetOp().GetTokenIndex()] = true
	case *parser.IfStatementContext:
		f.body(ctx.GetIf_body())
		if body := ctx.GetElse_body(); body != nil {
			// Keep an else-if chain at the enclosing indentation level.
			statement := body.Statement()
			if statement == nil || statement.IfStatement() == nil || len(statement.AllAnnotation()) > 0 {
				f.body(body)
			}

			if ctx.GetIf_body().Scope() == nil {
				f.before[ctx.ELSE().GetSymbol().GetTokenIndex()] = true
			}
		}
	case *parser.ForStatementContext:
		f.body(ctx.GetBody())
	case *parser.WhileStatementContext:
		f.body(ctx.GetBody())
	case *parser.AnnotationContext, *parser.PragmaContext:
		f.before[ctx.GetStart().GetTokenIndex()] = true
		f.after[ctx.GetStop().GetTokenIndex()] = true
	}

	// Parentheses in calls, casts, and definitions attach to their names.
	// Parenthesized expressions and control-flow conditions use normal spacing.
	switch ctx.(type) {
	case *parser.CallExpressionContext, *parser.CastExpressionContext,
		*parser.DurationofExpressionContext, *parser.GateCallStatementContext,
		*parser.GateStatementContext, *parser.DefStatementContext,
		*parser.ExternStatementContext, *parser.GateModifierContext,
		*parser.QuantumCallExpressionContext, *parser.DefcalStatementContext:
		for _, child := range ctx.GetChildren() {
			if token, ok := child.(antlr.TerminalNode); ok && f.symbol(token.GetSymbol()) == "LPAREN" {
				f.tight[token.GetSymbol().GetTokenIndex()] = true
			}
		}
	}

	// Continuation lines inside expressions and argument lists are indented
	// independently of blocks. durationof already contains an indented scope.
	if _, ok := ctx.(*parser.DurationofExpressionContext); ok {
		return
	}

	var literal bool
	switch ctx.(type) {
	case *parser.ArrayLiteralContext, *parser.SetExpressionContext:
		literal = true
	}

	var open antlr.Token
	for _, child := range ctx.GetChildren() {
		token, ok := child.(antlr.TerminalNode)
		if !ok {
			continue
		}

		symbol := token.GetSymbol()
		switch f.symbol(symbol) {
		case "LPAREN", "LBRACKET":
			open = symbol
		case "LBRACE":
			if literal {
				open = symbol
			}
		case "RPAREN", "RBRACKET", "RBRACE":
			if open != nil {
				f.indents[open.GetTokenIndex()+1]++
				f.indents[symbol.GetTokenIndex()]--
				open = nil
			}
		}
	}
}

func (f *Formatter) separateStatements(statements []parser.IStatementOrScopeContext) {
	for i := 1; i < len(statements); i++ {
		previous, current := statements[i-1].Statement(), statements[i].Statement()
		if previous == nil || current == nil {
			continue
		}

		gates := previous.GateStatement() != nil && current.GateStatement() != nil
		conditionals := previous.IfStatement() != nil && current.IfStatement() != nil
		if !gates && !conditionals {
			continue
		}

		start := current.GetStart().GetTokenIndex()
		// Leave trailing comments with the previous statement and leading
		// comments and annotations with the next statement.
		for j := previous.GetStop().GetTokenIndex() + 1; j < start; j++ {
			token := f.tokens.Get(j)
			if comment(token) && token.GetLine() > endLine(previous.GetStop()) {
				start = j
				break
			}
		}

		f.blank[start] = true
	}
}

func (f *Formatter) scope(open, close antlr.Token) {
	start, stop := open.GetTokenIndex(), close.GetTokenIndex()
	f.braces[start], f.braces[stop] = scopeOpen, scopeClose
	f.indents[start+1]++
	f.indents[stop]--
}

func (f *Formatter) calibration(open, close antlr.Token) {
	f.braces[open.GetTokenIndex()] = calibrationOpen
	f.braces[close.GetTokenIndex()] = calibrationClose
}

func (f *Formatter) body(ctx parser.IStatementOrScopeContext) {
	if ctx.Scope() != nil {
		return
	}

	start, stop := ctx.GetStart().GetTokenIndex(), ctx.GetStop().GetTokenIndex()
	f.before[start] = true
	// Include comments between the header and the first body token.
	begin := start
	for begin > 0 && f.tokens.Get(begin-1).GetChannel() != antlr.TokenDefaultChannel {
		begin--
	}

	f.indents[begin]++
	f.indents[stop+1]--
}

// Format renders the syntax recorded by a parse-tree walk. It can be called
// repeatedly and does not modify the token stream or the parsed program.
func (f *Formatter) Format() string {
	f.tokens.Fill()
	var out sourceWriter
	var previous, code antlr.Token
	var indent int
	var pending bool

	for _, token := range f.tokens.GetAllTokens() {
		index, kind := token.GetTokenIndex(), f.symbol(token)
		indent += f.indents[index]
		if token.GetTokenType() == antlr.TokenEOF {
			break
		}

		gap := adjacent
		var lines int
		if previous != nil {
			gap = f.spacing(previous, token)
			lines = token.GetLine() - endLine(previous)
		}

		if f.blank[index] {
			lines = max(lines, 2)
		}

		if comment(token) {
			if previous != nil && token.GetLine() == endLine(previous) && !f.after[previous.GetTokenIndex()] && !lineComment(previous) {
				gap = space
			} else {
				gap = newline
			}

			out.newlines(lines)
			out.write(token.GetText(), indent, gap, false)
			pending = pending || lineComment(token)
			previous = token
			continue
		}

		if pending {
			continuation := code != nil && (f.braces[code.GetTokenIndex()] == scopeClose && (kind == "ELSE" || kind == "RPAREN") ||
				f.braces[code.GetTokenIndex()] == scopeOpen && f.braces[index] == scopeClose)
			if !continuation {
				gap = newline
			}
		}

		if f.before[index] {
			gap = newline
		}

		raw := kind == "CalibrationBlock" || f.braces[index] == calibrationClose
		if !raw {
			out.newlines(lines)
		}

		out.write(token.GetText(), indent, gap, raw)
		pending = kind == "SEMICOLON" || f.braces[index] == scopeOpen || f.braces[index] == scopeClose || f.braces[index] == calibrationClose || f.after[index]
		previous, code = token, token
	}

	return out.finish()
}

func (f *Formatter) spacing(previous, token antlr.Token) spacing {
	left, right := f.symbol(previous), f.symbol(token)
	before, after := f.braces[previous.GetTokenIndex()], f.braces[token.GetTokenIndex()]
	if before == calibrationOpen || left == "CalibrationBlock" || after == calibrationClose {
		return adjacent
	}

	if comment(previous) {
		if lineComment(previous) || token.GetLine() > endLine(previous) {
			return newline
		}

		return space
	}

	if after == scopeClose {
		if before == scopeOpen {
			return adjacent
		}

		return newline
	}

	if before == scopeOpen {
		return newline
	}

	if before == scopeClose {
		switch right {
		case "ELSE":
			return space
		case "RPAREN":
			return adjacent
		default:
			return newline
		}
	}

	if right == "SEMICOLON" || right == "COMMA" || right == "RPAREN" || right == "RBRACKET" || right == "RBRACE" {
		return adjacent
	}

	if left == "LPAREN" || left == "LBRACKET" || left == "LBRACE" {
		return adjacent
	}

	if left == "COLON" || right == "COLON" {
		return adjacent
	}

	if f.tight[token.GetTokenIndex()] {
		return adjacent
	}

	if f.unary[previous.GetTokenIndex()] {
		// Adjacent plus signs would be lexed as the concatenation operator.
		if (left == "PLUS" || left == "MINUS") && (right == "PLUS" || right == "MINUS") {
			return space
		}

		return adjacent
	}

	if right == "LBRACKET" && left != "IN" {
		return adjacent
	}

	return space
}

func (f *Formatter) symbol(token antlr.Token) string {
	kind := token.GetTokenType()
	if kind < 0 || kind >= len(f.names) {
		return ""
	}

	return f.names[kind]
}

func comment(token antlr.Token) bool {
	return token.GetChannel() != antlr.TokenDefaultChannel
}

func lineComment(token antlr.Token) bool {
	return comment(token) && strings.HasPrefix(token.GetText(), "//")
}

func endLine(token antlr.Token) int {
	return token.GetLine() + strings.Count(token.GetText(), "\n")
}

type sourceWriter struct {
	text strings.Builder
	last byte
}

func (w *sourceWriter) newlines(count int) {
	if count <= 0 || w.text.Len() == 0 {
		return
	}

	w.text.WriteString(strings.Repeat("\n", count))
	w.last = '\n'
}

func (w *sourceWriter) write(text string, indent int, gap spacing, raw bool) {
	if w.text.Len() > 0 {
		switch gap {
		case newline:
			if w.last != '\n' {
				w.text.WriteByte('\n')
				w.last = '\n'
			}
		case space:
			if w.last != '\n' && w.last != ' ' && w.last != '\t' {
				w.text.WriteByte(' ')
				w.last = ' '
			}
		}
	}

	if !raw && (w.text.Len() == 0 || w.last == '\n') && indent > 0 {
		w.text.WriteString(strings.Repeat("    ", indent))
	}

	w.text.WriteString(text)
	if len(text) > 0 {
		w.last = text[len(text)-1]
	}
}

func (w *sourceWriter) finish() string {
	if w.text.Len() > 0 && w.last != '\n' {
		w.text.WriteByte('\n')
	}

	return w.text.String()
}
