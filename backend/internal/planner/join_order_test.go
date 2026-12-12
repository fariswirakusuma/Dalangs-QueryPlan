package planner

import (
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func indexedCatalog(t *testing.T, tables []catalog.Table, indexes map[string][]catalog.Index) catalog.Catalog {
	t.Helper()
	cat := catalog.Catalog{Tables: tables}
	for name, list := range indexes {
		tbl, ok := cat.Table(name)
		if !ok {
			t.Fatalf("table %q missing from test catalog", name)
		}
		for _, idx := range list {
			tbl = tbl.EnsureIndex(idx)
		}
		cat = cat.WithTable(tbl)
	}
	return cat
}

func containsOp(n cost.Node, op string) bool {
	if n.Op == op {
		return true
	}
	for _, child := range n.Children {
		if containsOp(child, op) {
			return true
		}
	}
	return false
}

func TestAnalyzePicksIndexNestedLoopJoin(t *testing.T) {
	cat := indexedCatalog(t,
		[]catalog.Table{
			{Name: "orders", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000_000, Type: "integer"},
				{Name: "customer_id", Distinct: 25_000, Type: "integer"},
			}},
			{Name: "customers", Rows: 200_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "customer_id", Distinct: 1_000, Type: "integer"},
			}},
		},
		map[string][]catalog.Index{
			"orders":    {{Name: "idx_orders_id", Columns: []string{"id"}}},
			"customers": {{Name: "idx_customers_key", Columns: []string{"customer_id"}}},
		})

	res, err := Analyze(`SELECT * FROM orders o
		JOIN customers c ON o.customer_id = c.customer_id
		WHERE o.id = 5`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if !containsOp(res.Root, "IndexNestedLoopJoin") {
		t.Fatalf("selective outer over an indexed key should index-loop: %+v", res.Root)
	}
}

func TestAnalyzePicksHashJoinForLargeUnindexedJoin(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{
		{Name: "orders", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 1_000_000, Type: "integer"},
			{Name: "customer_id", Distinct: 25_000, Type: "integer"},
		}},
		{Name: "customers", Rows: 200_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "customer_id", Distinct: 1_000, Type: "integer"},
		}},
	}}
	res, err := Analyze(`SELECT * FROM orders o
		JOIN customers c ON o.customer_id = c.customer_id`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Root.Op != "HashJoin" {
		t.Fatalf("large unindexed equi-join should hash, got %s", res.Root.Op)
	}
}

func TestAnalyzePicksMergeJoinWhenBothScansAreOrdered(t *testing.T) {
	// Equality on a 1000-distinct id keeps ~1000 rows, so the index scan still
	// beats the seq scan and both inputs stay ordered on the join key.
	cat := indexedCatalog(t,
		[]catalog.Table{
			{Name: "a", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000, Type: "integer"},
			}},
			{Name: "b", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000, Type: "integer"},
			}},
		},
		map[string][]catalog.Index{
			"a": {{Name: "idx_a_id", Columns: []string{"id"}}},
			"b": {{Name: "idx_b_id", Columns: []string{"id"}}},
		})

	res, err := Analyze(`SELECT * FROM a JOIN b ON a.id = b.id
		WHERE a.id = 5 AND b.id = 5`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Root.Op != "MergeJoin" {
		t.Fatalf("two key-ordered index scans should merge, got %s (cost %.2f)", res.Root.Op, res.Total)
	}
	if len(res.Root.Order) != 1 || res.Root.Order[0] != "id" {
		t.Fatalf("merge join must carry the key order, got %v", res.Root.Order)
	}
}

func TestAnalyzeGroupByReusesIndexOrder(t *testing.T) {
	cat := indexedCatalog(t,
		[]catalog.Table{{
			Name: "orders", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000_000, Type: "integer"},
			},
		}},
		map[string][]catalog.Index{
			"orders": {{Name: "idx_orders_id", Columns: []string{"id"}}},
		})

	res, err := Analyze(`SELECT id, COUNT(*) FROM orders WHERE id = 5 GROUP BY id`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Root.Op != "SortAggregate" {
		t.Fatalf("preordered GROUP BY should stream a sort aggregate, got %s", res.Root.Op)
	}
	if !hasFeature(res.Features, "sort_eliminated") || hasFeature(res.Features, "sort") {
		t.Fatalf("group sort feature set wrong: %v", res.Features)
	}
}

func TestAnalyzeOrderByEliminatesSortWhenIndexOrderSatisfiesIt(t *testing.T) {
	cat := indexedCatalog(t,
		[]catalog.Table{{
			Name: "orders", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000_000, Type: "integer"},
				{Name: "status", Distinct: 10, Type: "text"},
			},
		}},
		map[string][]catalog.Index{
			"orders": {{Name: "idx_orders_id", Columns: []string{"id"}}},
		})

	res, err := Analyze(`SELECT id FROM orders WHERE id = 5 ORDER BY id`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Root.Op != "IndexScan" {
		t.Fatalf("sort should be eliminated over the index order, got %s", res.Root.Op)
	}
	if !hasFeature(res.Features, "sort_eliminated") || hasFeature(res.Features, "sort") {
		t.Fatalf("sort feature set wrong: %v", res.Features)
	}
}

func TestAnalyzeOrderByAddsSortWhenOrderDoesNotMatch(t *testing.T) {
	cat := indexedCatalog(t,
		[]catalog.Table{{
			Name: "orders", Rows: 1_000_000, PageSize: 8192, Columns: []catalog.Column{
				{Name: "id", Distinct: 1_000_000, Type: "integer"},
				{Name: "status", Distinct: 10, Type: "text"},
			},
		}},
		map[string][]catalog.Index{
			"orders": {{Name: "idx_orders_id", Columns: []string{"id"}}},
		})

	plain, err := Analyze(`SELECT id FROM orders WHERE id = 5`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze plain: %v", err)
	}
	ordered, err := Analyze(`SELECT id FROM orders WHERE id = 5 ORDER BY status`, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("analyze ordered: %v", err)
	}
	if ordered.Root.Op != "Sort" {
		t.Fatalf("mismatched ORDER BY should add a Sort, got %s", ordered.Root.Op)
	}
	if ordered.Total <= plain.Total {
		t.Fatalf("the sort must cost more: ordered %.2f, plain %.2f", ordered.Total, plain.Total)
	}
	if !hasFeature(ordered.Features, "sort") {
		t.Fatalf("sort feature missing: %v", ordered.Features)
	}
}
