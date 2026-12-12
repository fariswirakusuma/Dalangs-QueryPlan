package planner

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func relationSet(n int) []relation {
	out := make([]relation, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("t%d", i)
		tbl := catalog.Table{
			Name: name, Rows: 10_000 + i*100, PageSize: 8192,
			Columns: []catalog.Column{{Name: "k", Distinct: 1000}},
		}
		scan := cost.BestScan(tbl, "", 1)
		out = append(out, relation{
			ref: name, catName: name, table: tbl,
			keyCol: "k", keySel: 1.0 / 1000,
			filterSel: 1,
			whenFirst: scan, whenJoined: scan,
		})
	}
	return out
}

func TestOrderLeftDeepIsDeterministic(t *testing.T) {
	for _, count := range []int{8, 12} {
		rels := relationSet(count)
		orderA, nodeA, bushyA := orderLeftDeep(rels)
		orderB, nodeB, bushyB := orderLeftDeep(rels)
		if bushyA != bushyB {
			t.Fatalf("%d relations: bushy flag drifted between runs", count)
		}
		if nodeA.Cost != nodeB.Cost || !sameOrder(orderA, orderB) {
			t.Fatalf("%d relations: order drifted between runs", count)
		}
		if len(orderA) != count {
			t.Fatalf("%d relations: got %d positions", count, len(orderA))
		}
		seen := make(map[int]bool, count)
		for _, idx := range orderA {
			if idx < 0 || idx >= count || seen[idx] {
				t.Fatalf("%d relations: invalid order %v", count, orderA)
			}
			seen[idx] = true
		}
	}
}

// bushyRelations is a four-relation shape where pairing the two large tables
// with the two small ones (each small join is selective) beats every left-deep
// order. The DP must return the paired tree, not a chain.
func bushyRelations() []relation {
	rows := []int{10, 10, 1_000_000, 1_000_000}
	sels := []float64{0.001, 0.001, 1, 1}
	out := make([]relation, len(rows))
	for i := range rows {
		name := fmt.Sprintf("b%d", i)
		tbl := catalog.Table{
			Name: name, Rows: rows[i], PageSize: 8192,
			Columns: []catalog.Column{{Name: "k", Distinct: 1000}},
		}
		out[i] = relation{
			ref: name, catName: name, table: tbl, keyCol: "k", keySel: sels[i],
			filterSel: 1,
			whenFirst: cost.BestScan(tbl, "", 1), whenJoined: cost.BestScan(tbl, "k", sels[i]),
		}
	}
	return out
}

// bruteLeftDeep enumerates every left-deep order to give the bushy test a real
// baseline instead of a hard-coded number.
func bruteLeftDeep(rels []relation) float64 {
	n := len(rels)
	perm := make([]int, n)
	for i := range perm {
		perm[i] = i
	}
	best := math.Inf(1)
	var walk func(k int)
	walk = func(k int) {
		if k == n {
			node := rels[perm[0]].whenFirst
			for _, idx := range perm[1:] {
				node = labeledJoin(node, rels[idx], "")
			}
			if node.Cost < best {
				best = node.Cost
			}
			return
		}
		for i := k; i < n; i++ {
			perm[k], perm[i] = perm[i], perm[k]
			walk(k + 1)
			perm[k], perm[i] = perm[i], perm[k]
		}
	}
	walk(0)
	return best
}

func TestOrderDPFindsBushyPlan(t *testing.T) {
	rels := bushyRelations()
	_, node, bushy := orderLeftDeep(rels)
	if !bushy {
		t.Fatalf("a paired plan should be bushy, got left-deep cost %.4f", node.Cost)
	}
	if len(node.Children) != 2 {
		t.Fatalf("bushy root should have two children, got %d", len(node.Children))
	}
	for i, child := range node.Children {
		if len(child.Children) != 2 {
			t.Fatalf("child %d of a bushy plan is not an internal join: %s", i, child.Op)
		}
	}
	left := bruteLeftDeep(rels)
	if !(node.Cost < left) {
		t.Fatalf("bushy cost %.4f is not below the best left-deep %.4f", node.Cost, left)
	}

	// Determinism: the same relations must produce the same tree, not just a
	// same-cost plan with a different shape.
	_, again, _ := orderLeftDeep(rels)
	if !sameTree(node, again) {
		t.Fatalf("bushy plan tree drifted between runs:\n%v\n%v", node, again)
	}
}

