package planner

import (
	"regexp"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

// renderRewrite returns a deterministic SQL rewrite for the detected logical
// antipattern. It only changes text it can identify in the parsed statement; a
// shape it cannot render safely returns "" so the UI never shows invented SQL.
func renderRewrite(sql string, stmt *sqlparse.SelectStmt, features []string, prunable map[string]bool) string {
	if stmt == nil {
		return ""
	}
	if featureEquals(features, "correlated_subquery") {
		if out := decorrelateScalar(sql, stmt); out != "" {
			return out
		}
	}
	if len(prunable) > 0 {
		if out := pruneJoins(sql, prunable); out != "" {
			return out
		}
	}
	if featureEquals(features, "repeated_subquery_scan") {
		if out := materializeCTEs(sql, stmt); out != "" {
			return out
		}
	}
	if featureEquals(features, "subquery:in") {
		if out := semiJoinIN(sql, stmt); out != "" {
			return out
		}
	}
	return ""
}

// RewriteWriteSQL renders the guard for an unguarded INSERT ... ON CONFLICT DO
// UPDATE, or "" when the statement already has one / is not that shape.
func RewriteWriteSQL(sql string) string {
	update := reDoUpdate.FindStringIndex(sql)
	if update == nil || !reOnConflict.MatchString(sql) || reIsDistinctFrom.MatchString(sql[update[0]:]) {
		return ""
	}
	target := writeTarget(sql)
	if target == "" {
		return ""
	}
	rest := sql[update[1]:]
	setLoc := reSet.FindStringIndex(rest)
	if setLoc == nil {
		return ""
	}
	setStart := update[1] + setLoc[1]
	setEnd := len(sql)
	if loc := reReturning.FindStringIndex(sql[setStart:]); loc != nil {
		setEnd = setStart + loc[0]
	}
	if loc := strings.IndexByte(sql[setStart:setEnd], ';'); loc >= 0 {
		setEnd = setStart + loc
	}
	assignments := reAssign.FindAllStringSubmatch(sql[setStart:setEnd], -1)
	if len(assignments) == 0 {
		return ""
	}
	guard := make([]string, 0, len(assignments))
	for _, m := range assignments {
		guard = append(guard, target+"."+m[1]+" IS DISTINCT FROM EXCLUDED."+m[2])
	}
	insert := " WHERE " + strings.Join(guard, " AND ")
	// A non-empty WHERE after DO UPDATE SET already exists: extend it instead
	// of producing two WHERE clauses.
	if loc := reWhere.FindStringIndex(sql[setStart:setEnd]); loc != nil {
		insert = " AND " + strings.Join(guard, " AND ")
		setEnd = setStart + loc[0]
		// Insert at the end of the existing WHERE clause, before RETURNING or ;.
		if r := reReturning.FindStringIndex(sql[setEnd:]); r != nil {
			setEnd += r[0]
		}
		if semicolon := strings.IndexByte(sql[setEnd:], ';'); semicolon >= 0 {
			setEnd += semicolon
		} else {
			setEnd = len(sql)
		}
	}
	return strings.TrimSpace(sql[:setEnd]) + insert + sql[setEnd:]
}

var (
	reSet       = regexp.MustCompile(`(?is)\bSET\b`)
	reWhere     = regexp.MustCompile(`(?is)\bWHERE\b`)
	reReturning = regexp.MustCompile(`(?is)\bRETURNING\b`)
	reAssign    = regexp.MustCompile(`(?is)\b([A-Za-z_][A-Za-z0-9_$]*)\s*=\s*EXCLUDED\.([A-Za-z_][A-Za-z0-9_$]*)`)
)

func materializeCTEs(sql string, stmt *sqlparse.SelectStmt) string {
	out := sql
	changed := false
	for _, cte := range stmt.CTEs {
		if cte.Name == "" {
			continue
		}
		name := regexp.QuoteMeta(cte.Name)
		if regexp.MustCompile(`(?is)\b` + name + `\s+AS\s+MATERIALIZED\b`).MatchString(out) {
			continue
		}
		re := regexp.MustCompile(`(?is)(\b` + name + `\s+AS\s*)\(`)
		if re.MatchString(out) {
			out = re.ReplaceAllString(out, `${1}MATERIALIZED (`)
			changed = true
		}
	}
	if !changed {
		return ""
	}
	return strings.TrimSpace(out)
}

// pruneJoins removes only the joins the planner proved unreferenced. Joins that
// another ON clause still bridges stay in place; the classifier reports those
// as a manual transitive-chain simplification.
func pruneJoins(sql string, prunable map[string]bool) string {
	tokens, err := sqlparse.Lex(sql)
	if err != nil {
		return ""
	}
	type span struct{ start, end int }
	var spans []span
	depth := 0
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.Kind {
		case sqlparse.KindLParen:
			depth++
			continue
		case sqlparse.KindRParen:
			depth--
			continue
		}
		if depth != 0 || !tok.IsKeyword("join") {
			continue
		}
		startTok := i
		if i > 0 && isJoinModifier(tokens[i-1]) {
			startTok = i - 1
		}
		j := i + 1
		if j >= len(tokens) || tokens[j].Kind != sqlparse.KindIdent {
			continue
		}
		table := tokens[j].Text
		j++
		for j+1 < len(tokens) && tokens[j].Kind == sqlparse.KindDot && tokens[j+1].Kind == sqlparse.KindIdent {
			table = tokens[j+1].Text
			j += 2
		}
		alias := table
		if j < len(tokens) && tokens[j].IsKeyword("as") {
			if j+1 < len(tokens) && tokens[j+1].Kind == sqlparse.KindIdent {
				alias = tokens[j+1].Text
				j += 2
			}
		} else if j < len(tokens) && tokens[j].Kind == sqlparse.KindIdent && !tokens[j].IsKeyword("on") {
			alias = tokens[j].Text
			j++
		}
		if !prunable[alias] {
			continue
		}
		end := len(sql)
		d := 0
		for k := j; k < len(tokens); k++ {
			t := tokens[k]
			if t.Kind == sqlparse.KindLParen {
				d++
				continue
			}
			if t.Kind == sqlparse.KindRParen {
				d--
				continue
			}
			if d == 0 && (t.IsKeyword("join") || t.IsKeyword("where") || t.IsKeyword("group") ||
				t.IsKeyword("having") || t.IsKeyword("order") || t.IsKeyword("limit") || t.IsKeyword("union") ||
				t.Kind == sqlparse.KindEOF || (t.Kind == sqlparse.KindOperator && t.Text == ";")) {
				if off := offsetAt(sql, t.Pos); off >= 0 {
					end = off
				}
				break
			}
		}
		if start := offsetAt(sql, tokens[startTok].Pos); start >= 0 && end > start {
			spans = append(spans, span{start, end})
		}
	}
	if len(spans) == 0 {
		return ""
	}
	out := sql
	for i := len(spans) - 1; i >= 0; i-- {
		out = out[:spans[i].start] + out[spans[i].end:]
	}
	return strings.TrimSpace(out)
}

