package sqlparse

import (
	"fmt"
	"strings"
)

// unsupported lists constructs outside the supported subset. Naming them keeps
// the error actionable instead of "unexpected token".
var unsupported = map[string]string{
	"union":     "UNION",
	"intersect": "INTERSECT",
	"except":    "EXCEPT",
	"having":    "HAVING",
	"group":     "GROUP BY",
	"order":     "ORDER BY",
	"limit":     "LIMIT",
	"offset":    "OFFSET",
	"distinct":  "DISTINCT",
	"with":      "WITH (common table expressions)",
	"window":    "window functions",
	"fetch":     "FETCH",
	"returning": "RETURNING",
	"insert":    "INSERT",
	"update":    "UPDATE",
	"delete":    "DELETE",
}

// reserved ends an implicit table alias.
var reserved = map[string]bool{
	"from": true, "where": true, "join": true, "inner": true, "left": true,
	"right": true, "full": true, "cross": true, "on": true, "and": true,
	"or": true, "not": true, "like": true, "as": true, "order": true,
	"group": true, "having": true, "union": true, "limit": true, "offset": true,
	"select": true, "into": true, "intersect": true, "except": true,
	"with": true, "distinct": true,
}

// Parse is a recursive descent parser over tokens. Precedence: AND binds
// tighter than OR, and parentheses group.
func Parse(tokens []Token) (*SelectStmt, error) {
	p := &parser{tokens: tokens}
	stmt := &SelectStmt{}
	if err := p.parseSelect(stmt); err != nil {
		return nil, err
	}
	return stmt, nil
}

// maxNestDepth bounds parenthesised expressions. A pathological query like
// `((((...))))` otherwise recurses through parsePredicate -> parseExpr until
// the worker's stack overflows, which is a cheap DoS against the tab.
const maxNestDepth = 64

type parser struct {
	tokens []Token
	i      int
	depth  int
}

func (p *parser) peek() Token {
	if p.i >= len(p.tokens) {
		return Token{Kind: KindEOF, Pos: Position{Line: 1, Column: 1}}
	}
	return p.tokens[p.i]
}

func (p *parser) next() Token {
	tok := p.peek()
	if p.i < len(p.tokens) {
		p.i++
	}
	return tok
}

func (p *parser) errorf(tok Token, format string, args ...any) error {
	return fmt.Errorf("%s: %s", tok.Pos, fmt.Sprintf(format, args...))
}

func (p *parser) unsupportedToken(tok Token) error {
	if tok.Kind == KindIdent {
		if name, ok := unsupported[strings.ToLower(tok.Text)]; ok {
			return p.errorf(tok, "%s is not supported by this query subset", name)
		}
	}
	if tok.Kind == KindLParen {
		return p.errorf(tok, "subqueries and parenthesised table sources are not supported")
	}
	return p.errorf(tok, "unexpected %s", tok.describe())
}

func (p *parser) parseSelect(stmt *SelectStmt) error {
	if tok := p.peek(); !tok.IsKeyword("select") {
		return p.errorf(tok, "expected SELECT, found %s", tok.describe())
	}
	p.next()

	if tok := p.peek(); tok.Kind == KindStar {
		p.next()
	} else {
		for {
			// Catch SELECT DISTINCT and friends here: they would otherwise be
			// read as a column name and produce a confusing FROM error.
			if tok := p.peek(); tok.Kind == KindIdent && !tok.Quoted {
				if name, ok := unsupported[strings.ToLower(tok.Text)]; ok {
					return p.errorf(tok, "%s is not supported by this query subset", name)
				}
			}
			ref, err := p.parseColumnRef()
			if err != nil {
				return err
			}
			stmt.Select = append(stmt.Select, ref)
			if p.peek().Kind != KindComma {
				break
			}
			p.next()
		}
	}

	if tok := p.peek(); !tok.IsKeyword("from") {
		return p.errorf(tok, "expected FROM, found %s", tok.describe())
	}
	p.next()

	from, err := p.parseTableRef()
	if err != nil {
		return err
	}
	stmt.From = from

	for {
		tok := p.peek()
		switch {
		case tok.IsKeyword("join"), tok.IsKeyword("inner"), tok.IsKeyword("left"), tok.IsKeyword("right"):
			join, err := p.parseJoin()
			if err != nil {
				return err
			}
			stmt.Joins = append(stmt.Joins, join)
			continue
		case tok.IsKeyword("cross"), tok.IsKeyword("full"), tok.IsKeyword("outer"):
			return p.errorf(tok, "%s joins are not supported", strings.ToUpper(tok.Text))
		}
		break
	}

	if tok := p.peek(); tok.IsKeyword("where") {
		p.next()
		where, err := p.parseExpr()
		if err != nil {
			return err
		}
		stmt.Where = where
	}

	if tok := p.peek(); tok.Kind != KindEOF {
		return p.unsupportedToken(tok)
	}
	return nil
}

func (p *parser) parseTableRef() (TableRef, error) {
	tok := p.peek()
	if tok.Kind != KindIdent {
		if tok.Kind == KindLParen {
			return TableRef{}, p.errorf(tok, "subqueries and parenthesised table sources are not supported")
		}
		return TableRef{}, p.errorf(tok, "expected a table name, found %s", tok.describe())
	}
	p.next()
	ref := TableRef{Name: tok.Text, Pos: tok.Pos}

	if next := p.peek(); next.IsKeyword("as") {
		p.next()
		alias := p.peek()
		if alias.Kind != KindIdent {
			return TableRef{}, p.errorf(alias, "expected an alias after AS, found %s", alias.describe())
		}
		p.next()
		ref.Alias = alias.Text
	} else if next.Kind == KindIdent && !reserved[strings.ToLower(next.Text)] {
		p.next()
		ref.Alias = next.Text
	}
	return ref, nil
}