func sameTree(a, b cost.Node) bool {
	if a.Op != b.Op || a.Cost != b.Cost || a.Rows != b.Rows || len(a.Children) != len(b.Children) {
		return false
	}
	for i := range a.Children {
		if !sameTree(a.Children[i], b.Children[i]) {
			return false
		}
	}
	return true
}

func TestOrderDPTwelveRelations(t *testing.T) {
	rels := relationSet(12)
	started := time.Now()
	order, node, _ := orderLeftDeep(rels)
	elapsed := time.Since(started)
	t.Logf("12-relation bushy DP: %s", elapsed)
	if len(order) != 12 {
		t.Fatalf("want 12 relations in the order, got %d", len(order))
	}
	if node.Op == "" || node.Cost <= 0 {
		t.Fatalf("12-relation plan is empty: %+v", node)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("12-relation DP took %s, not practical in Wasm", elapsed)
	}
}

// TestAnalyzeBushyPlanIsNotProjectable drives the same choice through Analyze:
// a bushy tree cannot be replayed by the left-deep PlanSpec projector.
func TestAnalyzeBushyPlanIsNotProjectable(t *testing.T) {
	tables := []catalog.Table{
		{Name: "d.public.t0", Rows: 10, PageSize: 8192, Columns: []catalog.Column{{Name: "k", Distinct: 1}, {Name: "j", Distinct: 1}}},
		{Name: "d.public.t1", Rows: 10, PageSize: 8192, Columns: []catalog.Column{{Name: "k", Distinct: 1}, {Name: "j", Distinct: 1000}}},
		{Name: "d.public.t2", Rows: 10, PageSize: 8192, Columns: []catalog.Column{{Name: "k", Distinct: 1}, {Name: "j", Distinct: 1}}},
		{Name: "d.public.t3", Rows: 10, PageSize: 8192, Columns: []catalog.Column{{Name: "k", Distinct: 1}, {Name: "j", Distinct: 1000}}},
	}
	res, err := Analyze(`SELECT t0.k FROM d.public.t0 t0
		JOIN d.public.t1 t1 ON t1.k = t0.k
		JOIN d.public.t2 t2 ON t2.j = t0.j
		JOIN d.public.t3 t3 ON t3.j = t2.j`, catalog.Catalog{Tables: tables}, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(res.Root.Children) != 2 || len(res.Root.Children[1].Children) == 0 {
		t.Fatalf("expected a bushy plan, got %+v", res.Root)
	}
	if res.Projectable {
		t.Fatal("a bushy plan must not be projectable")
	}
}

func sameOrder(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func testCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{{
		Name: "orders", Rows: 100_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 100_000, Indexed: true, Type: "integer"},
			{Name: "customer_id", Distinct: 25_000, Type: "integer"},
		},
	}}}
}

func TestAnalyzeMemoizesAReusedCTE(t *testing.T) {
	res, err := Analyze(`WITH c AS (
		SELECT id, customer_id FROM orders WHERE id > 10
	) SELECT a.id FROM c a JOIN c b ON a.customer_id = b.customer_id`, testCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if !hasFeature(res.Features, "cte_reused") {
		t.Fatalf("CTE reuse not reported: %+v", res.Features)
	}
	if res.Total <= 0 {
		t.Fatalf("CTE plan has no cost: %+v", res)
	}
}

func TestAnalyzeNestingIsBounded(t *testing.T) {
	sql := "SELECT * FROM orders"
	for i := 0; i < 20; i++ {
		sql = "SELECT * FROM (" + sql + ") x"
	}
	_, err := Analyze(sql, testCatalog(), DefaultOptions())
	if err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Fatalf("want a bounded nesting error, got %v", err)
	}
}