func isJoinModifier(tok sqlparse.Token) bool {
	return tok.IsKeyword("inner") || tok.IsKeyword("left") || tok.IsKeyword("right") ||
		tok.IsKeyword("full") || tok.IsKeyword("cross") || tok.IsKeyword("outer")
}

// decorrelateScalar rewrites a correlated scalar subquery in the SELECT list as
// a pre-aggregated LEFT JOIN. It handles the one-aggregate/one-equality shape
// the planner already proved; other shapes return "".
func decorrelateScalar(sql string, stmt *sqlparse.SelectStmt) string {
	outer := map[string]bool{}
	if ref := stmt.From.Ref(); ref != "" {
		outer[ref] = true
	}
	for _, join := range stmt.Joins {
		if ref := join.Table.Ref(); ref != "" {
			outer[ref] = true
		}
	}
	for _, scalar := range stmt.Scalars {
		if scalar.Subquery == nil || len(scalar.Subquery.Aggregates) == 0 {
			continue
		}
		inner, outerCol, ok := correlatedKey(scalar.Subquery, outer)
		if !ok {
			continue
		}
		start := offsetAt(sql, scalar.Pos)
		if start < 0 {
			continue
		}
		end := matchingParen(sql, start)
		if end < 0 {
			continue
		}
		subSQL := sql[start+1 : end]
		selectText, fromText, whereText := clauseTexts(subSQL)
		if selectText == "" || fromText == "" {
			continue
		}
		aggExpr, subAlias := stripSelectAlias(firstSelectItem(selectText))
		if aggExpr == "" {
			continue
		}
		outAlias := scalar.Alias
		if outAlias == "" {
			outAlias = subAlias
		}
		if outAlias == "" {
			outAlias = "agg_value"
		}
		whereRemaining := removeCorrelatedPredicate(whereText, inner, outerCol)
		innerAlias := "agg_" + sanitizeIdent(outAlias)
		innerSQL := "SELECT " + qual(inner) + ", " + aggExpr + " AS " + outAlias + " FROM " + fromText
		if whereRemaining != "" {
			innerSQL += " WHERE " + whereRemaining
		}
		innerSQL += " GROUP BY " + qual(inner)
		joinSQL := " LEFT JOIN (" + innerSQL + ") AS " + innerAlias +
			" ON " + innerAlias + "." + inner.Name + " = " + qual(outerCol)
		rewritten := sql[:start] + innerAlias + "." + outAlias + sql[end+1:]
		at := topLevelInsertionOffset(rewritten)
		if at < 0 || at > len(rewritten) {
			at = len(rewritten)
		}
		return strings.TrimSpace(rewritten[:at] + joinSQL + " " + rewritten[at:])
	}
	return ""
}

