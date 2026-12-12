package sqlparse

import (
	"fmt"
	"strconv"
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
	// Query features added by ParseQuery. They still end an implicit alias.
	"by": true, "all": true, "exists": true, "in": true, "recursive": true,
	"over": true, "partition": true, "window": true, "asc": true, "desc": true,
	"nulls": true, "first": true, "last": true, "rows": true, "range": true,
	"groups": true, "qualify": true, "fetch": true, "top": true, "filter": true,
	"between": true, "ilike": true, "rollup": true, "cube": true,
	"grouping": true, "sets": true, "ties": true, "percent": true, "is": true,
}

// maxQueryDepth bounds CTE/derived/subquery nesting for ParseQuery. The batch
// layer enforces the same 16-level cap lexically before parsing.
const maxQueryDepth = 16

// Parse is the single-block entry point kept by the compileSql contract. It
// rejects WITH, set operations, derived tables and the advanced clauses; the
// batch analyzer uses ParseQuery instead.
func Parse(tokens []Token) (*SelectStmt, error) {
	p := &parser{tokens: tokens}
	stmt := &SelectStmt{}
	if err := p.parseSelect(stmt); err != nil {
		return nil, err
	}
	// The single-block compileSql ABI cannot cost a subquery; the batch planner
	// (ParseQuery + internal/planner) handles those statements.
	if HasSubquery(stmt.Where) {
		return nil, p.errorf(Token{Pos: stmt.From.Pos}, "subqueries need the batch analyzer")
	}
	for _, join := range stmt.Joins {
		if HasSubquery(join.On) {
			return nil, p.errorf(Token{Pos: join.Pos}, "subqueries need the batch analyzer")
		}
	}
	return stmt, nil
}

// ParseQuery parses a full query: optional WITH [RECURSIVE], set operations,
// derived tables, subqueries, and the block clauses the batch planner costs.
func ParseQuery(tokens []Token) (*SelectStmt, error) {
	p := &parser{tokens: tokens}
	stmt, err := p.parseQuery()
	if err != nil {
		return nil, err
	}
	if tok := p.peek(); tok.Kind != KindEOF {
		return nil, p.unsupportedToken(tok)
	}
	return stmt, nil
}

func (p *parser) parseQuery() (*SelectStmt, error) {
	p.qdepth++
	defer func() { p.qdepth-- }()
	if p.qdepth > maxQueryDepth {
		return nil, p.errorf(p.peek(), "query nesting exceeds %d levels", maxQueryDepth)
	}

	var ctes []CTE
	recursive := false
	if p.peek().IsKeyword("with") {
		p.next()
		if p.peek().IsKeyword("recursive") {
			p.next()
			recursive = true
		}
		for {
			cte, err := p.parseCTE()
			if err != nil {
				return nil, err
			}
			ctes = append(ctes, cte)
			if p.peek().Kind != KindComma {
				break
			}
			p.next()
		}
	}

	body, err := p.parseSetExpr()
	if err != nil {
		return nil, err
	}
	body.CTEs = ctes
	body.Recursive = recursive
	return body, nil
}

func (p *parser) parseCTE() (CTE, error) {
	name := p.peek()
	if name.Kind != KindIdent {
		return CTE{}, p.errorf(name, "expected a CTE name, found %s", name.describe())
	}
	p.next()
	cte := CTE{Name: name.Text, Pos: name.Pos}

	if p.peek().Kind == KindLParen {
		p.next()
		for {
			col := p.peek()
			if col.Kind != KindIdent {
				return CTE{}, p.errorf(col, "expected a column name, found %s", col.describe())
			}
			p.next()
			cte.Columns = append(cte.Columns, col.Text)
			if p.peek().Kind != KindComma {
				break
			}
			p.next()
		}
		if close := p.peek(); close.Kind != KindRParen {
			return CTE{}, p.errorf(close, "expected ), found %s", close.describe())
		}
		p.next()
	}

	if tok := p.peek(); !tok.IsKeyword("as") {
		return CTE{}, p.errorf(tok, "expected AS after CTE %s, found %s", cte.Name, tok.describe())
	}
	p.next()
	if tok := p.peek(); tok.Kind != KindLParen {
		return CTE{}, p.errorf(tok, "expected ( after CTE AS, found %s", tok.describe())
	}
	p.next()
	body, err := p.parseQuery()
	if err != nil {
		return CTE{}, err
	}
	if close := p.peek(); close.Kind != KindRParen {
		return CTE{}, p.errorf(close, "expected ) to close CTE %s, found %s", cte.Name, close.describe())
	}
	p.next()
	cte.Body = body
	return cte, nil
}

// parseSetExpr parses UNION/EXCEPT, which are left-associative and bind looser
// than INTERSECT. `A UNION B INTERSECT C` therefore becomes
// `A UNION (B INTERSECT C)`: the INTERSECT attaches to the right operand.
func (p *parser) parseSetExpr() (*SelectStmt, error) {
	left, err := p.parseIntersectExpr()
	if err != nil {
		return nil, err
	}
	for {
		tok := p.peek()
		kind := ""
		switch {
		case tok.IsKeyword("union"):
			kind = "UNION"
		case tok.IsKeyword("except"):
			kind = "EXCEPT"
		}
		if kind == "" {
			return left, nil
		}
		p.next()
		all := p.consumeSetQuantifier()
		right, err := p.parseIntersectExpr()
		if err != nil {
			return nil, err
		}
		left.SetOps = append(left.SetOps, SetOp{Kind: kind, All: all, Right: right, Pos: tok.Pos})
	}
}

// parseIntersectExpr parses an INTERSECT chain, which binds tighter than
// UNION/EXCEPT.
func (p *parser) parseIntersectExpr() (*SelectStmt, error) {
	left, err := p.parseSelectBlock()
	if err != nil {
		return nil, err
	}
	for p.peek().IsKeyword("intersect") {
		tok := p.next()
		all := p.consumeSetQuantifier()
		right, err := p.parseSelectBlock()
		if err != nil {
			return nil, err
		}
		left.SetOps = append(left.SetOps, SetOp{Kind: "INTERSECT", All: all, Right: right, Pos: tok.Pos})
	}
	return left, nil
}

// consumeSetQuantifier consumes the optional ALL/DISTINCT after a set operator.
func (p *parser) consumeSetQuantifier() bool {
	if p.peek().IsKeyword("all") {
		p.next()
		return true
	}
	if p.peek().IsKeyword("distinct") {
		p.next()
	}
	return false
}

