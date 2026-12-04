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
