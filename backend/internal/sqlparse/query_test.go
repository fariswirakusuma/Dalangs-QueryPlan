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

func TestParseQueryCrossAndFullJoins(t *testing.T) {
	stmt := parseQuery(t, `SELECT * FROM orders o CROSS JOIN customers c`)
	if len(stmt.Joins) != 1 || stmt.Joins[0].Type != "CROSS" || stmt.Joins[0].On != nil {
		t.Fatalf("CROSS join lost: %+v", stmt.Joins)
	}

	stmt = parseQuery(t, `SELECT * FROM orders o FULL OUTER JOIN customers c ON o.customer_id = c.id`)
	if len(stmt.Joins) != 1 || stmt.Joins[0].Type != "FULL" || stmt.Joins[0].On == nil {
		t.Fatalf("FULL join lost: %+v", stmt.Joins)
	}

	stmt = parseQuery(t, `SELECT * FROM orders o FULL JOIN customers c ON o.id > c.id`)
	if len(stmt.Joins) != 1 || stmt.Joins[0].Type != "FULL" || stmt.Joins[0].On == nil {
		t.Fatalf("FULL join without an equality lost: %+v", stmt.Joins)
	}
}

func TestParseQuerySetOpPrecedence(t *testing.T) {
	// INTERSECT binds tighter: A UNION (B INTERSECT C).
	stmt := parseQuery(t, `SELECT 1 UNION SELECT 2 INTERSECT SELECT 3`)
	if len(stmt.SetOps) != 1 || stmt.SetOps[0].Kind != "UNION" {
		t.Fatalf("root set op must be UNION: %+v", stmt.SetOps)
	}
	right := stmt.SetOps[0].Right
	if len(right.SetOps) != 1 || right.SetOps[0].Kind != "INTERSECT" {
		t.Fatalf("INTERSECT must attach to the UNION right operand: %+v", right.SetOps)
	}

	// Left-associative UNION/EXCEPT chain: (A INTERSECT B) UNION C.
	stmt = parseQuery(t, `SELECT 1 INTERSECT SELECT 2 UNION SELECT 3`)
	if len(stmt.SetOps) != 2 || stmt.SetOps[0].Kind != "INTERSECT" || stmt.SetOps[1].Kind != "UNION" {
		t.Fatalf("left-associative chain lost: %+v", stmt.SetOps)
	}

	stmt = parseQuery(t, `SELECT 1 UNION ALL SELECT 2`)
	if len(stmt.SetOps) != 1 || stmt.SetOps[0].Kind != "UNION" || !stmt.SetOps[0].All {
		t.Fatalf("UNION ALL lost: %+v", stmt.SetOps)
	}
}

func TestParseQueryAggregateDistinctAndArithmeticArg(t *testing.T) {
	stmt := parseQuery(t, `SELECT d.year, c.region,
		COUNT(DISTINCT f.order_id) AS total_orders,
		SUM(f.quantity * p.unit_price) AS gross_amount
	FROM mart.fct_order_items f
	JOIN mart.dim_date d ON f.date_key = d.date_key
	JOIN mart.dim_customer c ON f.customer_id = c.customer_id
	JOIN mart.dim_product p ON f.product_id = p.product_id
	WHERE d.year = 2026
	GROUP BY d.year, c.region
	ORDER BY gross_amount DESC`)
	if len(stmt.Aggregates) != 2 {
		t.Fatalf("want 2 aggregates, got %+v", stmt.Aggregates)
	}
	count := stmt.Aggregates[0]
	if !count.Distinct || !count.HasArg || count.Column.Table != "f" || count.Column.Name != "order_id" {
		t.Fatalf("COUNT(DISTINCT ...) not recorded: %+v", count)
	}
	if stmt.Aggregates[1].Alias != "gross_amount" {
		t.Fatalf("SUM alias lost: %+v", stmt.Aggregates[1])
	}
	if len(stmt.OrderBy) != 1 || stmt.OrderBy[0].Name != "gross_amount" {
		t.Fatalf("ORDER BY lost: %+v", stmt.OrderBy)
	}
	if len(stmt.GroupBy) != 2 || len(stmt.Joins) != 3 {
		t.Fatalf("GROUP BY/joins lost: %+v %+v", stmt.GroupBy, stmt.Joins)
	}
}