func (p *parser) parseSelectBlock() (*SelectStmt, error) {
	tok := p.peek()
	if !tok.IsKeyword("select") {
		return nil, p.errorf(tok, "expected SELECT, found %s", tok.describe())
	}
	p.next()

	stmt := &SelectStmt{}
	if p.peek().IsKeyword("top") {
		top, err := p.parseTop()
		if err != nil {
			return nil, err
		}
		stmt.Top = top
	}
	if p.peek().IsKeyword("distinct") {
		stmt.Distinct = true
		p.next()
		if p.peek().IsKeyword("on") {
			p.next()
			refs, err := p.parseDistinctOn()
			if err != nil {
				return nil, err
			}
			stmt.DistinctOn = refs
		}
	}

	if p.peek().Kind == KindStar {
		p.next()
	} else {
		for {
			if err := p.parseSelectItem(stmt); err != nil {
				return nil, err
			}
			if p.peek().Kind != KindComma {
				break
			}
			p.next()
		}
	}

	if p.peek().IsKeyword("from") {
		p.next()
		from, err := p.parseTableSource()
		if err != nil {
			return nil, err
		}
		stmt.From = from
		for {
			next := p.peek()
			switch {
			case next.IsKeyword("join"), next.IsKeyword("inner"), next.IsKeyword("left"),
				next.IsKeyword("right"), next.IsKeyword("cross"), next.IsKeyword("full"):
				join, err := p.parseJoinSource()
				if err != nil {
					return nil, err
				}
				stmt.Joins = append(stmt.Joins, join)
				continue
			case next.IsKeyword("outer"):
				return nil, p.errorf(next, "%s joins are not supported", strings.ToUpper(next.Text))
			}
			break
		}
	}

	if p.peek().IsKeyword("where") {
		p.next()
		where, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		stmt.Where = where
	}

	if p.peek().IsKeyword("group") {
		p.next()
		if tok := p.peek(); !tok.IsKeyword("by") {
			return nil, p.errorf(tok, "expected BY after GROUP, found %s", tok.describe())
		}
		p.next()
		if p.peek().IsKeyword("all") {
			stmt.GroupByAll = true
			p.next()
		} else {
			for {
				switch {
				case p.peek().Kind == KindNumber:
					// Ordinal position: valid SQL, ignored for costing.
					p.next()
					stmt.GroupByOther = true
				case p.peek().IsKeyword("rollup"), p.peek().IsKeyword("cube"), p.peek().IsKeyword("grouping"):
					if err := p.parseGroupingForm(stmt); err != nil {
						return nil, err
					}
				default:
					ref, err := p.parseColumnRef()
					if err != nil {
						return nil, err
					}
					stmt.GroupBy = append(stmt.GroupBy, ref)
					if tok := p.peek(); tok.Kind == KindStar || (tok.Kind == KindOperator && isChainOp(tok.Text)) {
						// A GROUP BY expression (JSON access, arithmetic): keep the
						// base column and consume the rest without pricing it.
						stmt.GroupByOther = true
						p.skipOrderExpression()
					}
				}
				if p.peek().Kind != KindComma {
					break
				}
				p.next()
			}
		}
	}

	if p.peek().IsKeyword("having") {
		p.next()
		having, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		stmt.Having = having
	}

	if err := p.parseTailClauses(stmt); err != nil {
		return nil, err
	}
	return stmt, nil
}

func (p *parser) parseOrderItem(stmt *SelectStmt) error {
	if p.peek().Kind == KindNumber {
		p.next() // ordinal position
		p.parseOrderModifiers()
		return nil
	}
	start := p.i
	ref, err := p.parseColumnRef()
	if err == nil && p.atOrderItemBoundary() {
		ref.Desc = p.parseOrderModifiers()
		stmt.OrderBy = append(stmt.OrderBy, ref)
		return nil
	}
	p.i = start
	p.skipOrderExpression()
	p.parseOrderModifiers()
	return nil
}

// parseWindowOrderItem records a plain column and safely skips any expression
// (function, ordinal, arithmetic) in an OVER (ORDER BY ...) list.
func (p *parser) parseWindowOrderItem(win *WindowExpr) {
	if p.peek().Kind == KindNumber {
		p.next()
		p.parseOrderModifiers()
		return
	}
	start := p.i
	ref, err := p.parseColumnRef()
	if err == nil && p.atOrderItemBoundary() {
		ref.Desc = p.parseOrderModifiers()
		win.OrderBy = append(win.OrderBy, ref)
		return
	}
	p.i = start
	p.skipOrderExpression()
	p.parseOrderModifiers()
}

// parseWindowPartitionItem records a plain column and skips a partition
// expression without losing the following ORDER BY clause.
func (p *parser) parseWindowPartitionItem(win *WindowExpr) {
	start := p.i
	ref, err := p.parseColumnRef()
	if err == nil && p.atOrderItemBoundary() {
		win.PartitionBy = append(win.PartitionBy, ref)
		return
	}
	p.i = start
	p.skipOrderExpression()
}

func (p *parser) atOrderItemBoundary() bool {
	tok := p.peek()
	switch {
	case tok.Kind == KindComma, tok.Kind == KindEOF, tok.Kind == KindRParen:
		return true
	}
	for _, kw := range []string{"asc", "desc", "nulls", "limit", "offset", "fetch", "qualify",
		"rows", "range", "groups", "order", "partition"} {
		if tok.IsKeyword(kw) {
			return true
		}
	}
	return false
}

// parseOrderModifiers consumes ASC/DESC and NULLS FIRST/LAST and reports DESC.
func (p *parser) parseOrderModifiers() bool {
	desc := false
	if p.peek().IsKeyword("asc") || p.peek().IsKeyword("desc") {
		desc = p.peek().IsKeyword("desc")
		p.next()
	}
	if p.peek().IsKeyword("nulls") {
		p.next()
		if p.peek().IsKeyword("first") || p.peek().IsKeyword("last") {
			p.next()
		}
	}
	return desc
}

