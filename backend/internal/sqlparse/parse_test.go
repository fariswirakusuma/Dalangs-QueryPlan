package sqlparse

import (
	"math"
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func shop() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{
		{
			Name: "orders", Rows: 1_000_000, PageSize: 8192,
			Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000_000, Indexed: true},
				{Name: "customer_id", Distinct: 250_000},
				{Name: "status", Distinct: 5},
			},
		},
		{
			Name: "customers", Rows: 500_000, PageSize: 8192,
			Columns: []catalog.Column{
				{Name: "id", Distinct: 500_000, Indexed: true},
				{Name: "country", Distinct: 40},
			},
		},
	}}
}

// --- Lexer ---------------------------------------------------------------

func TestLexProducesKindsAndPositions(t *testing.T) {
	tokens, err := Lex("SELECT id FROM orders WHERE a = 1 AND b LIKE 'x%'")
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	want := []struct {
		kind Kind
		text string
	}{
		{KindIdent, "SELECT"}, {KindIdent, "id"}, {KindIdent, "FROM"}, {KindIdent, "orders"},
		{KindIdent, "WHERE"}, {KindIdent, "a"}, {KindOperator, "="}, {KindNumber, "1"},
		{KindIdent, "AND"}, {KindIdent, "b"}, {KindIdent, "LIKE"}, {KindString, "x%"},
		{KindEOF, ""},
	}
	if len(tokens) != len(want) {
		t.Fatalf("want %d tokens, got %d: %+v", len(want), len(tokens), tokens)
	}
	for i, expected := range want {
		if tokens[i].Kind != expected.kind || tokens[i].Text != expected.text {
			t.Fatalf("token %d: want %v %q, got %v %q", i, expected.kind, expected.text, tokens[i].Kind, tokens[i].Text)
		}
	}
	if got := tokens[0].Pos; got.Line != 1 || got.Column != 1 {
		t.Fatalf("first token position: %v", got)
	}
}

func TestLexTracksLineAndColumn(t *testing.T) {
	tokens, err := Lex("SELECT *\nFROM orders\nWHERE broken = ^1")
	if err == nil {
		t.Fatalf("expected an error for the stray '^', got %+v", tokens)
	}
	if !strings.Contains(err.Error(), "line 3, column 16") {
		t.Fatalf("position not tracked: %v", err)
	}
}

func TestLexSkipsCommentsAndStopsAtSemicolon(t *testing.T) {
	tokens, err := Lex("-- leading\nSELECT /* mid */ 1; DROP TABLE t")
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	for _, tok := range tokens {
		if strings.EqualFold(tok.Text, "drop") {
			t.Fatal("lexer kept scanning past the statement terminator")
		}
	}
}

func TestLexQuotedIdentifiersAreNotKeywords(t *testing.T) {
	tokens, err := Lex(`SELECT "select" FROM t`)
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	quoted := tokens[1]
	if quoted.Quoted != true || quoted.IsKeyword("select") {
		t.Fatalf("quoted identifier treated as a keyword: %+v", quoted)
	}
}

func TestLexRejectsUnterminatedString(t *testing.T) {
	if _, err := Lex("SELECT * FROM t WHERE a = 'open"); err == nil {
		t.Fatal("expected an unterminated string error")
	} else if !strings.Contains(err.Error(), "unterminated string") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// --- Parser --------------------------------------------------------------

func parse(t *testing.T, sql string) *SelectStmt {
	t.Helper()
	tokens, err := Lex(sql)
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	stmt, err := Parse(tokens)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return stmt
}

func TestParseAndBindsTighterThanOr(t *testing.T) {
	stmt := parse(t, "SELECT * FROM orders WHERE a = 1 OR b = 2 AND c = 3")
	or, ok := stmt.Where.(*OrExpr)
	if !ok {
		t.Fatalf("root should be OR, got %T", stmt.Where)
	}
	if _, ok := or.Right.(*AndExpr); !ok {
		t.Fatalf("AND must bind tighter than OR, right side is %T", or.Right)
	}
}

func TestParseParenthesesOverridePrecedence(t *testing.T) {
	stmt := parse(t, "SELECT * FROM orders WHERE (a = 1 OR b = 2) AND c = 3")
	if _, ok := stmt.Where.(*AndExpr); !ok {
		t.Fatalf("root should be AND, got %T", stmt.Where)
	}
}

func TestParseJoinWithAliasAndColumnComparison(t *testing.T) {
	stmt := parse(t, "SELECT o.id FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US'")
	if len(stmt.Joins) != 1 {
		t.Fatalf("want 1 join, got %d", len(stmt.Joins))
	}
	join := stmt.Joins[0]
	if join.Table.Ref() != "c" || join.Type != "INNER" {
		t.Fatalf("join not parsed: %+v", join)
	}
	cmp, ok := join.On.(*CompareExpr)
	if !ok || cmp.Other == nil {
		t.Fatalf("ON must be a column comparison, got %#v", join.On)
	}
	if cmp.Column.Name != "customer_id" || cmp.Other.Name != "id" {
		t.Fatalf("join columns wrong: %+v", cmp)
	}
}

func TestParseRejectsConstructsOutsideTheSubset(t *testing.T) {
	cases := map[string]string{
		"SELECT * FROM orders UNION SELECT * FROM customers": "UNION is not supported",
		"SELECT * FROM orders HAVING count(*) > 1":           "HAVING is not supported",
		"SELECT * FROM (SELECT 1) x":                         "subqueries",
		"SELECT DISTINCT id FROM orders":                     "DISTINCT is not supported",
	}
	for sql, want := range cases {
		tokens, err := Lex(sql)
		if err != nil {
			t.Fatalf("%q: lex: %v", sql, err)
		}
		_, err = Parse(tokens)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: want %q, got %v", sql, want, err)
		}
		if !strings.Contains(err.Error(), "line 1, column") {
			t.Fatalf("%q: error must carry a position, got %v", sql, err)
		}
	}
}