func TestParseQueryExpressionProjections(t *testing.T) {
	stmt := parseQuery(t, `SELECT f.quantity * p.unit_price AS gross,
		f.quantity + 1 next_qty,
		CASE WHEN d.year = 2026 THEN 'new' ELSE 'old' END AS era,
		CAST(f.quantity AS BIGINT) AS qty,
		COALESCE(c.region, 'unknown') AS region
	FROM orders f JOIN products p ON f.product_id = p.product_id`)
	if len(stmt.Exprs) != 5 {
		t.Fatalf("want 5 expression projections, got %+v", stmt.Exprs)
	}
	if stmt.Exprs[0].Alias != "gross" || len(stmt.Exprs[0].Columns) != 2 {
		t.Fatalf("arithmetic projection: %+v", stmt.Exprs[0])
	}
	if stmt.Exprs[1].Alias != "next_qty" || !hasProjectionColumn(stmt.Exprs[1], "quantity") {
		t.Fatalf("implicit alias lost: %+v", stmt.Exprs[1])
	}
	if stmt.Exprs[2].Alias != "era" || !hasProjectionColumn(stmt.Exprs[2], "year") {
		t.Fatalf("CASE projection: %+v", stmt.Exprs[2])
	}
	if stmt.Exprs[3].Alias != "qty" || !hasProjectionColumn(stmt.Exprs[3], "quantity") {
		t.Fatalf("CAST projection: %+v", stmt.Exprs[3])
	}
	if stmt.Exprs[4].Alias != "region" || !hasProjectionColumn(stmt.Exprs[4], "region") {
		t.Fatalf("COALESCE projection: %+v", stmt.Exprs[4])
	}
}

func hasProjectionColumn(expr ExprProjection, name string) bool {
	for _, col := range expr.Columns {
		if strings.EqualFold(col.Name, name) {
			return true
		}
	}
	return false
}

func TestParseQueryTailClauses(t *testing.T) {
	stmt := parseQuery(t, `SELECT DISTINCT ON (customer_id) customer_id, COUNT(*) AS n
		FROM orders GROUP BY ALL QUALIFY COUNT(*) > 1
		ORDER BY ALL LIMIT 10 OFFSET 5 ROWS`)
	if !stmt.Distinct || len(stmt.DistinctOn) != 1 || !stmt.GroupByAll || !stmt.OrderByAll {
		t.Fatalf("DISTINCT ON / GROUP BY ALL / ORDER BY ALL lost: %+v", stmt)
	}
	if stmt.Qualify == nil || stmt.Limit != 10 || stmt.Offset != 5 {
		t.Fatalf("QUALIFY/LIMIT/OFFSET lost: %+v", stmt)
	}

	fetch := parseQuery(t, `SELECT id FROM orders ORDER BY id OFFSET 20 ROWS FETCH NEXT 5 ROWS ONLY`)
	if fetch.Limit != 5 || fetch.Offset != 20 {
		t.Fatalf("FETCH NEXT lost: %+v", fetch)
	}

	top := parseQuery(t, `SELECT TOP 7 [id] FROM [orders]`)
	if top.Top != 7 {
		t.Fatalf("SELECT TOP lost: %+v", top)
	}
}