// semiJoinIN rewrites an uncorrelated IN (SELECT ...) predicate as a DISTINCT
// semi-join. A correlated IN is left to the scalar rewrite path.
func semiJoinIN(sql string, stmt *sqlparse.SelectStmt) string {
	in := findInSubquery(stmt.Where)
	if in == nil || in.Not || in.Subquery == nil || len(in.Subquery.Select) == 0 {
		return ""
	}
	outer := in.Column
	inner := in.Subquery.Select[0]
	if inner.Table == "" {
		inner.Table = in.Subquery.From.Ref()
	}
	needle := regexp.MustCompile(`(?is)\b` + regexp.QuoteMeta(qual(outer)) + `\s+IN\s*\(`)
	loc := needle.FindStringIndex(sql)
	if loc == nil {
		return ""
	}
	open := strings.IndexByte(sql[loc[0]:loc[1]], '(')
	if open < 0 {
		return ""
	}
	open += loc[0]
	close := matchingParen(sql, open)
	if close < 0 {
		return ""
	}
	subSQL := sql[open+1 : close]
	selectText, fromText, whereText := clauseTexts(subSQL)
	if selectText == "" || fromText == "" {
		return ""
	}
	innerExpr, _ := stripSelectAlias(firstSelectItem(selectText))
	innerAlias := "semi_1"
	innerSQL := "SELECT DISTINCT " + innerExpr + " FROM " + fromText
	if whereText != "" {
		innerSQL += " WHERE " + whereText
	}
	joinSQL := " JOIN (" + innerSQL + ") AS " + innerAlias +
		" ON " + innerAlias + "." + inner.Name + " = " + qual(outer)
	rewritten := sql[:loc[0]] + sql[close+1:]
	rewritten = cleanDanglingBoolean(rewritten)
	at := topLevelInsertionOffset(rewritten)
	if at < 0 || at > len(rewritten) {
		at = len(rewritten)
	}
	return strings.TrimSpace(rewritten[:at] + joinSQL + " " + rewritten[at:])
}