func TestAnalyzeRelationLimitFailsClosed(t *testing.T) {
	tables := make([]catalog.Table, 0, 33)
	for i := 0; i < 33; i++ {
		tables = append(tables, catalog.Table{
			Name: fmt.Sprintf("d.public.t%d", i), Rows: 1000, PageSize: 8192,
			Columns: []catalog.Column{{Name: "k", Distinct: 100}},
		})
	}
	sql := "SELECT t0.k FROM d.public.t0 t0"
	for i := 1; i < 33; i++ {
		sql += fmt.Sprintf(" JOIN d.public.t%d t%d ON t%d.k = t0.k", i, i, i)
	}
	_, err := Analyze(sql, catalog.Catalog{Tables: tables}, DefaultOptions())
	if err == nil || !strings.Contains(err.Error(), "E_LIMIT_JOINS") {
		t.Fatalf("want E_LIMIT_JOINS, got %v", err)
	}
}

func TestProjectableSpecReproducesTheOrderedPlan(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{
		{Name: "orders", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 1_000_000, Indexed: true},
			{Name: "customer_id", Distinct: 250_000},
		}},
		{Name: "items", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "order_id", Distinct: 40_000},
			{Name: "qty", Distinct: 100},
		}},
		{Name: "customers", Rows: 500_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 500_000, Indexed: true},
		}},
	}}
	res, err := Analyze(`SELECT o.id FROM orders o
		JOIN items i ON i.order_id = o.id
		JOIN customers c ON c.id = o.customer_id`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if !res.Projectable {
		t.Fatalf("a base-table query must stay projectable: %+v", res)
	}
	replayed, err := cost.Compute(cat, res.Spec)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if replayed.Total != res.Total {
		t.Fatalf("projection spec drifted from the ordered plan: %.6f != %.6f", replayed.Total, res.Total)
	}
}

func TestProjectSpecCarriesPredicatesGroupByAndProjection(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "users", Rows: 10_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 10_000},
			{Name: "email", Distinct: 9_000},
			{Name: "status", Distinct: 5},
		},
	}}}
	res, err := Analyze(`SELECT status, COUNT(*) FROM users
		WHERE LOWER(email) = 'a@b' AND status = 'ok'
		GROUP BY status ORDER BY status`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(res.Spec.Predicates) != 2 {
		t.Fatalf("predicates not carried into the replay spec: %+v", res.Spec.Predicates)
	}
	for _, pred := range res.Spec.Predicates {
		if pred.Table != "users" {
			t.Fatalf("predicate table not remapped to the catalog name: %+v", pred)
		}
	}
	if len(res.Spec.GroupBy) != 1 || !strings.EqualFold(res.Spec.GroupBy[0].Column, "status") {
		t.Fatalf("GROUP BY not carried into the replay spec: %+v", res.Spec.GroupBy)
	}
	var projected []string
	for _, p := range res.Spec.Projection {
		if p.Table == "users" {
			projected = p.Columns
		}
	}
	if len(projected) < 2 {
		t.Fatalf("projection not carried into the replay spec: %+v", res.Spec.Projection)
	}
}

func TestAnalyzeAcceptsThirtyTwoRelations(t *testing.T) {
	tables := make([]catalog.Table, 0, 32)
	for i := 0; i < 32; i++ {
		tables = append(tables, catalog.Table{
			Name: fmt.Sprintf("d.public.t%d", i), Rows: 10_000, PageSize: 8192,
			Columns: []catalog.Column{{Name: "k", Distinct: 1000}},
		})
	}
	sql := "SELECT t0.k FROM d.public.t0 t0"
	for i := 1; i < 32; i++ {
		sql += fmt.Sprintf(" JOIN d.public.t%d t%d ON t%d.k = t0.k", i, i, i)
	}
	res, err := Analyze(sql, catalog.Catalog{Tables: tables}, DefaultOptions())
	if err != nil {
		t.Fatalf("32 relations must stay within the limit: %v", err)
	}
	if res.Total <= 0 || len(res.Tables) != 32 {
		t.Fatalf("32-relation plan incomplete: got %d tables", len(res.Tables))
	}
}

func hasFeature(features []string, want string) bool {
	for _, feature := range features {
		if feature == want {
			return true
		}
	}
	return false
}

