package planner

import (
	"fmt"
	"strings"
	"testing"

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
		orderA, nodeA := orderLeftDeep(rels)
		orderB, nodeB := orderLeftDeep(rels)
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