var (
	reDanglingWhere = regexp.MustCompile(`(?is)\bWHERE\s+(AND|OR)\s+`)
	reDanglingAnd   = regexp.MustCompile(`(?is)\b(AND|OR)\s+(AND|OR)\b`)
	reTrailingAnd   = regexp.MustCompile(`(?is)\s+(AND|OR)\s*$`)
	reEmptyWhere    = regexp.MustCompile(`(?is)\bWHERE\s*$`)
)

func cleanDanglingBoolean(sql string) string {
	out := reDanglingWhere.ReplaceAllString(sql, "WHERE ")
	out = reDanglingAnd.ReplaceAllString(out, "$1")
	out = reTrailingAnd.ReplaceAllString(out, "")
	out = reEmptyWhere.ReplaceAllString(out, "")
	return out
}

func findInSubquery(expr sqlparse.Expr) *sqlparse.InExpr {
	switch node := expr.(type) {
	case *sqlparse.AndExpr:
		if in := findInSubquery(node.Left); in != nil {
			return in
		}
		return findInSubquery(node.Right)
	case *sqlparse.OrExpr:
		if in := findInSubquery(node.Left); in != nil {
			return in
		}
		return findInSubquery(node.Right)
	case *sqlparse.InExpr:
		if node.Subquery != nil {
			return node
		}
	}
	return nil
}

func correlatedKey(sub *sqlparse.SelectStmt, outer map[string]bool) (sqlparse.ColumnRef, sqlparse.ColumnRef, bool) {
	local := sub.From.Ref()
	if local == "" {
		return sqlparse.ColumnRef{}, sqlparse.ColumnRef{}, false
	}
	for _, conj := range splitAnd(sub.Where) {
		cmp, ok := conj.(*sqlparse.CompareExpr)
		if !ok || cmp.Op != "=" || cmp.Other == nil {
			continue
		}
		if cmp.Column.Table == local && outer[cmp.Other.Table] {
			return cmp.Column, *cmp.Other, true
		}
		if cmp.Other.Table == local && outer[cmp.Column.Table] {
			return *cmp.Other, cmp.Column, true
		}
	}
	return sqlparse.ColumnRef{}, sqlparse.ColumnRef{}, false
}