// skipOrderExpression consumes one ORDER BY expression (SUM(x), a + b, ...)
// up to the next top-level comma or clause keyword.
func (p *parser) skipOrderExpression() {
	depth := 0
	for {
		tok := p.peek()
		if depth == 0 {
			if tok.Kind == KindComma || tok.Kind == KindEOF || tok.Kind == KindRParen {
				return
			}
			if tok.IsKeyword("asc") || tok.IsKeyword("desc") || tok.IsKeyword("nulls") ||
				tok.IsKeyword("limit") || tok.IsKeyword("offset") || tok.IsKeyword("fetch") ||
				tok.IsKeyword("qualify") || tok.IsKeyword("having") ||
				tok.IsKeyword("rows") || tok.IsKeyword("range") || tok.IsKeyword("groups") ||
				tok.IsKeyword("order") || tok.IsKeyword("partition") {
				return
			}
		}
		switch tok.Kind {
		case KindLParen:
			depth++
		case KindRParen:
			if depth == 0 {
				return
			}
			depth--
		}
		p.next()
	}
}

// parseGroupingForm consumes ROLLUP(...) / CUBE(...) / GROUPING SETS (...).
// The grouping shape does not change the row estimate here.
func (p *parser) parseGroupingForm(stmt *SelectStmt) error {
	if p.peek().IsKeyword("grouping") {
		p.next()
		if p.peek().IsKeyword("sets") {
			p.next()
		}
	} else {
		p.next() // ROLLUP or CUBE
	}
	if err := p.skipBalancedParens(); err != nil {
		return err
	}
	stmt.GroupByOther = true
	return nil
}

// parseTailClauses consumes the clauses after HAVING. The cost model records
// them as features; ordering and row limits do not change the estimate.
func (p *parser) parseTailClauses(stmt *SelectStmt) error {
	for {
		switch {
		case p.peek().IsKeyword("qualify"):
			p.next()
			expr, err := p.parseExpr()
			if err != nil {
				return err
			}
			stmt.Qualify = expr
		case p.peek().IsKeyword("order"):
			p.next()
			if tok := p.peek(); !tok.IsKeyword("by") {
				return p.errorf(tok, "expected BY after ORDER, found %s", tok.describe())
			}
			p.next()
			if p.peek().IsKeyword("all") {
				stmt.OrderByAll = true
				p.next()
				continue
			}
			for {
				if err := p.parseOrderItem(stmt); err != nil {
					return err
				}
				if p.peek().Kind != KindComma {
					break
				}
				p.next()
			}
		case p.peek().IsKeyword("limit"):
			p.next()
			if p.peek().IsKeyword("all") {
				p.next()
				continue
			}
			n, err := p.parseRowCount()
			if err != nil {
				return err
			}
			stmt.Limit = n
		case p.peek().IsKeyword("offset"):
			p.next()
			n, err := p.parseRowCount()
			if err != nil {
				return err
			}
			stmt.Offset = n
			if p.peek().IsKeyword("row") || p.peek().IsKeyword("rows") {
				p.next()
			}
		case p.peek().IsKeyword("fetch"):
			p.next()
			if p.peek().IsKeyword("first") || p.peek().IsKeyword("next") {
				p.next()
			}
			n, err := p.parseRowCount()
			if err != nil {
				return err
			}
			if p.peek().IsKeyword("row") || p.peek().IsKeyword("rows") {
				p.next()
			}
			if p.peek().IsKeyword("only") {
				p.next()
			} else if p.peek().IsKeyword("with") {
				p.next()
				if p.peek().IsKeyword("ties") {
					p.next()
				}
			}
			stmt.Limit = n
		default:
			return nil
		}
	}
}

func (p *parser) parseTop() (int, error) {
	p.next() // TOP
	parens := false
	if p.peek().Kind == KindLParen {
		parens = true
		p.next()
	}
	n, err := p.parseRowCount()
	if err != nil {
		return 0, err
	}
	if parens {
		if close := p.peek(); close.Kind != KindRParen {
			return 0, p.errorf(close, "expected ) after TOP, found %s", close.describe())
		}
		p.next()
	}
	if p.peek().IsKeyword("percent") || p.peek().IsKeyword("with") {
		return 0, p.errorf(p.peek(), "TOP PERCENT / WITH TIES is not supported")
	}
	return n, nil
}

func (p *parser) parseRowCount() (int, error) {
	tok := p.peek()
	if tok.Kind != KindNumber {
		return 0, p.errorf(tok, "expected a row count, found %s", tok.describe())
	}
	p.next()
	n, err := strconv.Atoi(tok.Text)
	if err != nil {
		return 0, p.errorf(tok, "invalid row count %q", tok.Text)
	}
	return n, nil
}

func (p *parser) parseDistinctOn() ([]ColumnRef, error) {
	if tok := p.peek(); tok.Kind != KindLParen {
		return nil, p.errorf(tok, "expected ( after DISTINCT ON, found %s", tok.describe())
	}
	p.next()
	var refs []ColumnRef
	for {
		ref, err := p.parseColumnRef()
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
		if p.peek().Kind != KindComma {
			break
		}
		p.next()
	}
	if close := p.peek(); close.Kind != KindRParen {
		return nil, p.errorf(close, "expected ) after DISTINCT ON, found %s", close.describe())
	}
	p.next()
	return refs, nil
}

func (p *parser) parseSelectItem(stmt *SelectStmt) error {
	tok := p.peek()
	if tok.Kind == KindLParen && p.looksLikeQueryParen() {
		sub, err := p.parseSubqueryParen()
		if err != nil {
			return err
		}
		stmt.Scalars = append(stmt.Scalars, SelectScalar{
			Subquery: sub,
			Alias:    p.parseOptionalAlias(),
			Pos:      tok.Pos,
		})
		return nil
	}
	switch tok.Kind {
	case KindNumber, KindString:
		p.next()
		stmt.Consts = append(stmt.Consts, SelectConst{Alias: p.parseOptionalAlias(), Pos: tok.Pos})
		return nil
	case KindIdent:
	default:
		return p.errorf(tok, "expected a column, literal, or function in the SELECT list, found %s", tok.describe())
	}

	if tok.IsKeyword("case") {
		return p.parseExprProjection(stmt)
	}
	if p.i+1 < len(p.tokens) && p.tokens[p.i+1].Kind == KindLParen {
		return p.parseSelectFunction(stmt)
	}

	start := p.i
	ref, err := p.parseColumnRef()
	if err != nil {
		return err
	}
	next := p.peek()
	if p.atProjectionBoundary(next) || next.IsKeyword("as") ||
		(next.Kind == KindIdent && !reserved[strings.ToLower(next.Text)]) {
		ref.Alias = p.parseOptionalAlias()
		stmt.Select = append(stmt.Select, ref)
		return nil
	}
	// The item continues past a plain column (arithmetic and friends): rewind
	// and scan the whole parenthesis-balanced expression.
	p.i = start
	return p.parseExprProjection(stmt)
}