func TestParseQueryRangeNullAndILikePredicates(t *testing.T) {
	stmt := parseQuery(t, `SELECT id FROM orders
		WHERE id BETWEEN 10 AND 20 AND deleted_at IS NOT NULL AND status ILIKE 'pa%'`)
	and, ok := stmt.Where.(*AndExpr)
	if !ok {
		t.Fatalf("want AND root, got %T", stmt.Where)
	}
	tree, ok := and.Left.(*AndExpr)
	if !ok {
		t.Fatalf("want nested AND, got %T", and.Left)
	}
	between, ok := tree.Left.(*BetweenExpr)
	if !ok || between.Column.Name != "id" || between.Low.Text != "10" || between.High.Text != "20" {
		t.Fatalf("BETWEEN lost: %#v", tree.Left)
	}
	isNull, ok := tree.Right.(*IsNullExpr)
	if !ok || isNull.Column.Name != "deleted_at" || !isNull.Negated {
		t.Fatalf("IS NOT NULL lost: %#v", tree.Right)
	}
	if _, ok := and.Right.(*LikeExpr); !ok {
		t.Fatalf("ILIKE not parsed as LIKE: %T", and.Right)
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

func TestParseQueryFunctionJoinKeyAndBooleanLiteral(t *testing.T) {
	stmt := parseQuery(t, `SELECT d.year FROM orders f
		JOIN dim_date d ON CAST(f.order_date AS DATE) = d.date_key
		WHERE d.is_weekend = FALSE`)
	join := stmt.Joins[0].On
	fn, ok := join.(*FuncCompareExpr)
	if !ok {
		t.Fatalf("CAST join key not a FuncCompareExpr: %T", join)
	}
	if fn.Function != "CAST" || fn.Op != "=" || fn.Other == nil || fn.Literal != nil {
		t.Fatalf("function join key lost its column side: %+v", fn)
	}
	if fn.Column.Table != "f" || fn.Column.Name != "order_date" || fn.Other.Table != "d" || fn.Other.Name != "date_key" {
		t.Fatalf("function join columns wrong: %+v", fn)
	}
	cmp, ok := stmt.Where.(*CompareExpr)
	if !ok || cmp.Literal == nil || cmp.Literal.Kind != "bool" || cmp.Literal.Text != "false" {
		t.Fatalf("boolean literal not parsed as a literal: %#v", stmt.Where)
	}
}

func TestParseQueryFunctionPredicateComparesToAColumn(t *testing.T) {
	stmt := parseQuery(t, `SELECT id FROM orders WHERE LOWER(status) = status`)
	fn, ok := stmt.Where.(*FuncCompareExpr)
	if !ok || fn.Other == nil || fn.Column.Name != "status" || fn.Other.Name != "status" {
		t.Fatalf("function-to-column comparison lost: %#v", stmt.Where)
	}
}

func TestParseQueryPostfixPredicates(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		col  string
		op   string
	}{
		{"json text access", `SELECT * FROM t WHERE meta->>'tier' = 'GOLD'`, "meta", "="},
		{"jsonb contains", `SELECT * FROM t WHERE payload @> '{"a":1}'`, "payload", "@>"},
		{"json key exists", `SELECT * FROM t WHERE tags ? 'x'`, "tags", "?"},
		{"json any key", `SELECT * FROM t WHERE tags ?| ARRAY['a','b']`, "tags", "?|"},
		{"json all keys", `SELECT * FROM t WHERE tags ?& ARRAY['a','b']`, "tags", "?&"},
		{"cast", `SELECT * FROM t WHERE col::INTEGER = 1`, "col", "="},
		{"concat", `SELECT * FROM t WHERE a || b = 'x'`, "a", "="},
		{"division", `SELECT * FROM t WHERE a / b > 2`, "a", ">"},
		{"multiplication", `SELECT * FROM t WHERE a * b >= 2`, "a", ">="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt := parseQuery(t, tc.sql)
			chain, ok := stmt.Where.(*ChainExpr)
			if !ok {
				t.Fatalf("want ChainExpr, got %T", stmt.Where)
			}
			if chain.Column.Name != tc.col || chain.Op != tc.op {
				t.Fatalf("chain = %+v, want column %q op %q", chain, tc.col, tc.op)
			}
		})
	}
}

func TestParseQueryAggregatePredicatesAndWindows(t *testing.T) {
	stmt := parseQuery(t, `SELECT a FROM t GROUP BY a HAVING COUNT(DISTINCT a, b) > 1`)
	having, ok := stmt.Having.(*FuncCompareExpr)
	if !ok || having.Function != "COUNT" || having.Column.Name != "a" || having.Op != ">" {
		t.Fatalf("COUNT(DISTINCT a,b) lost: %#v", stmt.Having)
	}

	stmt = parseQuery(t, `SELECT meta->>'tier' AS tier, SUM(x) FILTER (WHERE y > 0) AS s
		FROM t GROUP BY meta->>'tier'`)
	if len(stmt.Aggregates) != 1 || stmt.Aggregates[0].Alias != "s" {
		t.Fatalf("FILTER aggregate lost: %+v", stmt.Aggregates)
	}

	stmt = parseQuery(t, `SELECT a FROM t
		QUALIFY ROW_NUMBER() OVER (PARTITION BY a ORDER BY SUM(x) DESC) <= 3`)
	qualify, ok := stmt.Qualify.(*FuncCompareExpr)
	if !ok || qualify.Function != "ROW_NUMBER" || qualify.Op != "<=" {
		t.Fatalf("window QUALIFY lost: %#v", stmt.Qualify)
	}
}

func TestParseQueryGroupAndOrderForms(t *testing.T) {
	cases := []string{
		`SELECT a, COUNT(*) FROM t GROUP BY 1 ORDER BY 1 DESC LIMIT 10`,
		`SELECT a, COUNT(*) FROM t GROUP BY ROLLUP(a, b)`,
		`SELECT a, COUNT(*) FROM t GROUP BY CUBE(a, b)`,
		`SELECT a, COUNT(*) FROM t GROUP BY GROUPING SETS ((a), (b))`,
		`SELECT a, SUM(x) FROM t GROUP BY a ORDER BY SUM(x) DESC`,
		`SELECT a, b FROM t ORDER BY a + b`,
		`SELECT a FROM t LIMIT ALL`,
		`SELECT a FROM t ORDER BY 1 OFFSET 5 ROWS FETCH NEXT 3 ROWS WITH TIES`,
	}
	for _, sql := range cases {
		if stmt := parseQuery(t, sql); stmt == nil {
			t.Fatalf("parse returned nil for %q", sql)
		}
	}
	stmt := parseQuery(t, `SELECT a, COUNT(*) FROM t GROUP BY ROLLUP(a, b)`)
	if !stmt.GroupByOther {
		t.Fatalf("ROLLUP not recorded: %+v", stmt)
	}
	stmt = parseQuery(t, `SELECT a, COUNT(*) FROM t GROUP BY 1`)
	if !stmt.GroupByOther {
		t.Fatalf("ordinal GROUP BY not recorded: %+v", stmt)
	}
}