// clauseTexts splits one SELECT body into its SELECT list, FROM body and WHERE
// body using the lexer's own parenthesis balance.
func clauseTexts(sql string) (selectText, fromText, whereText string) {
	tokens, err := sqlparse.Lex(sql)
	if err != nil {
		return "", "", ""
	}
	depth := 0
	selectEnd, fromStart, fromEnd, whereStart := -1, -1, -1, -1
	for _, tok := range tokens {
		switch tok.Kind {
		case sqlparse.KindLParen:
			depth++
			continue
		case sqlparse.KindRParen:
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		off := offsetAt(sql, tok.Pos)
		if off < 0 {
			continue
		}
		switch {
		case tok.IsKeyword("select") && selectEnd < 0:
			selectEnd = off + len(tok.Text)
			fromStart = selectEnd
		case tok.IsKeyword("from") && fromStart >= 0 && fromEnd < 0:
			selectText = strings.TrimSpace(sql[fromStart:off])
			fromStart = off + len(tok.Text)
			fromEnd = fromStart
		case (tok.IsKeyword("where") || tok.IsKeyword("group") || tok.IsKeyword("order") ||
			tok.IsKeyword("limit") || tok.IsKeyword("union")) && fromEnd >= 0:
			if fromText == "" {
				fromText = strings.TrimSpace(sql[fromEnd:off])
			}
			if tok.IsKeyword("where") && whereStart < 0 {
				whereStart = off + len(tok.Text)
				if off == fromEnd {
					fromEnd = off
				}
			}
			if tok.IsKeyword("group") || tok.IsKeyword("order") || tok.IsKeyword("limit") || tok.IsKeyword("union") {
				if whereStart >= 0 {
					whereText = strings.TrimSpace(sql[whereStart:off])
				}
				break
			}
		}
	}
	if fromText == "" && fromStart >= 0 {
		fromText = strings.TrimSpace(sql[fromStart:])
	}
	if whereStart >= 0 && whereText == "" {
		whereText = strings.TrimSpace(sql[whereStart:])
	}
	return selectText, fromText, whereText
}

func firstSelectItem(selectText string) string {
	depth, quote := 0, byte(0)
	for i := 0; i < len(selectText); i++ {
		c := selectText[i]
		if quote != 0 {
			if c == quote {
				if i+1 < len(selectText) && selectText[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				return strings.TrimSpace(selectText[:i])
			}
		}
	}
	return strings.TrimSpace(selectText)
}

func stripSelectAlias(expr string) (string, string) {
	re := regexp.MustCompile(`(?is)^(.*?)\s+AS\s+([A-Za-z_][A-Za-z0-9_$]*)\s*$`)
	if m := re.FindStringSubmatch(strings.TrimSpace(expr)); m != nil {
		return strings.TrimSpace(m[1]), m[2]
	}
	return strings.TrimSpace(expr), ""
}

func removeCorrelatedPredicate(where string, inner, outer sqlparse.ColumnRef) string {
	if strings.TrimSpace(where) == "" {
		return ""
	}
	a, b := qual(inner), qual(outer)
	out := where
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		re := regexp.MustCompile(`(?is)\b` + regexp.QuoteMeta(pair[0]) + `\s*=\s*` + regexp.QuoteMeta(pair[1]) + `\b`)
		out = re.ReplaceAllString(out, "")
	}
	return cleanDanglingBoolean(strings.TrimSpace(out))
}

func qual(ref sqlparse.ColumnRef) string {
	if ref.Table == "" {
		return ref.Name
	}
	return ref.Table + "." + ref.Name
}

func sanitizeIdent(value string) string {
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "agg"
	}
	return b.String()
}

func offsetAt(src string, pos sqlparse.Position) int {
	if pos.Line < 1 || pos.Column < 1 {
		return -1
	}
	line, col := 1, 1
	for i, r := range src {
		if line == pos.Line && col == pos.Column {
			return i
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return -1
}

func matchingParen(src string, open int) int {
	if open < 0 || open >= len(src) || src[open] != '(' {
		return -1
	}
	depth, quote := 0, byte(0)
	for i := open; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			if c == quote {
				if i+1 < len(src) && src[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func topLevelInsertionOffset(src string) int {
	for _, kw := range []string{"where", "group", "order", "limit", "union"} {
		if off := topLevelKeywordOffset(src, kw); off >= 0 {
			return off
		}
	}
	tokens, err := sqlparse.Lex(src)
	if err != nil {
		return len(src)
	}
	depth := 0
	for _, tok := range tokens {
		switch tok.Kind {
		case sqlparse.KindLParen:
			depth++
		case sqlparse.KindRParen:
			depth--
		}
		if depth == 0 && (tok.Kind == sqlparse.KindEOF || (tok.Kind == sqlparse.KindOperator && tok.Text == ";")) {
			if off := offsetAt(src, tok.Pos); off >= 0 {
				return off
			}
		}
	}
	return len(src)
}

func topLevelKeywordOffset(src, keyword string) int {
	tokens, err := sqlparse.Lex(src)
	if err != nil {
		return -1
	}
	depth := 0
	for _, tok := range tokens {
		switch tok.Kind {
		case sqlparse.KindLParen:
			depth++
			continue
		case sqlparse.KindRParen:
			depth--
			continue
		}
		if depth == 0 && tok.IsKeyword(keyword) {
			return offsetAt(src, tok.Pos)
		}
	}
	return -1
}