func (p *parser) atProjectionBoundary(tok Token) bool {
	return tok.Kind == KindComma || tok.Kind == KindEOF || tok.IsKeyword("from")
}

func (p *parser) parseSelectFunction(stmt *SelectStmt) error {
	start := p.i
	name := p.peek()
	close := p.matchParen(start + 1)
	window := close >= 0 && p.windowSuffixAfter(close)
	if !isAggregate(name.Text) && !window {
		// CAST/COALESCE/EXTRACT and other scalar functions: keep the alias and
		// the referenced columns for output and covering analysis.
		return p.parseExprProjection(stmt)
	}

	p.next() // function name
	p.next() // (
	fn := FuncCall{Name: name.Text, Pos: name.Pos}
	if close > start+1 && close <= len(p.tokens) {
		fn.Columns = projectionColumns(p.tokens[start+2 : close])
	}

	if p.peek().IsKeyword("distinct") {
		fn.Distinct = true
		p.next()
	}
	if p.peek().Kind == KindStar {
		p.next()
		fn.Star = true
	} else if p.peek().Kind != KindRParen {
		if p.peek().Kind == KindIdent {
			ref, err := p.parseColumnRef()
			if err != nil {
				return err
			}
			fn.Column = ref
			fn.HasArg = true
		}
		if err := p.skipArgs(); err != nil {
			return err
		}
	}
	if close := p.peek(); close.Kind != KindRParen {
		return p.errorf(close, "expected ) after %s, found %s", fn.Name, close.describe())
	}
	p.next()

	if err := p.skipFuncSuffixes(); err != nil {
		return err
	}
	if p.peek().IsKeyword("over") {
		win, err := p.parseWindow(fn)
		if err != nil {
			return err
		}
		win.Alias = p.parseOptionalAlias()
		stmt.Windows = append(stmt.Windows, win)
		return nil
	}

	if isAggregate(fn.Name) {
		fn.Alias = p.parseOptionalAlias()
		stmt.Aggregates = append(stmt.Aggregates, fn)
		return nil
	}
	p.i = start
	return p.parseExprProjection(stmt)
}

// matchParen returns the index of the ')' matching the '(' at open, or -1.
func (p *parser) matchParen(open int) int {
	if open >= len(p.tokens) || p.tokens[open].Kind != KindLParen {
		return -1
	}
	depth := 0
	for i := open; i < len(p.tokens); i++ {
		switch p.tokens[i].Kind {
		case KindLParen:
			depth++
		case KindRParen:
			depth--
			if depth == 0 {
				return i
			}
		case KindEOF:
			return -1
		}
	}
	return -1
}

// parseExprProjection consumes one SELECT item up to the top-level comma or
// FROM, balanced on parentheses, and records its alias and columns.
func (p *parser) parseExprProjection(stmt *SelectStmt) error {
	start, pos := p.i, p.peek().Pos
	end := len(p.tokens) - 1
	depth := 0
	for i := start; i < len(p.tokens); i++ {
		tok := p.tokens[i]
		switch {
		case tok.Kind == KindEOF:
			end = i
		case depth == 0 && tok.Kind == KindComma:
			end = i
		case depth == 0 && tok.Kind == KindIdent && tok.IsKeyword("from"):
			end = i
		case tok.Kind == KindLParen:
			depth++
			continue
		case tok.Kind == KindRParen:
			if depth == 0 {
				end = i
			} else {
				depth--
				continue
			}
		default:
			continue
		}
		break
	}
	item := p.tokens[start:end]
	if len(item) == 0 {
		return p.errorf(p.peek(), "empty SELECT expression")
	}
	alias, aliasStart := projectionAlias(item)
	stmt.Exprs = append(stmt.Exprs, ExprProjection{
		Alias:   alias,
		Columns: projectionColumns(item[:aliasStart]),
		Pos:     pos,
	})
	p.i = end
	return nil
}

// exprKeyword is the identifier set that never names a referenced column inside
// an expression projection.
var exprKeyword = map[string]bool{
	"case": true, "when": true, "then": true, "else": true, "end": true,
	"as": true, "distinct": true, "all": true, "null": true, "true": true, "false": true,
	"and": true, "or": true, "not": true, "is": true, "in": true, "like": true, "ilike": true,
	"between": true, "exists": true, "over": true, "partition": true, "order": true,
	"by": true, "asc": true, "desc": true, "nulls": true, "first": true, "last": true,
	"from": true, "cast": true, "extract": true, "for": true, "separator": true,
	"year": true, "quarter": true, "month": true, "week": true, "day": true,
	"hour": true, "minute": true, "second": true, "dow": true, "doy": true, "epoch": true,
}

func projectionAlias(item []Token) (string, int) {
	n := len(item)
	if n >= 2 && item[n-2].IsKeyword("as") && item[n-1].Kind == KindIdent {
		return item[n-1].Text, n - 1
	}
	if n >= 2 && item[n-1].Kind == KindIdent && !item[n-1].Quoted && !exprKeyword[strings.ToLower(item[n-1].Text)] {
		prev := item[n-2]
		// An implicit alias follows a completed operand: `... END total`,
		// `COALESCE(a,b) total`, `a + 1 total`, `a + b total`.
		endsOperand := prev.Kind == KindRParen || prev.Kind == KindNumber || prev.Kind == KindString ||
			(prev.Kind == KindIdent && (prev.IsKeyword("end") || !exprKeyword[strings.ToLower(prev.Text)]))
		if endsOperand {
			return item[n-1].Text, n - 1
		}
	}
	return "", n
}

func projectionColumns(item []Token) []ColumnRef {
	var out []ColumnRef
	seen := map[string]bool{}
	for i := 0; i < len(item); i++ {
		tok := item[i]
		if tok.Kind != KindIdent {
			continue
		}
		if !tok.Quoted && exprKeyword[strings.ToLower(tok.Text)] {
			continue
		}
		if i+1 < len(item) && item[i+1].Kind == KindLParen {
			continue // function name, not a column
		}
		ref := ColumnRef{Name: tok.Text, Pos: tok.Pos}
		if i+2 < len(item) && item[i+1].Kind == KindDot && item[i+2].Kind == KindIdent {
			ref = ColumnRef{Table: tok.Text, Name: item[i+2].Text, Pos: item[i+2].Pos}
			i += 2
		}
		key := ref.Table + "." + ref.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ref)
	}
	return out
}