func TestParseJoinWithoutOnFails(t *testing.T) {
	tokens, _ := Lex("SELECT * FROM orders JOIN customers")
	if _, err := Parse(tokens); err == nil || !strings.Contains(err.Error(), "expected ON") {
		t.Fatalf("want an ON error, got %v", err)
	}
}

func TestParseAcceptsCrossAndFullJoins(t *testing.T) {
	stmt := parse(t, "SELECT * FROM orders o CROSS JOIN customers c")
	if len(stmt.Joins) != 1 || stmt.Joins[0].Type != "CROSS" || stmt.Joins[0].On != nil {
		t.Fatalf("CROSS join lost: %+v", stmt.Joins)
	}
	stmt = parse(t, "SELECT * FROM orders o FULL JOIN customers c ON o.customer_id = c.id")
	if len(stmt.Joins) != 1 || stmt.Joins[0].Type != "FULL" || stmt.Joins[0].On == nil {
		t.Fatalf("FULL join lost: %+v", stmt.Joins)
	}
}

// --- Lowering ------------------------------------------------------------

func lower(t *testing.T, sql string) cost.PlanSpec {
	t.Helper()
	spec, err := Compile(sql, shop())
	if err != nil {
		t.Fatalf("compile %q: %v", sql, err)
	}
	return spec
}

func TestLowerDerivesEqualitySelectivityFromDistinct(t *testing.T) {
	spec := lower(t, "SELECT * FROM orders WHERE customer_id = 42")
	if math.Abs(spec.Selectivity-1.0/250_000) > 1e-9 {
		t.Fatalf("want 1/distinct, got %v", spec.Selectivity)
	}
	if spec.FilterColumn != "customer_id" {
		t.Fatalf("filter column: %q", spec.FilterColumn)
	}
}

func TestLowerMultipliesAndConjuncts(t *testing.T) {
	spec := lower(t, "SELECT * FROM orders WHERE customer_id = 42 AND status = 'paid'")
	want := (1.0 / 250_000) * (1.0 / 5)
	if math.Abs(spec.Selectivity-want) > 1e-12 {
		t.Fatalf("want %v, got %v", want, spec.Selectivity)
	}
	// the most selective predicate decides which index may be used
	if spec.FilterColumn != "customer_id" {
		t.Fatalf("filter column: %q", spec.FilterColumn)
	}
}

func TestLowerUsesUnionFormulaForOr(t *testing.T) {
	spec := lower(t, "SELECT * FROM orders WHERE status = 'a' OR status = 'b'")
	want := 0.2 + 0.2 - 0.2*0.2
	if math.Abs(spec.Selectivity-want) > 1e-12 {
		t.Fatalf("want %v, got %v", want, spec.Selectivity)
	}
}

func TestLowerRangeAndLike(t *testing.T) {
	if got := lower(t, "SELECT * FROM orders WHERE id > 10").Selectivity; math.Abs(got-rangeSelectivity) > 1e-12 {
		t.Fatalf("range selectivity: %v", got)
	}
	if got := lower(t, "SELECT * FROM customers WHERE country LIKE 'US%'").Selectivity; math.Abs(got-1.0/40) > 1e-12 {
		t.Fatalf("prefix LIKE should use 1/distinct, got %v", got)
	}
	if got := lower(t, "SELECT * FROM customers WHERE country LIKE '%land'").Selectivity; math.Abs(got-prefixLikeSelectivity) > 1e-12 {
		t.Fatalf("leading-wildcard LIKE: %v", got)
	}
}

func TestLowerJoinKeyComesFromBothDistinctCounts(t *testing.T) {
	spec := lower(t, "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id")
	if len(spec.Joins) != 1 {
		t.Fatalf("want 1 join, got %+v", spec.Joins)
	}
	join := spec.Joins[0]
	if join.Table != "customers" || join.Column != "id" {
		t.Fatalf("join spec: %+v", join)
	}
	if math.Abs(join.Selectivity-1.0/500_000) > 1e-9 {
		t.Fatalf("want 1/max(distinct), got %v", join.Selectivity)
	}
}