// analyticalCatalog is the mart star schema from the reproduced failure.
func analyticalCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{
		{Name: "mart.fct_order_items", Rows: 5_000_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "order_id", Distinct: 400_000, Type: "bigint"},
			{Name: "order_date", Distinct: 4_000, Type: "date"},
			{Name: "date_key", Distinct: 4_000, Type: "date"},
			{Name: "customer_id", Distinct: 200_000, Type: "bigint"},
			{Name: "product_id", Distinct: 50_000, Type: "bigint"},
			{Name: "quantity", Distinct: 100, Type: "integer"},
		}},
		{Name: "mart.dim_date", Rows: 4_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "date_key", Distinct: 4_000, Indexed: true, Type: "date"},
			{Name: "year", Distinct: 20, Type: "integer"},
			{Name: "quarter", Distinct: 80, Type: "integer"},
			{Name: "is_weekend", Distinct: 2, Type: "boolean"},
		}},
		{Name: "mart.dim_customer", Rows: 200_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "customer_id", Distinct: 200_000, Indexed: true, Type: "bigint"},
			{Name: "region", Distinct: 40, Type: "varchar"},
			{Name: "province", Distinct: 40, Type: "varchar"},
			{Name: "tier", Distinct: 5, Type: "varchar"},
		}},
		{Name: "mart.dim_product", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "product_id", Distinct: 50_000, Indexed: true, Type: "bigint"},
			{Name: "category", Distinct: 120, Type: "varchar"},
			{Name: "unit_price", Distinct: 30_000, Type: "numeric"},
		}},
	}}
}

func TestAnalyzeAnalyticalStarSchema(t *testing.T) {
	res, err := Analyze(`SELECT d.year, c.region,
		COUNT(DISTINCT f.order_id) AS total_orders,
		SUM(f.quantity * p.unit_price) AS gross_amount
	FROM mart.fct_order_items f
	JOIN mart.dim_date d ON f.date_key = d.date_key
	JOIN mart.dim_customer c ON f.customer_id = c.customer_id
	JOIN mart.dim_product p ON f.product_id = p.product_id
	WHERE d.year = 2026
	GROUP BY d.year, c.region
	ORDER BY gross_amount DESC`, analyticalCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analytical query must analyze: %v", err)
	}
	if res.Total <= 0 || res.Rows <= 0 {
		t.Fatalf("analytical plan has no cost/rows: %+v", res)
	}
	if res.Projectable {
		t.Fatal("aggregate/expression block must not be projectable")
	}
	if len(res.Tables) != 4 || !hasFeature(res.Features, "order_by") || !featureHasPrefix(res.Features, "group_by:") {
		t.Fatalf("features/tables missing: %v %v", res.Features, res.Tables)
	}
}

func TestAnalyzeQuerySurfaceDoesNotError(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "orders", Rows: 1_000_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 1_000_000, Indexed: true, Type: "integer"},
			{Name: "customer_id", Distinct: 250_000, Type: "integer"},
			{Name: "status", Distinct: 5, Type: "text"},
			{Name: "deleted_at", Distinct: 100, Type: "timestamp"},
			{Name: "qty", Distinct: 100, Type: "integer"},
			{Name: "unit_price", Distinct: 900_000, Type: "numeric"},
		},
	}}}
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{"count distinct", "SELECT customer_id, COUNT(DISTINCT id) AS n FROM orders GROUP BY customer_id", "group_by"},
		{"sum arithmetic", "SELECT SUM(qty * unit_price) AS gross FROM orders", "group_by"},
		{"case projection", "SELECT CASE WHEN status = 'paid' THEN 1 ELSE 0 END AS paid FROM orders", "expr_projection"},
		{"order and limit", "SELECT id FROM orders ORDER BY id DESC LIMIT 10", "limit"},
		{"group by all", "SELECT customer_id, COUNT(*) AS n FROM orders GROUP BY ALL", "group_by_all"},
		{"qualify", "SELECT id, COUNT(*) AS n FROM orders GROUP BY id QUALIFY COUNT(*) > 1", "qualify"},
		{"range null ilike", "SELECT id FROM orders WHERE id BETWEEN 1 AND 9 AND deleted_at IS NULL AND status ILIKE 'pa%'", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Analyze(tc.sql, cat, DefaultOptions())
			if err != nil {
				t.Fatalf("analyze: %v", err)
			}
			if res.Total <= 0 {
				t.Fatalf("plan has no cost: %+v", res)
			}
			if tc.want != "" && !featureHasPrefix(res.Features, tc.want) {
				t.Fatalf("%q feature missing: %v", tc.want, res.Features)
			}
		})
	}
}