func (p *parser) parseJoin() (JoinClause, error) {
	tok := p.peek()
	join := JoinClause{Type: "INNER", Pos: tok.Pos}

	switch {
	case tok.IsKeyword("inner"):
		p.next()
	case tok.IsKeyword("left"):
		p.next()
		join.Type = "LEFT"
	case tok.IsKeyword("right"):
		p.next()
		join.Type = "RIGHT"
	}

	if outer := p.peek(); outer.IsKeyword("outer") {
		p.next()
	}

	if tok := p.peek(); !tok.IsKeyword("join") {
		return JoinClause{}, p.errorf(tok, "expected JOIN, found %s", tok.describe())
	}
	p.next()

	table, err := p.parseTableRef()
	if err != nil {
		return JoinClause{}, err
	}
	join.Table = table

	if tok := p.peek(); !tok.IsKeyword("on") {
		return JoinClause{}, p.errorf(tok, "expected ON after JOIN %s, found %s", table.Name, tok.describe())
	}
	p.next()

	on, err := p.parseExpr()
	if err != nil {
		return JoinClause{}, err
	}
	join.On = on
	return join, nil
}

func (p *parser) parseExpr() (Expr, error) { return p.parseOr() }

func (p *parser) parseOr() (Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().IsKeyword("or") {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &OrExpr{Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (Expr, error) {
	left, err := p.parsePredicate()
	if err != nil {
		return nil, err
	}
	for p.peek().IsKeyword("and") {
		p.next()
		right, err := p.parsePredicate()
		if err != nil {
			return nil, err
		}
		left = &AndExpr{Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parsePredicate() (Expr, error) {
	tok := p.peek()
	if tok.Kind == KindLParen {
		p.depth++
		if p.depth > maxNestDepth {
			p.depth--
			return nil, p.errorf(tok, "expression nesting exceeds %d levels", maxNestDepth)
		}
		p.next()
		inner, err := p.parseExpr()
		if err != nil {
			p.depth--
			return nil, err
		}
		if close := p.peek(); close.Kind != KindRParen {
			p.depth--
			return nil, p.errorf(close, "expected ), found %s", close.describe())
		}
		p.next()
		p.depth--
		return inner, nil
	}

	column, err := p.parseColumnRef()
	if err != nil {
		return nil, err
	}

	tok = p.peek()
	switch {
	case tok.IsKeyword("like"):
		p.next()
		return p.parseLike(column, false)
	case tok.IsKeyword("not"):
		p.next()
		if next := p.peek(); !next.IsKeyword("like") {
			return nil, p.errorf(next, "only NOT LIKE is supported, found %s", next.describe())
		}
		p.next()
		return p.parseLike(column, true)
	case tok.Kind == KindOperator:
		p.next()
		// `col = other_col` is a join predicate; `col = value` is a filter.
		if next := p.peek(); next.Kind == KindIdent && !next.IsKeyword("null") {
			other, err := p.parseColumnRef()
			if err != nil {
				return nil, err
			}
			return &CompareExpr{Column: column, Op: tok.Text, Other: &other}, nil
		}
		value, err := p.parseLiteral()
		if err != nil {
			return nil, err
		}
		return &CompareExpr{Column: column, Op: tok.Text, Literal: &value}, nil
	}
	return nil, p.errorf(tok, "expected a comparison operator after %s, found %s", column.Name, tok.describe())
}

func (p *parser) parseLike(column ColumnRef, negated bool) (Expr, error) {
	pattern, err := p.parseLiteral()
	if err != nil {
		return nil, err
	}
	if pattern.Kind != "string" {
		return nil, p.errorf(Token{Pos: pattern.Pos}, "LIKE needs a string pattern")
	}
	return &LikeExpr{Column: column, Negated: negated, Pattern: pattern}, nil
}

func (p *parser) parseColumnRef() (ColumnRef, error) {
	tok := p.peek()
	if tok.Kind != KindIdent {
		return ColumnRef{}, p.errorf(tok, "expected a column name, found %s", tok.describe())
	}
	p.next()
	ref := ColumnRef{Name: tok.Text, Pos: tok.Pos}
	if dot := p.peek(); dot.Kind == KindDot {
		p.next()
		name := p.peek()
		if name.Kind != KindIdent {
			return ColumnRef{}, p.errorf(name, "expected a column name after '.', found %s", name.describe())
		}
		p.next()
		ref.Table = tok.Text
		ref.Name = name.Text
		ref.Pos = name.Pos
	}
	return ref, nil
}

func (p *parser) parseLiteral() (Literal, error) {
	tok := p.peek()
	switch tok.Kind {
	case KindString:
		p.next()
		return Literal{Kind: "string", Text: tok.Text, Pos: tok.Pos}, nil
	case KindNumber:
		p.next()
		return Literal{Kind: "number", Text: tok.Text, Pos: tok.Pos}, nil
	case KindIdent:
		if tok.IsKeyword("null") {
			p.next()
			return Literal{Kind: "null", Pos: tok.Pos}, nil
		}
	}
	return Literal{}, p.errorf(tok, "expected a literal value, found %s", tok.describe())
}
