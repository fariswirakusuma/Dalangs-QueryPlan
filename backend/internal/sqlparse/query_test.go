package sqlparse

import (
	"strings"
	"testing"
)

func parseQuery(t *testing.T, sql string) *SelectStmt {
	t.Helper()
	tokens, err := Lex(sql)
	if err != nil {
		t.Fatalf("lex %q: %v", sql, err)
	}
	stmt, err := ParseQuery(tokens)
	if err != nil {
		t.Fatalf("ParseQuery %q: %v", sql, err)
	}
	return stmt
}

func TestParseQueryWithRecursiveCTE(t *testing.T) {
	stmt := parseQuery(t, `WITH RECURSIVE reach AS (
		SELECT id FROM orders
		UNION ALL
		SELECT o.id FROM orders o JOIN reach r ON o.customer_id = r.id
	) SELECT * FROM reach`)
	if !stmt.Recursive || len(stmt.CTEs) != 1 {
		t.Fatalf("recursive CTE not parsed: recursive=%v ctes=%d", stmt.Recursive, len(stmt.CTEs))
	}
	body := stmt.CTEs[0].Body
	if len(body.SetOps) != 1 || body.SetOps[0].Kind != "UNION" || !body.SetOps[0].All {
		t.Fatalf("recursive member lost: %+v", body.SetOps)
	}
}

func TestParseQueryDerivedTableAndSubqueries(t *testing.T) {
	stmt := parseQuery(t, `SELECT x.id FROM (SELECT id FROM orders) x
		WHERE x.id IN (SELECT customer_id FROM orders)
		OR EXISTS (SELECT 1 FROM customers c WHERE c.id = x.id)`)
	if stmt.From.Subquery == nil || stmt.From.Ref() != "x" {
		t.Fatalf("derived table not parsed: %+v", stmt.From)
	}
	or, ok := stmt.Where.(*OrExpr)
	if !ok {
		t.Fatalf("want OR root, got %T", stmt.Where)
	}
	if _, ok := or.Left.(*InExpr); !ok {
		t.Fatalf("IN subquery not parsed: %T", or.Left)
	}
	if _, ok := or.Right.(*ExistsExpr); !ok {
		t.Fatalf("EXISTS subquery not parsed: %T", or.Right)
	}
}

func TestParseQueryScalarSubqueryInSelectList(t *testing.T) {
	stmt := parseQuery(t, `SELECT c.id,
		(SELECT max(o.id) FROM orders o WHERE o.customer_id = c.id) AS last_order
		FROM customers c`)
	if len(stmt.Scalars) != 1 || stmt.Scalars[0].Alias != "last_order" {
		t.Fatalf("select-list scalar subquery not parsed: %+v", stmt.Scalars)
	}
}

func TestParseQueryGroupByHavingDistinctAndWindow(t *testing.T) {
	stmt := parseQuery(t, `SELECT DISTINCT customer_id, count(*) AS n,
		row_number() OVER (PARTITION BY customer_id ORDER BY id) AS rn
		FROM orders GROUP BY customer_id HAVING count(*) > 1`)
	if !stmt.Distinct {
		t.Fatal("DISTINCT not recorded")
	}
	if len(stmt.GroupBy) != 1 || stmt.GroupBy[0].Name != "customer_id" {
		t.Fatalf("GROUP BY not parsed: %+v", stmt.GroupBy)
	}
	if len(stmt.Aggregates) != 1 || stmt.Aggregates[0].Alias != "n" {
		t.Fatalf("aggregate not parsed: %+v", stmt.Aggregates)
	}
	if len(stmt.Windows) != 1 || stmt.Windows[0].Name != "row_number" {
		t.Fatalf("window function not parsed: %+v", stmt.Windows)
	}
	if len(stmt.Windows[0].PartitionBy) != 1 || len(stmt.Windows[0].OrderBy) != 1 {
		t.Fatalf("window clauses not parsed: %+v", stmt.Windows[0])
	}
	if stmt.Having == nil {
		t.Fatal("HAVING not parsed")
	}
}

func TestParseQueryNonSargablePredicates(t *testing.T) {
	stmt := parseQuery(t, `SELECT * FROM orders WHERE LOWER(status) = 'paid' AND qty + 1 = 10`)
	and, ok := stmt.Where.(*AndExpr)
	if !ok {
		t.Fatalf("want AND root, got %T", stmt.Where)
	}
	if _, ok := and.Left.(*FuncCompareExpr); !ok {
		t.Fatalf("function predicate not parsed: %T", and.Left)
	}
	arith, ok := and.Right.(*ArithExpr)
	if !ok || arith.ArithOp != "+" {
		t.Fatalf("arithmetic predicate not parsed: %T", and.Right)
	}
}

func TestParseQueryRejectsConstructsOutsideTheSubset(t *testing.T) {
	cases := map[string]string{
		"SELECT * FROM orders o CROSS JOIN customers c": "CROSS joins are not supported",
		"SELECT * FROM orders ORDER BY id":              "ORDER BY is not supported",
		"SELECT * FROM orders LIMIT 10":                 "LIMIT is not supported",
	}
	for sql, want := range cases {
		tokens, err := Lex(sql)
		if err != nil {
			t.Fatalf("%q: lex: %v", sql, err)
		}
		_, err = ParseQuery(tokens)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: want %q, got %v", sql, want, err)
		}
		if !strings.Contains(err.Error(), "line 1, column") {
			t.Fatalf("%q: error must carry a position, got %v", sql, err)
		}
	}
}

func TestParseQueryDepthIsBounded(t *testing.T) {
	var b strings.Builder
	for i := 0; i < maxQueryDepth+1; i++ {
		b.WriteString("SELECT * FROM (")
	}
	b.WriteString("SELECT * FROM orders")
	for i := 0; i < maxQueryDepth+1; i++ {
		b.WriteString(") x")
	}
	tokens, err := Lex(b.String())
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	if _, err := ParseQuery(tokens); err == nil || !strings.Contains(err.Error(), "query nesting exceeds") {
		t.Fatalf("want a bounded nesting error, got %v", err)
	}
}