// skipArgs consumes function arguments after the first one. It balances
// parentheses so `coalesce(a, lower(b))` cannot desynchronise the parser.
func (p *parser) skipArgs() error {
	depth := 0
	for {
		tok := p.peek()
		switch tok.Kind {
		case KindEOF:
			return p.errorf(tok, "unterminated function call")
		case KindLParen:
			depth++
		case KindRParen:
			if depth == 0 {
				return nil
			}
			depth--
		}
		p.next()
	}
}

func (p *parser) parseWindow(fn FuncCall) (WindowExpr, error) {
	p.next() // OVER
	win := WindowExpr{Name: fn.Name, Column: fn.Column, Columns: fn.Columns, HasArg: fn.HasArg, Star: fn.Star, Pos: fn.Pos}
	if tok := p.peek(); tok.Kind != KindLParen {
		return WindowExpr{}, p.errorf(tok, "expected ( after OVER, found %s", tok.describe())
	}
	p.next()
	for p.peek().Kind != KindRParen {
		switch tok := p.peek(); {
		case tok.IsKeyword("partition"):
			p.next()
			if tok := p.peek(); !tok.IsKeyword("by") {
				return WindowExpr{}, p.errorf(tok, "expected BY after PARTITION, found %s", tok.describe())
			}
			p.next()
			for {
				p.parseWindowPartitionItem(&win)
				if p.peek().Kind != KindComma {
					break
				}
				p.next()
			}
		case tok.IsKeyword("order"):
			p.next()
			if tok := p.peek(); !tok.IsKeyword("by") {
				return WindowExpr{}, p.errorf(tok, "expected BY after ORDER, found %s", tok.describe())
			}
			p.next()
			for {
				p.parseWindowOrderItem(&win)
				if p.peek().Kind != KindComma {
					break
				}
				p.next()
			}
		case tok.IsKeyword("rows"), tok.IsKeyword("range"), tok.IsKeyword("groups"):
			if err := p.skipFrame(); err != nil {
				return WindowExpr{}, err
			}
		default:
			return WindowExpr{}, p.errorf(tok, "unsupported window clause %s", tok.describe())
		}
	}
	p.next() // )
	return win, nil
}

func (p *parser) skipFrame() error {
	depth := 0
	for {
		tok := p.peek()
		switch tok.Kind {
		case KindEOF:
			return p.errorf(tok, "unterminated window frame")
		case KindLParen:
			depth++
		case KindRParen:
			if depth == 0 {
				return nil
			}
			depth--
		}
		p.next()
	}
}

// skipBalancedParens consumes one balanced ( ... ) group, including its
// contents, whatever they are.
func (p *parser) skipBalancedParens() error {
	if tok := p.peek(); tok.Kind != KindLParen {
		return p.errorf(tok, "expected (, found %s", tok.describe())
	}
	p.next()
	depth := 1
	for depth > 0 {
		tok := p.peek()
		switch tok.Kind {
		case KindEOF:
			return p.errorf(tok, "unterminated parenthesised clause")
		case KindLParen:
			depth++
		case KindRParen:
			depth--
		}
		p.next()
	}
	return nil
}

// skipFuncSuffixes consumes FILTER (WHERE ...), WITHIN GROUP (ORDER BY ...)
// and RESPECT/IGNORE NULLS in any order. They do not change the cost shape.
func (p *parser) skipFuncSuffixes() error {
	for {
		switch {
		case p.peek().IsKeyword("filter"):
			p.next()
			if err := p.skipBalancedParens(); err != nil {
				return p.errorf(p.peek(), "expected ( after FILTER")
			}
		case p.peek().IsKeyword("within"):
			p.next()
			if tok := p.peek(); !tok.IsKeyword("group") {
				return p.errorf(tok, "expected GROUP after WITHIN, found %s", tok.describe())
			}
			p.next()
			if err := p.skipBalancedParens(); err != nil {
				return p.errorf(p.peek(), "expected ( after WITHIN GROUP")
			}
		case p.peek().IsKeyword("respect"), p.peek().IsKeyword("ignore"):
			p.next()
			if tok := p.peek(); !tok.IsKeyword("nulls") {
				return p.errorf(tok, "expected NULLS after %s, found %s", strings.ToUpper(p.tokens[p.i-1].Text), tok.describe())
			}
			p.next()
		default:
			return nil
		}
	}
}

// windowSuffixAfter reports whether the tokens following the function's closing
// parenthesis lead to OVER, skipping FILTER, WITHIN GROUP and null treatment.
func (p *parser) windowSuffixAfter(close int) bool {
	i := close + 1
	for i < len(p.tokens) {
		tok := p.tokens[i]
		switch {
		case tok.IsKeyword("over"):
			return true
		case tok.IsKeyword("filter"):
			i++
			if i >= len(p.tokens) || p.tokens[i].Kind != KindLParen {
				return false
			}
			next := p.matchParen(i)
			if next < 0 {
				return false
			}
			i = next + 1
		case tok.IsKeyword("within"):
			i++
			if i >= len(p.tokens) || !p.tokens[i].IsKeyword("group") {
				return false
			}
			i++
			if i >= len(p.tokens) || p.tokens[i].Kind != KindLParen {
				return false
			}
			next := p.matchParen(i)
			if next < 0 {
				return false
			}
			i = next + 1
		case tok.IsKeyword("respect"), tok.IsKeyword("ignore"):
			if i+1 < len(p.tokens) && p.tokens[i+1].IsKeyword("nulls") {
				i += 2
				continue
			}
			return false
		default:
			return false
		}
	}
	return false
}

// skipWindowClause consumes `OVER ( ... )` in a predicate. The frame contents
// may contain aggregates, so the tokens are skipped rather than parsed.
func (p *parser) skipWindowClause() error {
	if !p.peek().IsKeyword("over") {
		return nil
	}
	p.next()
	return p.skipBalancedParens()
}

func (p *parser) parseOptionalAlias() string {
	next := p.peek()
	if next.IsKeyword("as") {
		p.next()
		alias := p.peek()
		if alias.Kind != KindIdent {
			return ""
		}
		p.next()
		return alias.Text
	}
	if next.Kind == KindIdent && !reserved[strings.ToLower(next.Text)] {
		p.next()
		return next.Text
	}
	return ""
}