func TestParseQueryDialectAggregates(t *testing.T) {
	cases := []struct {
		sql  string
		name string
	}{
		{`SELECT STRING_AGG(name, ',' ORDER BY name) AS s FROM t`, "string_agg"},
		{`SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY x) AS p FROM t`, "percentile_cont"},
		{`SELECT GROUP_CONCAT(name ORDER BY name SEPARATOR ';') AS g FROM t`, "group_concat"},
		{`SELECT ARRAY_AGG(x ORDER BY y) AS a FROM t`, "array_agg"},
		{`SELECT JSONB_AGG(x) AS j FROM t`, "jsonb_agg"},
		{`SELECT APPROX_COUNT_DISTINCT(x) AS n FROM t`, "approx_count_distinct"},
		{`SELECT LIST(x ORDER BY y) AS l FROM t`, "list"},
		{`SELECT GROUPING(x) AS gx FROM t`, "grouping"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmt := parseQuery(t, tc.sql)
			if len(stmt.Aggregates) != 1 {
				t.Fatalf("want 1 aggregate, got %+v", stmt.Aggregates)
			}
			if !strings.EqualFold(stmt.Aggregates[0].Name, tc.name) {
				t.Fatalf("aggregate = %q, want %q", stmt.Aggregates[0].Name, tc.name)
			}
		})
	}
}

func TestParseQueryColumnsExcludeProjection(t *testing.T) {
	stmt := parseQuery(t, `SELECT COLUMNS(*) EXCLUDE (x) FROM t`)
	if len(stmt.Exprs) != 1 {
		t.Fatalf("COLUMNS(*) EXCLUDE not consumed as a projection: %+v", stmt.Exprs)
	}
}

func TestParseQueryWindowSuffixesAndExpressions(t *testing.T) {
	stmt := parseQuery(t, `SELECT FIRST_VALUE(x) IGNORE NULLS OVER (PARTITION BY g ORDER BY y) AS fv FROM t`)
	if len(stmt.Windows) != 1 || !strings.EqualFold(stmt.Windows[0].Name, "first_value") {
		t.Fatalf("FIRST_VALUE IGNORE NULLS window lost: %+v", stmt.Windows)
	}
	if len(stmt.Windows[0].PartitionBy) != 1 || len(stmt.Windows[0].OrderBy) != 1 {
		t.Fatalf("window partition/order lost: %+v", stmt.Windows[0])
	}

	for _, sql := range []string{
		`SELECT ROW_NUMBER() OVER (ORDER BY SUM(x) DESC) AS rn FROM t`,
		`SELECT ROW_NUMBER() OVER (ORDER BY 1) AS rn FROM t`,
		`SELECT SUM(x) OVER (PARTITION BY g ORDER BY y ROWS BETWEEN 1 PRECEDING AND CURRENT ROW) AS s FROM t`,
	} {
		stmt := parseQuery(t, sql)
		if len(stmt.Windows) != 1 {
			t.Fatalf("%q: window not parsed: %+v", sql, stmt.Windows)
		}
	}
}

func TestParseQueryWindowPartitionExpressionKeepsOrderBy(t *testing.T) {
	stmt := parseQuery(t, `SELECT ROW_NUMBER() OVER (PARTITION BY meta->>'tier' ORDER BY y) AS rn FROM t`)
	if len(stmt.Windows) != 1 {
		t.Fatalf("window lost: %+v", stmt.Windows)
	}
	win := stmt.Windows[0]
	if len(win.PartitionBy) != 0 || len(win.OrderBy) != 1 || win.OrderBy[0].Name != "y" {
		t.Fatalf("partition expression swallowed ORDER BY: %+v", win)
	}
}

func TestParseQueryGroupExpressionBeforeOrderBy(t *testing.T) {
	stmt := parseQuery(t, `SELECT meta->>'tier' AS tier, COUNT(*) AS n
		FROM t GROUP BY meta->>'tier' ORDER BY 1`)
	if !stmt.GroupByOther || len(stmt.GroupBy) != 1 || stmt.GroupBy[0].Name != "meta" {
		t.Fatalf("GROUP BY expression lost: %+v", stmt.GroupBy)
	}
}