// The exact analytical query from the follow-up: the date join keys on a
// function, and the weekend filter compares against a boolean literal.
func TestAnalyzeCastJoinKeyAndBooleanFilter(t *testing.T) {
	res, err := Analyze(`SELECT d.year, d.quarter, c.province, c.tier,
		COUNT(DISTINCT f.order_id) AS total_orders,
		SUM(f.quantity * p.unit_price) AS gross_amount
	FROM mart.fct_order_items f
	JOIN mart.dim_date d ON CAST(f.order_date AS DATE) = d.date_key
	JOIN mart.dim_customer c ON f.customer_id = c.customer_id
	JOIN mart.dim_product p ON f.product_id = p.product_id
	WHERE d.year = 2026 AND d.is_weekend = FALSE
	GROUP BY d.year, d.quarter, c.province, c.tier
	ORDER BY gross_amount DESC`, analyticalCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("cast join key / boolean filter must analyze: %v", err)
	}
	if res.Total <= 0 || res.Rows <= 0 {
		t.Fatalf("plan has no cost/rows: %+v", res)
	}
	if len(res.Tables) != 4 || !featureHasPrefix(res.Features, "group_by:") {
		t.Fatalf("tables/features missing: %v %v", res.Tables, res.Features)
	}
}

// The MVP analytical query exercises JSON access, casts, FILTER aggregates,
// ROLLUP, a window QUALIFY and ordinal ORDER BY at once.
func TestAnalyzeMVPAnalyticalQuery(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "t", Rows: 1_000_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "meta", Distinct: 500_000, Type: "jsonb"},
			{Name: "payload", Distinct: 400_000, Type: "jsonb"},
			{Name: "created_at", Distinct: 900_000, Type: "timestamptz"},
			{Name: "a", Distinct: 1_000, Type: "integer"},
			{Name: "b", Distinct: 10_000, Type: "integer"},
			{Name: "x", Distinct: 100_000, Type: "numeric"},
			{Name: "y", Distinct: 100, Type: "integer"},
		},
	}}}
	res, err := Analyze(`SELECT meta->>'tier' AS tier, COUNT(DISTINCT a,b) AS n, SUM(x) FILTER (WHERE y > 0) AS s
		FROM t
		WHERE payload @> '{"k":1}' AND created_at::date >= '2026-01-01'
		GROUP BY ROLLUP(meta->>'tier')
		QUALIFY ROW_NUMBER() OVER (PARTITION BY meta->>'tier' ORDER BY SUM(x) DESC) <= 5
		ORDER BY 2 DESC
		LIMIT 10`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("MVP analytical query must analyze: %v", err)
	}
	if res.Total <= 0 || res.Rows <= 0 {
		t.Fatalf("plan has no cost/rows: %+v", res)
	}
	if res.Projectable {
		t.Fatal("aggregate/expression block must not be projectable")
	}
	if !featureHasPrefix(res.Features, "group_by:") || !featureHasPrefix(res.Features, "non_sargable:") {
		t.Fatalf("analytical features missing: %v", res.Features)
	}
}