func TestLowerSupportsJoinChains(t *testing.T) {
	cat := shop()
	cat.Tables = append(cat.Tables, catalog.Table{
		Name: "items", Rows: 10_000, PageSize: 8192,
		Columns: []catalog.Column{{Name: "order_id", Distinct: 9_000}, {Name: "qty", Distinct: 50}},
	})
	spec, err := Compile("SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id JOIN items i ON i.order_id = o.id", cat)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(spec.Joins) != 2 || spec.Joins[1].Table != "items" {
		t.Fatalf("join chain not lowered: %+v", spec.Joins)
	}
}

func TestLowerCrossJoinHasNoKeyAndFullKeepsEquality(t *testing.T) {
	spec := lower(t, "SELECT * FROM orders o CROSS JOIN customers c")
	if len(spec.Joins) != 1 {
		t.Fatalf("want 1 join, got %+v", spec.Joins)
	}
	cross := spec.Joins[0]
	if cross.Kind != "CROSS" || cross.Column != "" || cross.Selectivity != 1 {
		t.Fatalf("CROSS join spec: %+v", cross)
	}

	spec = lower(t, "SELECT * FROM orders o FULL OUTER JOIN customers c ON o.customer_id = c.id")
	full := spec.Joins[0]
	if full.Kind != "FULL" || full.Column != "id" || math.Abs(full.Selectivity-1.0/500_000) > 1e-9 {
		t.Fatalf("FULL equality join spec: %+v", full)
	}

	spec = lower(t, "SELECT * FROM orders o FULL JOIN customers c ON o.id > c.id")
	full = spec.Joins[0]
	if full.Kind != "FULL" || full.Column != "" || full.Selectivity != 1 {
		t.Fatalf("FULL non-equality join spec: %+v", full)
	}
}

func TestLowerRejectsUnknownAndAmbiguousColumns(t *testing.T) {
	if _, err := Compile("SELECT * FROM orders WHERE nope = 1", shop()); err == nil ||
		!strings.Contains(err.Error(), `column "nope" does not exist`) {
		t.Fatalf("want unknown column error, got %v", err)
	}
	_, err := Compile("SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id WHERE id = 1", shop())
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("want ambiguity error, got %v", err)
	}
}

func TestLowerRejectsUnknownTableAndBadJoin(t *testing.T) {
	if _, err := Compile("SELECT * FROM warehouses", shop()); err == nil ||
		!strings.Contains(err.Error(), "not in the catalog") {
		t.Fatalf("want missing table error, got %v", err)
	}
	if _, err := Compile("SELECT * FROM orders JOIN customers ON orders.total > customers.id", shop()); err == nil ||
		!strings.Contains(err.Error(), "needs an equality") {
		t.Fatalf("want join-key error, got %v", err)
	}
}

func TestLowerEmptyWhereSelectsEverything(t *testing.T) {
	spec := lower(t, "SELECT * FROM orders")
	if spec.Selectivity != 1 || spec.FilterColumn != "" || len(spec.Joins) != 0 {
		t.Fatalf("plain scan spec: %+v", spec)
	}
}

// --- Fuzz ----------------------------------------------------------------

func FuzzParseQuery(f *testing.F) {
	f.Add("SELECT * FROM orders WHERE customer_id = 42")
	f.Add("SELECT o.id FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.status LIKE 'pa%'")
	f.Add("SELECT * FROM orders WHERE (a = 1 OR b = 2) AND c >= 3")
	f.Add("SELECT")
	f.Add("SELECT * FROM (SELECT 1) x")
	f.Add("SELECT * FROM orders UNION SELECT 1")
	f.Add(`SELECT "weird ""name""" FROM t`)
	f.Add("SELECT * FROM t WHERE a = '")
	f.Fuzz(func(t *testing.T, sql string) {
		// The translator must never panic or hang: either a spec or an error.
		if _, err := Compile(sql, shop()); err == nil {
			return
		}
	})
}

func TestLexNewOperators(t *testing.T) {
	src := "a - b / c % 2 || d :: int -> 'x' ->> 'y' #> '{a}' #>> '{b}' " +
		"@> '{}' <@ '{}' ? 'k' ?| ARRAY['a'] ?& ARRAY['b'] ~ 'x' ~* 'y' !~ 'z' !~* 'w'"
	tokens, err := Lex(src)
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	var ops []string
	for _, tok := range tokens {
		if tok.Kind == KindOperator {
			ops = append(ops, tok.Text)
		}
	}
	want := []string{"-", "/", "%", "||", "::", "->", "->>", "#>", "#>>", "@>", "<@", "?", "?|", "?&", "~", "~*", "!~", "!~*"}
	if strings.Join(ops, " ") != strings.Join(want, " ") {
		t.Fatalf("operators = %v, want %v", ops, want)
	}
}

func TestLexMinusDoesNotBeatComments(t *testing.T) {
	tokens, err := Lex("x - 1\ny--not a minus\nz")
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	var words []string
	for _, tok := range tokens {
		if tok.Kind == KindIdent {
			words = append(words, tok.Text)
		}
	}
	if strings.Join(words, ",") != "x,y,z" {
		t.Fatalf("comment/minus disambiguation failed: %v", words)
	}
}
