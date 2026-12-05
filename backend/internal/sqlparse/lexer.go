// Package sqlparse is the SQL translator: Lexer -> Scoped AST -> Lowering.
//
// Dependency direction is one way: sqlparse imports catalog (statistics) and
// cost (plan spec), while catalog and cost never touch SQL text. The proxy must
// not import this package at all.
package sqlparse

import (
	"fmt"
	"strings"
)

// Position is a 1-based source location used in every error, so the UI can point
// at the token the visitor has to fix.
type Position struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

func (p Position) String() string { return fmt.Sprintf("line %d, column %d", p.Line, p.Column) }

// Kind enumerates the DFA's accepting states.
type Kind uint8

const (
	KindEOF Kind = iota
	KindIdent
	KindNumber
	KindString
	KindOperator
	KindComma
	KindLParen
	KindRParen
	KindDot
	KindStar
)

// Token is one lexeme plus the position where it started.
type Token struct {
	Kind   Kind
	Text   string
	Pos    Position
	Quoted bool
}

// IsKeyword only matches unquoted identifiers: "select" quoted is a column.
func (t Token) IsKeyword(kw string) bool {
	return t.Kind == KindIdent && !t.Quoted && strings.EqualFold(t.Text, kw)
}

func (t Token) describe() string {
	if t.Kind == KindEOF {
		return "end of query"
	}
	return fmt.Sprintf("%q", t.Text)
}

// Lex scans src into tokens. It is a hand-written DFA: every state consumes one
// rune, so the automaton can be audited transition by transition in lexer_test.go.
func Lex(src string) ([]Token, error) {
	l := &lexer{src: []rune(src), line: 1, col: 1}
	var out []Token
	for {
		tok, err := l.next()
		if err != nil {
			return nil, err
		}
		out = append(out, tok)
		if tok.Kind == KindEOF {
			return out, nil
		}
	}
}

type lexer struct {
	src  []rune
	i    int
	line int
	col  int
}

func (l *lexer) pos() Position { return Position{Line: l.line, Column: l.col} }

func (l *lexer) peek() (rune, bool) {
	if l.i >= len(l.src) {
		return 0, false
	}
	return l.src[l.i], true
}

func (l *lexer) advance() rune {
	r := l.src[l.i]
	l.i++
	if r == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return r
}

func (l *lexer) hasPrefix(prefix string) bool {
	runes := []rune(prefix)
	if l.i+len(runes) > len(l.src) {
		return false
	}
	for k, r := range runes {
		if l.src[l.i+k] != r {
			return false
		}
	}
	return true
}

func (l *lexer) next() (Token, error) {
	for {
		r, ok := l.peek()
		if !ok {
			return Token{Kind: KindEOF, Pos: l.pos()}, nil
		}
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			l.advance()
			continue
		case r == '-' && l.hasPrefix("--"):
			for {
				c, ok := l.peek()
				if !ok || c == '\n' {
					break
				}
				l.advance()
			}
			continue
		case r == '/' && l.hasPrefix("/*"):
			start := l.pos()
			l.advance()
			l.advance()
			closed := false
			for {
				c, ok := l.peek()
				if !ok {
					break
				}
				if c == '*' && l.hasPrefix("*/") {
					l.advance()
					l.advance()
					closed = true
					break
				}
				l.advance()
			}
			if !closed {
				return Token{}, fmt.Errorf("%s: unterminated block comment", start)
			}
			continue
		case r == ';':
			l.advance()
			return Token{Kind: KindEOF, Pos: l.pos()}, nil
		}
		break
	}

	start := l.pos()
	r, _ := l.peek()

	switch {
	case r == '\'':
		return l.lexString()
	case r == '"' || r == '`' || r == '[':
		return l.lexQuotedIdent()
	case r >= '0' && r <= '9':
		return l.lexNumber()
	case isIdentStart(r):
		return l.lexWord()
	}

	switch r {
	case ',':
		l.advance()
		return Token{Kind: KindComma, Text: ",", Pos: start}, nil
	case '(':
		l.advance()
		return Token{Kind: KindLParen, Text: "(", Pos: start}, nil
	case ')':
		l.advance()
		return Token{Kind: KindRParen, Text: ")", Pos: start}, nil
	case '.':
		l.advance()
		return Token{Kind: KindDot, Text: ".", Pos: start}, nil
	case '*':
		l.advance()
		return Token{Kind: KindStar, Text: "*", Pos: start}, nil
	case '=', '<', '>', '!', '+', '-', '/', '%', '|', '#', '@', '?', '~', ':':
		return l.lexOperator()
	}

	return Token{}, fmt.Errorf("%s: unexpected character %q", start, string(r))
}

func (l *lexer) lexString() (Token, error) {
	start := l.pos()
	l.advance()
	var b strings.Builder
	for {
		r, ok := l.peek()
		if !ok {
			return Token{}, fmt.Errorf("%s: unterminated string literal", start)
		}
		l.advance()
		if r == '\'' {
			if c, ok := l.peek(); ok && c == '\'' {
				l.advance()
				b.WriteRune('\'')
				continue
			}
			return Token{Kind: KindString, Text: b.String(), Pos: start}, nil
		}
		b.WriteRune(r)
	}
}

func (l *lexer) lexQuotedIdent() (Token, error) {
	start := l.pos()
	open := l.advance()
	closer := open
	if open == '[' {
		closer = ']'
	}
	var b strings.Builder
	for {
		r, ok := l.peek()
		if !ok {
			return Token{}, fmt.Errorf("%s: unterminated quoted identifier", start)
		}
		l.advance()
		if r == closer {
			return Token{Kind: KindIdent, Text: b.String(), Pos: start, Quoted: true}, nil
		}
		b.WriteRune(r)
	}
}

func (l *lexer) lexNumber() (Token, error) {
	start := l.pos()
	var b strings.Builder
	for {
		r, ok := l.peek()
		if !ok || !((r >= '0' && r <= '9') || r == '.') {
			break
		}
		b.WriteRune(l.advance())
	}
	return Token{Kind: KindNumber, Text: b.String(), Pos: start}, nil
}

func (l *lexer) lexWord() (Token, error) {
	start := l.pos()
	var b strings.Builder
	for {
		r, ok := l.peek()
		if !ok || !isIdentPart(r) {
			break
		}
		b.WriteRune(l.advance())
	}
	return Token{Kind: KindIdent, Text: b.String(), Pos: start}, nil
}

// lexOperator matches the longest operator the DFA recognises. `--` and `/*`
// never reach here: the comment states in next() consume them first.
func (l *lexer) lexOperator() (Token, error) {
	start := l.pos()
	for _, op := range []string{"->>", "#>>", "!~*", "?|", "?&", "@>", "<@", "<>", "<=", ">=", "!=", "!~", "~*", "->", "#>", "::", "||"} {
		if l.matchOperator(op) {
			return Token{Kind: KindOperator, Text: op, Pos: start}, nil
		}
	}
	first := l.advance()
	switch first {
	case '=', '<', '>', '!', '+', '-', '/', '%', '|', '#', '@', '?', '~', ':':
		return Token{Kind: KindOperator, Text: string(first), Pos: start}, nil
	}
	return Token{}, fmt.Errorf("%s: unexpected operator %q", start, string(first))
}

// matchOperator consumes op when it is the next input.
func (l *lexer) matchOperator(op string) bool {
	if !l.hasPrefix(op) {
		return false
	}
	for range []rune(op) {
		l.advance()
	}
	return true
}

func isIdentStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isIdentPart(r rune) bool {
	return isIdentStart(r) || (r >= '0' && r <= '9') || r == '$'
}