func TestAnalyzeDialectAggregatesAndWindows(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "t", Rows: 100_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "name", Distinct: 10_000, Type: "text"},
			{Name: "x", Distinct: 50_000, Type: "numeric"},
			{Name: "y", Distinct: 1_000, Type: "integer"},
			{Name: "g", Distinct: 20, Type: "text"},
		},
	}}}
	cases := []string{
		`SELECT STRING_AGG(name, ',' ORDER BY name) AS s FROM t`,
		`SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY x) AS p FROM t`,
		`SELECT GROUP_CONCAT(name ORDER BY name SEPARATOR ';') AS g FROM t`,
		`SELECT ARRAY_AGG(x ORDER BY y) AS a FROM t`,
		`SELECT JSONB_AGG(x) AS j FROM t`,
		`SELECT APPROX_COUNT_DISTINCT(x) AS n FROM t`,
		`SELECT LIST(x ORDER BY y) AS l FROM t`,
		`SELECT FIRST_VALUE(x) IGNORE NULLS OVER (PARTITION BY g ORDER BY y) AS fv FROM t`,
		`SELECT ROW_NUMBER() OVER (ORDER BY SUM(x) DESC) AS rn FROM t`,
		`SELECT GROUPING(x) AS gx FROM t`,
		`SELECT COLUMNS(*) EXCLUDE (x) FROM t`,
	}
	for _, sql := range cases {
		res, err := Analyze(sql, cat, DefaultOptions())
		if err != nil {
			t.Fatalf("%q must analyze: %v", sql, err)
		}
		if res.Total <= 0 {
			t.Fatalf("%q has no cost: %+v", sql, res)
		}
	}
}

func joinCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{
		{Name: "orders", Rows: 100_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 100_000, Indexed: true},
			{Name: "customer_id", Distinct: 25_000},
		}},
		{Name: "customers", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 50_000, Indexed: true},
			{Name: "country", Distinct: 40},
		}},
	}}
}

func TestAnalyzeCrossJoin(t *testing.T) {
	res, err := Analyze(`SELECT * FROM orders o CROSS JOIN customers c`, joinCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Total <= 0 {
		t.Fatalf("CROSS plan has no cost: %+v", res)
	}
	if res.Root.Op != "CrossJoin" {
		t.Fatalf("CROSS join node label = %q, want CrossJoin", res.Root.Op)
	}
	if len(res.Spec.Joins) != 1 || res.Spec.Joins[0].Kind != "CROSS" || res.Spec.Joins[0].Column != "" {
		t.Fatalf("CROSS spec: %+v", res.Spec.Joins)
	}

	// A selective filter can make the optimizer start from the CROSS side; the
	// single join must still be labelled.
	res, err = Analyze(`SELECT * FROM orders o CROSS JOIN customers c WHERE o.customer_id = 5`, joinCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("filtered CROSS join must analyze: %v", err)
	}
	if res.Root.Op != "CrossJoin" {
		t.Fatalf("filtered CROSS join node label = %q, want CrossJoin", res.Root.Op)
	}
}

func TestAnalyzeFullJoin(t *testing.T) {
	res, err := Analyze(`SELECT * FROM orders o
		FULL OUTER JOIN customers c ON o.customer_id = c.id`, joinCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Total <= 0 {
		t.Fatalf("FULL plan has no cost: %+v", res)
	}
	if res.Root.Op != "FullJoin" {
		t.Fatalf("FULL join node label = %q, want FullJoin", res.Root.Op)
	}
	if len(res.Spec.Joins) != 1 || res.Spec.Joins[0].Kind != "FULL" || res.Spec.Joins[0].Column != "id" {
		t.Fatalf("FULL spec: %+v", res.Spec.Joins)
	}

	res, err = Analyze(`SELECT * FROM orders o FULL JOIN customers c ON o.id > c.id`, joinCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("non-equality FULL join must analyze: %v", err)
	}
	if res.Root.Op != "FullJoin" || res.Total <= 0 {
		t.Fatalf("non-equality FULL plan: op=%q total=%v", res.Root.Op, res.Total)
	}
	if len(res.Spec.Joins) != 1 || res.Spec.Joins[0].Kind != "FULL" || res.Spec.Joins[0].Column != "" {
		t.Fatalf("non-equality FULL spec: %+v", res.Spec.Joins)
	}
}

func TestAnalyzeSetOpPrecedence(t *testing.T) {
	// A UNION (B INTERSECT C): INTERSECT is the right child of UNION.
	res, err := Analyze(`SELECT 1 UNION SELECT 2 INTERSECT SELECT 3`, catalog.Catalog{}, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Root.Op != "UnionDistinct" || len(res.Root.Children) != 2 {
		t.Fatalf("root set op: %+v", res.Root)
	}
	if res.Root.Children[1].Op != "IntersectDistinct" {
		t.Fatalf("INTERSECT must bind to the UNION right operand: %+v", res.Root.Children)
	}

	// (A INTERSECT B) UNION C: INTERSECT stays the left child.
	res, err = Analyze(`SELECT 1 INTERSECT SELECT 2 UNION SELECT 3`, catalog.Catalog{}, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Root.Op != "UnionDistinct" || len(res.Root.Children) != 2 {
		t.Fatalf("root set op: %+v", res.Root)
	}
	if res.Root.Children[0].Op != "IntersectDistinct" {
		t.Fatalf("INTERSECT must stay left of UNION: %+v", res.Root.Children)
	}
}

func TestAnalyzeCorrelatedJoinOnExists(t *testing.T) {
	res, err := Analyze(`SELECT o.id FROM orders o
		JOIN customers c ON o.customer_id = c.id
			AND EXISTS (SELECT 1 FROM orders x WHERE x.customer_id = c.id)`,
		joinCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("correlated JOIN ... ON EXISTS must analyze: %v", err)
	}
	if res.Total <= 0 || len(res.Tables) != 2 {
		t.Fatalf("plan incomplete: total=%v tables=%v", res.Total, res.Tables)
	}
}

func TestAnalyzeOrderByLimitOffsetFeatures(t *testing.T) {
	res, err := Analyze(`SELECT id FROM orders ORDER BY id DESC LIMIT 10 OFFSET 5`, testCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	for _, feature := range []string{"order_by", "limit", "offset"} {
		if !hasFeature(res.Features, feature) {
			t.Fatalf("%q feature missing: %v", feature, res.Features)
		}
	}
	if res.Total <= 0 {
		t.Fatalf("plan has no cost: %+v", res)
	}
}

func subqueryCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{
		{Name: "orders", Rows: 100_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 100_000, Indexed: true, Type: "integer"},
			{Name: "customer_id", Distinct: 25_000, Type: "integer"},
		}},
		{Name: "items", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "order_id", Distinct: 40_000, Type: "integer"},
			{Name: "qty", Distinct: 100, Type: "integer"},
		}},
	}}
}