// parseTableSource accepts a base/CTE name or a derived table.
func (p *parser) parseTableSource() (TableRef, error) {
	tok := p.peek()
	if tok.Kind == KindLParen {
		p.next()
		sub, err := p.parseQuery()
		if err != nil {
			return TableRef{}, err
		}
		if close := p.peek(); close.Kind != KindRParen {
			return TableRef{}, p.errorf(close, "expected ) after derived table, found %s", close.describe())
		}
		p.next()
		alias := p.parseOptionalAlias()
		if alias == "" {
			return TableRef{}, p.errorf(tok, "a derived table needs an alias")
		}
		return TableRef{Name: alias, Alias: alias, Subquery: sub, Pos: tok.Pos}, nil
	}
	return p.parseTableRef()
}

func (p *parser) parseJoinSource() (JoinClause, error) {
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
	case tok.IsKeyword("cross"):
		p.next()
		join.Type = "CROSS"
	case tok.IsKeyword("full"):
		p.next()
		join.Type = "FULL"
	}
	if outer := p.peek(); outer.IsKeyword("outer") {
		p.next()
	}
	if tok := p.peek(); !tok.IsKeyword("join") {
		return JoinClause{}, p.errorf(tok, "expected JOIN, found %s", tok.describe())
	}
	p.next()
	table, err := p.parseTableSource()
	if err != nil {
		return JoinClause{}, err
	}
	join.Table = table
	// CROSS JOIN has no ON clause; tolerate one for MySQL compatibility. Any
	// other join needs it.
	if join.Type == "CROSS" && !p.peek().IsKeyword("on") {
		return join, nil
	}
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

// isAggregate lists the cross-dialect aggregate names the parser records. A
// name absent here still parses as a scalar projection, but its output shape is
// not tracked as an aggregate.
func isAggregate(name string) bool {
	switch strings.ToLower(name) {
	case "count", "sum", "avg", "min", "max",
		"stddev", "stddev_pop", "stddev_samp", "stdev", "stdevp",
		"variance", "var_pop", "var_samp", "var", "varp",
		"array_agg", "string_agg", "group_concat", "list",
		"bool_and", "bool_or", "every", "bit_and", "bit_or", "bit_xor", "checksum_agg",
		"json_agg", "jsonb_agg", "json_arrayagg", "json_objectagg",
		"json_group_array", "json_group_object",
		"histogram", "approx_count_distinct", "approx_quantile",
		"quantile_cont", "quantile_disc", "percentile_cont", "percentile_disc",
		"median", "mode", "arg_min", "arg_max", "any_value", "first", "last",
		"grouping", "grouping_id",
		"corr", "covar_pop", "covar_samp",
		"regr_avgx", "regr_avgy", "regr_count", "regr_intercept",
		"regr_r2", "regr_slope", "regr_sxx", "regr_sxy", "regr_syy":
		return true
	}
	return false
}

// maxNestDepth bounds parenthesised expressions. A pathological query like
// `((((...))))` otherwise recurses through parsePredicate -> parseExpr until
// the worker's stack overflows, which is a cheap DoS against the tab.
const maxNestDepth = 64

type parser struct {
	tokens []Token
	i      int
	depth  int
	qdepth int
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
		case tok.IsKeyword("join"), tok.IsKeyword("inner"), tok.IsKeyword("left"),
			tok.IsKeyword("right"), tok.IsKeyword("cross"), tok.IsKeyword("full"):
			join, err := p.parseJoin()
			if err != nil {
				return err
			}
			stmt.Joins = append(stmt.Joins, join)
			continue
		case tok.IsKeyword("outer"):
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

	// db.schema.table: join the dotted identifier chain so the multi-database
	// resolver receives the name exactly as written.
	for p.peek().Kind == KindDot {
		p.next()
		part := p.peek()
		if part.Kind != KindIdent {
			return TableRef{}, p.errorf(part, "expected a table name after '.', found %s", part.describe())
		}
		p.next()
		ref.Name += "." + part.Text
	}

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
	case tok.IsKeyword("cross"):
		p.next()
		join.Type = "CROSS"
	case tok.IsKeyword("full"):
		p.next()
		join.Type = "FULL"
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

	// CROSS JOIN has no ON clause; tolerate one for MySQL compatibility. Any
	// other join needs it.
	if join.Type == "CROSS" && !p.peek().IsKeyword("on") {
		return join, nil
	}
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
	if tok.IsKeyword("not") {
		p.next()
		switch next := p.peek(); {
		case next.IsKeyword("exists"):
			p.next()
			sub, err := p.parseSubqueryParen()
			if err != nil {
				return nil, err
			}
			return &ExistsExpr{Not: true, Subquery: sub, Pos: tok.Pos}, nil
		default:
			return nil, p.errorf(tok, "only NOT EXISTS and NOT LIKE are supported")
		}
	}
	if tok.IsKeyword("exists") {
		p.next()
		sub, err := p.parseSubqueryParen()
		if err != nil {
			return nil, err
		}
		return &ExistsExpr{Subquery: sub, Pos: tok.Pos}, nil
	}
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

	// A function call on the left is a non-sargable predicate: LOWER(status) = 'x'.
	if tok.Kind == KindIdent && p.i+1 < len(p.tokens) && p.tokens[p.i+1].Kind == KindLParen {
		return p.parseFuncPredicate()
	}

	column, err := p.parseColumnRef()
	if err != nil {
		return nil, err
	}

	if chained, ok, err := p.parsePostfixChain(column, tok.Pos); err != nil {
		return nil, err
	} else if ok {
		return chained, nil
	}

	tok = p.peek()
	switch {
	case tok.IsKeyword("like"), tok.IsKeyword("ilike"):
		p.next()
		return p.parseLike(column, false)
	case tok.IsKeyword("between"):
		p.next()
		low, err := p.parseLiteral()
		if err != nil {
			return nil, err
		}
		if next := p.peek(); !next.IsKeyword("and") {
			return nil, p.errorf(next, "expected AND in BETWEEN, found %s", next.describe())
		}
		p.next()
		high, err := p.parseLiteral()
		if err != nil {
			return nil, err
		}
		return &BetweenExpr{Column: column, Low: low, High: high, Pos: tok.Pos}, nil
	case tok.IsKeyword("is"):
		p.next()
		negated := false
		if p.peek().IsKeyword("not") {
			negated = true
			p.next()
		}
		if next := p.peek(); !next.IsKeyword("null") {
			return nil, p.errorf(next, "expected NULL after IS, found %s", next.describe())
		}
		p.next()
		return &IsNullExpr{Column: column, Negated: negated, Pos: tok.Pos}, nil
	case tok.IsKeyword("not"):
		p.next()
		next := p.peek()
		switch {
		case next.IsKeyword("like"), next.IsKeyword("ilike"):
			p.next()
			return p.parseLike(column, true)
		case next.IsKeyword("in"):
			p.next()
			return p.parseIn(column, true, tok.Pos)
		case next.IsKeyword("between"):
			p.next()
			low, err := p.parseLiteral()
			if err != nil {
				return nil, err
			}
			if mid := p.peek(); !mid.IsKeyword("and") {
				return nil, p.errorf(mid, "expected AND in BETWEEN, found %s", mid.describe())
			}
			p.next()
			high, err := p.parseLiteral()
			if err != nil {
				return nil, err
			}
			return &BetweenExpr{Column: column, Low: low, High: high, Negated: true, Pos: tok.Pos}, nil
		}
		return nil, p.errorf(next, "only NOT LIKE, NOT IN and NOT BETWEEN are supported, found %s", next.describe())
	case tok.IsKeyword("in"):
		p.next()
		return p.parseIn(column, false, tok.Pos)
	case tok.Kind == KindOperator && (tok.Text == "+" || tok.Text == "-"):
		p.next()
		amount, err := p.parseLiteral()
		if err != nil {
			return nil, err
		}
		opTok := p.peek()
		if opTok.Kind != KindOperator {
			return nil, p.errorf(opTok, "expected a comparison operator after arithmetic, found %s", opTok.describe())
		}
		p.next()
		value, err := p.parseLiteral()
		if err != nil {
			return nil, err
		}
		return &ArithExpr{Column: column, ArithOp: tok.Text, Amount: amount, Op: opTok.Text, Literal: &value, Pos: tok.Pos}, nil
	case tok.Kind == KindOperator:
		p.next()
		if p.looksLikeQueryParen() {
			sub, err := p.parseSubqueryParen()
			if err != nil {
				return nil, err
			}
			return &CompareExpr{Column: column, Op: tok.Text, Subquery: sub}, nil
		}
		// `col = other_col` is a join predicate; `col = value` is a filter.
		if next := p.peek(); next.Kind == KindIdent && !isBoolOrNull(next) {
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

func (p *parser) parseFuncPredicate() (Expr, error) {
	name := p.next()
	p.next() // (
	if strings.EqualFold(name.Text, "extract") {
		return p.parseExtractPredicate(name)
	}
	fn := FuncCall{Name: name.Text, Pos: name.Pos}
	if p.peek().IsKeyword("distinct") {
		fn.Distinct = true
		p.next()
	}
	if p.peek().Kind == KindStar {
		p.next()
		fn.Star = true
	} else if p.peek().Kind != KindRParen {
		if p.peek().Kind == KindIdent {
			ref, err := p.parseColumnRef()
			if err != nil {
				return nil, err
			}
			fn.Column = ref
			fn.HasArg = true
		}
		if err := p.skipArgs(); err != nil {
			return nil, err
		}
	}
	if close := p.peek(); close.Kind != KindRParen {
		return nil, p.errorf(close, "expected ) after %s, found %s", fn.Name, close.describe())
	}
	p.next()

	if err := p.skipFuncSuffixes(); err != nil {
		return nil, err
	}
	if err := p.skipWindowClause(); err != nil {
		return nil, err
	}

	op := p.peek()
	if op.Kind != KindOperator {
		return nil, p.errorf(op, "expected a comparison operator after %s(), found %s", fn.Name, op.describe())
	}
	p.next()
	expression := fn.Name + "(" + fn.Column.Name + ")"
	if next := p.peek(); next.Kind == KindIdent && !isBoolOrNull(next) {
		other, err := p.parseColumnRef()
		if err != nil {
			return nil, err
		}
		return &FuncCompareExpr{Function: fn.Name, Expression: expression, Column: fn.Column, Op: op.Text, Other: &other, Pos: name.Pos}, nil
	}
	value, err := p.parseLiteral()
	if err != nil {
		return nil, err
	}
	return &FuncCompareExpr{Function: fn.Name, Expression: expression, Column: fn.Column, Op: op.Text, Literal: &value, Pos: name.Pos}, nil
}

// parseExtractPredicate handles `EXTRACT(YEAR FROM order_date) <op> value`
// separately: the field keyword is not the column, so the generic argument
// scan would resolve YEAR and lose order_date.
func (p *parser) parseExtractPredicate(name Token) (Expr, error) {
	field := p.next()
	if field.Kind != KindIdent {
		return nil, p.errorf(field, "expected a date field after EXTRACT(, found %s", field.describe())
	}
	if from := p.next(); !from.IsKeyword("from") {
		return nil, p.errorf(from, "expected FROM after EXTRACT(%s, found %s", field.Text, from.describe())
	}
	ref, err := p.parseColumnRef()
	if err != nil {
		return nil, err
	}
	if close := p.peek(); close.Kind != KindRParen {
		return nil, p.errorf(close, "expected ) after EXTRACT, found %s", close.describe())
	}
	p.next()
	if err := p.skipFuncSuffixes(); err != nil {
		return nil, err
	}
	if err := p.skipWindowClause(); err != nil {
		return nil, err
	}
	op := p.peek()
	if op.Kind != KindOperator {
		return nil, p.errorf(op, "expected a comparison operator after EXTRACT(), found %s", op.describe())
	}
	p.next()

	node := FuncCompareExpr{
		Function:   name.Text,
		Expression: "EXTRACT(" + strings.ToUpper(field.Text) + " FROM " + ref.Name + ")",
		Column:     ref,
		Op:         op.Text,
		Pos:        name.Pos,
	}
	if next := p.peek(); next.Kind == KindIdent && !isBoolOrNull(next) {
		other, err := p.parseColumnRef()
		if err != nil {
			return nil, err
		}
		node.Other = &other
		return &node, nil
	}
	value, err := p.parseLiteral()
	if err != nil {
		return nil, err
	}
	node.Literal = &value
	return &node, nil
}

// isBoolOrNull reports the identifiers parseLiteral owns, so they are never
// mistaken for a column reference on the right of a comparison.
func isBoolOrNull(tok Token) bool {
	return tok.IsKeyword("null") || tok.IsKeyword("true") || tok.IsKeyword("false")
}

// parsePostfixChain consumes JSON access, casts and arithmetic applied to a
// column, plus the optional final comparison. It reports ok=false when the next
// token is not part of a chain so the ordinary comparison path handles it.
func (p *parser) parsePostfixChain(column ColumnRef, pos Position) (Expr, bool, error) {
	chain := ""
	for {
		tok := p.peek()
		op := ""
		switch {
		case tok.Kind == KindOperator && isChainOp(tok.Text):
			op = tok.Text
		case tok.Kind == KindStar:
			op = "*"
		default:
			if chain == "" {
				return nil, false, nil
			}
			cmp := p.peek()
			if cmp.Kind != KindOperator || !isCompareOp(cmp.Text) {
				return nil, true, p.errorf(cmp, "expected a comparison operator after a %s expression", chain)
			}
			p.next()
			node := &ChainExpr{Column: column, Chain: chain, Op: cmp.Text, Pos: pos}
			if p.looksLikeQueryParen() {
				sub, err := p.parseSubqueryParen()
				if err != nil {
					return nil, true, err
				}
				node.Subquery = sub
				return node, true, nil
			}
			lit, other, err := p.parseChainOperand()
			if err != nil {
				return nil, true, err
			}
			node.Literal, node.Other = lit, other
			return node, true, nil
		}

		p.next()
		chain += op
		if op == "::" {
			if err := p.skipTypeName(); err != nil {
				return nil, true, err
			}
			continue
		}
		lit, other, err := p.parseChainOperand()
		if err != nil {
			return nil, true, err
		}
		if isBooleanChainOp(op) {
			return &ChainExpr{Column: column, Chain: chain, Op: op, Literal: lit, Other: other, Pos: pos}, true, nil
		}
	}
}

func isCompareOp(op string) bool {
	switch op {
	case "=", "<>", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

func isChainOp(op string) bool {
	switch op {
	case "->", "->>", "#>", "#>>", "@>", "<@", "?", "?|", "?&",
		"~", "~*", "!~", "!~*", "::", "||", "/", "%":
		return true
	}
	return false
}

func isBooleanChainOp(op string) bool {
	switch op {
	case "@>", "<@", "?", "?|", "?&", "~", "~*", "!~", "!~*":
		return true
	}
	return false
}

// parseChainOperand consumes one operand of a chain or comparison. ARRAY[...]
// lexes its bracket body as a quoted identifier, so that token is consumed as
// the list without evaluating it.
func (p *parser) parseChainOperand() (*Literal, *ColumnRef, error) {
	tok := p.peek()
	switch tok.Kind {
	case KindString, KindNumber:
		lit, err := p.parseLiteral()
		return &lit, nil, err
	case KindIdent:
		if isBoolOrNull(tok) {
			lit, err := p.parseLiteral()
			return &lit, nil, err
		}
		if tok.IsKeyword("array") {
			p.next()
			if p.peek().Kind == KindLParen {
				return nil, nil, p.skipBalancedParens()
			}
			if p.peek().Kind == KindIdent {
				p.next() // bracket body arrives as a quoted identifier
			}
			return nil, nil, nil
		}
		ref, err := p.parseColumnRef()
		return nil, &ref, err
	case KindLParen:
		return nil, nil, p.skipBalancedParens()
	}
	return nil, nil, p.errorf(tok, "expected a value after an operator, found %s", tok.describe())
}

func (p *parser) skipTypeName() error {
	tok := p.peek()
	if tok.Kind != KindIdent {
		return p.errorf(tok, "expected a type name after ::, found %s", tok.describe())
	}
	p.next()
	for p.peek().Kind == KindDot {
		p.next()
		if part := p.peek(); part.Kind == KindIdent {
			p.next()
		}
	}
	if p.peek().Kind == KindLParen {
		if err := p.skipBalancedParens(); err != nil {
			return err
		}
	}
	// `text[]` lexes the empty bracket body as a quoted identifier.
	for p.peek().Kind == KindIdent && p.peek().Quoted && strings.TrimSpace(p.peek().Text) == "" {
		p.next()
	}
	return nil
}

func (p *parser) parseIn(column ColumnRef, negated bool, pos Position) (Expr, error) {
	if tok := p.peek(); tok.Kind != KindLParen {
		return nil, p.errorf(tok, "expected ( after IN, found %s", tok.describe())
	}
	p.next()
	if p.peek().IsKeyword("select") || p.peek().IsKeyword("with") {
		sub, err := p.parseQuery()
		if err != nil {
			return nil, err
		}
		if close := p.peek(); close.Kind != KindRParen {
			return nil, p.errorf(close, "expected ) after IN subquery, found %s", close.describe())
		}
		p.next()
		return &InExpr{Column: column, Not: negated, Subquery: sub, Pos: pos}, nil
	}
	var values []Literal
	for {
		value, err := p.parseLiteral()
		if err != nil {
			return nil, err
		}
		values = append(values, value)
		if p.peek().Kind != KindComma {
			break
		}
		p.next()
	}
	if close := p.peek(); close.Kind != KindRParen {
		return nil, p.errorf(close, "expected ) after IN list, found %s", close.describe())
	}
	p.next()
	return &InExpr{Column: column, Not: negated, Values: values, Pos: pos}, nil
}

func (p *parser) looksLikeQueryParen() bool {
	if p.peek().Kind != KindLParen || p.i+1 >= len(p.tokens) {
		return false
	}
	return p.tokens[p.i+1].IsKeyword("select") || p.tokens[p.i+1].IsKeyword("with")
}

func (p *parser) parseSubqueryParen() (*SelectStmt, error) {
	if tok := p.peek(); tok.Kind != KindLParen {
		return nil, p.errorf(tok, "expected ( before subquery, found %s", tok.describe())
	}
	p.next()
	sub, err := p.parseQuery()
	if err != nil {
		return nil, err
	}
	if close := p.peek(); close.Kind != KindRParen {
		return nil, p.errorf(close, "expected ) after subquery, found %s", close.describe())
	}
	p.next()
	return sub, nil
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
		switch {
		case tok.IsKeyword("null"):
			p.next()
			return Literal{Kind: "null", Pos: tok.Pos}, nil
		case tok.IsKeyword("true"), tok.IsKeyword("false"):
			p.next()
			return Literal{Kind: "bool", Text: strings.ToLower(tok.Text), Pos: tok.Pos}, nil
		}
	}
	return Literal{}, p.errorf(tok, "expected a literal value, found %s", tok.describe())
}