func TestAnalyzeSemiAndAntiJoinLabels(t *testing.T) {
	cases := []struct {
		name    string
		sql     string
		op      string
		feature string
	}{
		{"in", `SELECT o.id FROM orders o WHERE o.id IN (SELECT i.order_id FROM items i)`, "HashSemiJoin", "semi_join"},
		{"exists", `SELECT o.id FROM orders o WHERE EXISTS (SELECT 1 FROM items i WHERE i.order_id = o.id)`, "HashSemiJoin", "semi_join"},
		{"not in", `SELECT o.id FROM orders o WHERE o.id NOT IN (SELECT i.order_id FROM items i)`, "HashAntiJoin", "anti_join"},
		{"not exists", `SELECT o.id FROM orders o WHERE NOT EXISTS (SELECT 1 FROM items i WHERE i.order_id = o.id)`, "HashAntiJoin", "anti_join"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Analyze(tc.sql, subqueryCatalog(), DefaultOptions())
			if err != nil {
				t.Fatalf("analyze: %v", err)
			}
			if res.Root.Op != tc.op {
				t.Fatalf("root op = %q, want %q (%+v)", res.Root.Op, tc.op, res.Root)
			}
			if !hasFeature(res.Features, tc.feature) {
				t.Fatalf("%q feature missing: %v", tc.feature, res.Features)
			}
			if res.Rows <= 0 || res.Rows >= 100_000 {
				t.Fatalf("semi/anti row estimate did not shrink: %v", res.Rows)
			}
		})
	}
}

func TestAnalyzePushedPredicatesAndSargability(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "orders", Rows: 100_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 100_000, Indexed: true, Type: "integer"},
			{Name: "status", Distinct: 5, Type: "text"},
			{Name: "created_at", Distinct: 365, Type: "date"},
		},
	}}}
	res, err := Analyze(`SELECT id FROM orders WHERE status = 'paid' AND created_at > '2026-01-01'`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	for _, feature := range []string{
		"predicate_pushdown:orders", "sargability:SARGABLE_EQ", "sargability:SARGABLE_RANGE",
	} {
		if !hasFeature(res.Features, feature) {
			t.Fatalf("%q missing: %v", feature, res.Features)
		}
	}

	res, err = Analyze(`SELECT id FROM orders WHERE LOWER(status) = 'paid'`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze non-sargable: %v", err)
	}
	for _, feature := range []string{"predicate_pushdown:orders", "sargability:NON_SARGABLE_FUNC"} {
		if !hasFeature(res.Features, feature) {
			t.Fatalf("%q missing: %v", feature, res.Features)
		}
	}
}

func TestAnalyzeProjectionPruningBytes(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "wide", Rows: 100_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "a", Distinct: 10},
			{Name: "b", Distinct: 10},
			{Name: "c", Distinct: 10},
			{Name: "d", Distinct: 10},
			{Name: "e", Distinct: 10},
			{Name: "f", Distinct: 10},
		},
	}}}
	res, err := Analyze(`SELECT a, b, c FROM wide`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	scan := findScan(res.Root)
	if scan == nil {
		t.Fatalf("no scan node in %+v", res.Root)
	}
	if scan.RowBytes <= 0 || scan.ProjectedBytes <= 0 || scan.ProjectedBytes >= scan.RowBytes {
		t.Fatalf("projection bytes = %d of %d, want strictly narrower", scan.ProjectedBytes, scan.RowBytes)
	}
	if !hasFeature(res.Features, "projection_pruned:wide") {
		t.Fatalf("projection_pruned feature missing: %v", res.Features)
	}
}

func findScan(node cost.Node) *cost.Node {
	switch node.Op {
	case "SeqScan", "IndexScan", "IndexOnlyScan":
		return &node
	}
	for i := range node.Children {
		if found := findScan(node.Children[i]); found != nil {
			return found
		}
	}
	return nil
}

func joinEliminationCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{
		{Name: "orders", Rows: 100_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 100_000, Indexed: true, Type: "integer"},
			{Name: "customer_id", Distinct: 25_000, Type: "integer"},
		}},
		{Name: "customers", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 50_000, Indexed: true, Type: "integer"},
			{Name: "country", Distinct: 40, Type: "text"},
		}, Indexes: []catalog.Index{{Name: "pk_customers", Columns: []string{"id"}, Unique: true}}},
	}}
}

func TestAnalyzeEliminatesUnreferencedLeftJoin(t *testing.T) {
	res, err := Analyze(`SELECT o.id FROM orders o
		LEFT JOIN customers c ON c.id = o.customer_id`, joinEliminationCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if !hasFeature(res.Features, "join_eliminated:c") {
		t.Fatalf("join_eliminated feature missing: %v", res.Features)
	}
	if len(res.Tables) != 1 || res.Tables[0] != "orders" {
		t.Fatalf("eliminated relation still in the plan: %v", res.Tables)
	}
}

func TestAnalyzeKeepsUnreferencedInnerJoin(t *testing.T) {
	res, err := Analyze(`SELECT o.id FROM orders o
		JOIN customers c ON c.id = o.customer_id`, joinEliminationCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if featureHasPrefix(res.Features, "join_eliminated:") {
		t.Fatalf("INNER join must not be eliminated: %v", res.Features)
	}
	if len(res.Tables) != 2 {
		t.Fatalf("INNER join relation missing: %v", res.Tables)
	}
}

func TestAnalyzeKeepsStarLeftJoin(t *testing.T) {
	res, err := Analyze(`SELECT * FROM orders o
		LEFT JOIN customers c ON c.id = o.customer_id`, joinEliminationCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if featureHasPrefix(res.Features, "join_eliminated:") || len(res.Tables) != 2 {
		t.Fatalf("SELECT * projects the joined relation: %v %v", res.Features, res.Tables)
	}
}
