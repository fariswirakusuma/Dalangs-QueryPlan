package planner

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

// rewriteCatalog is the shared shape for the antipattern tests: an indexed
// orders table, a small customers table, and an items table with a plain
// (unindexed) order_id.
func rewriteCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{
		{Name: "orders", Rows: 100_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 100_000, Indexed: true, Type: "integer"},
			{Name: "customer_id", Distinct: 25_000, Type: "integer"},
			{Name: "status", Distinct: 5, Type: "text"},
			{Name: "order_date", Distinct: 400, Type: "date"},
		}, Indexes: []catalog.Index{{Name: "pk_orders", Columns: []string{"id"}, Unique: true}},
			ForeignKeys: []catalog.ForeignKey{{Columns: []string{"customer_id"}, RefTable: "customers", RefColumns: []string{"id"}}}},
		{Name: "customers", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 50_000, Indexed: true, Type: "integer"},
			{Name: "country", Distinct: 40, Type: "text"},
		}, Indexes: []catalog.Index{{Name: "pk_customers", Columns: []string{"id"}, Unique: true}}},
		{Name: "items", Rows: 50_000, PageSize: 8192, Columns: []catalog.Column{
			{Name: "id", Distinct: 50_000, Indexed: true, Type: "integer"},
			{Name: "order_id", Distinct: 40_000, Type: "integer"},
			{Name: "n", Distinct: 1_000, Type: "integer"},
		}},
	}}
}

func analyzeBoth(t *testing.T, sql string) (Result, Result) {
	t.Helper()
	cat := rewriteCatalog()
	normal, err := Analyze(sql, cat, DefaultOptions())
	if err != nil {
		t.Fatalf("normal analyze: %v", err)
	}
	rewrite, err := Analyze(sql, cat, Options{MaxRelations: 32, MaxDepth: 16, Rewrite: true})
	if err != nil {
		t.Fatalf("rewrite analyze: %v", err)
	}
	return normal, rewrite
}

func bottleneckOf(res Result) (string, string) {
	return ClassifyBottleneck(Workload{
		Dialect:        res.Dialect.Name,
		Features:       res.Features,
		RowCount:       int(res.Rows),
		CandidateCount: 0,
	})
}

func TestRewriteCorrelatedScalarSubquery(t *testing.T) {
	for name, sql := range map[string]string{
		"scalar select": `SELECT o.id, (SELECT COUNT(*) FROM items i WHERE i.order_id = o.id) AS n FROM orders o`,
		"in select":     `SELECT o.id FROM orders o WHERE o.id IN (SELECT i.order_id FROM items i WHERE i.order_id = o.id)`,
	} {
		t.Run(name, func(t *testing.T) {
			normal, rewrite := analyzeBoth(t, sql)
			if !HasRewrite(normal.Features) {
				t.Fatalf("HasRewrite false for %v", normal.Features)
			}
			if !hasFeature(normal.Features, "correlated_subquery") {
				t.Fatalf("correlated_subquery missing: %v", normal.Features)
			}
			if kind, _ := bottleneckOf(normal); kind != BottleneckCorrelatedSubquery {
				t.Fatalf("bottleneck = %q, want %q", kind, BottleneckCorrelatedSubquery)
			}
			t.Logf("normal=%.2f rewrite=%.2f", normal.Total, rewrite.Total)
			if !(rewrite.Total < normal.Total) {
				t.Fatalf("rewrite total %.2f is not below normal %.2f", rewrite.Total, normal.Total)
			}
		})
	}
}

func TestAnalyzeUncorrelatedInGetsDecorrelationAdvice(t *testing.T) {
	normal, rewrite := analyzeBoth(t, `SELECT o.id FROM orders o WHERE o.id IN (SELECT i.order_id FROM items i)`)
	if !hasFeature(normal.Features, "subquery:in") {
		t.Fatalf("subquery:in missing: %v", normal.Features)
	}
	if kind, detail := bottleneckOf(normal); kind != BottleneckCorrelatedSubquery || !strings.Contains(detail, "HashSemiJoin") {
		t.Fatalf("uncorrelated IN classified as %q (%q)", kind, detail)
	}
	if !(rewrite.Total < normal.Total) {
		t.Fatalf("uncorrelated IN rewrite total %.2f is not below normal %.2f", rewrite.Total, normal.Total)
	}
}

func TestRewriteUnusedJoinWithForeignKey(t *testing.T) {
	normal, rewrite := analyzeBoth(t, `SELECT o.id FROM orders o JOIN customers c ON c.id = o.customer_id`)
	want := "redundant_join:c"
	if !hasFeature(normal.Features, want) {
		t.Fatalf("%q missing: %v", want, normal.Features)
	}
	if len(normal.Tables) != 2 || len(rewrite.Tables) != 1 {
		t.Fatalf("normal/rewrite tables = %v/%v", normal.Tables, rewrite.Tables)
	}
	kind, detail := bottleneckOf(normal)
	if kind != BottleneckRedundantJoin || !strings.Contains(detail, "c") {
		t.Fatalf("bottleneck = %q (%q), want REDUNDANT_JOIN naming c", kind, detail)
	}
	if !(rewrite.Total < normal.Total) {
		t.Fatalf("rewrite total %.2f is not below normal %.2f", rewrite.Total, normal.Total)
	}
}

func TestUnusedJoinWithoutForeignKeyIsNotPruned(t *testing.T) {
	sql := `SELECT o.id FROM orders o JOIN customers c ON c.country = o.status`
	normal, rewrite := analyzeBoth(t, sql)
	if !hasFeature(normal.Features, "redundant_join:c") {
		t.Fatalf("redundant join not reported: %v", normal.Features)
	}
	if len(normal.Tables) != 2 || len(rewrite.Tables) != 2 {
		t.Fatalf("normal/rewrite tables = %v/%v; an unproven INNER join must stay",
			normal.Tables, rewrite.Tables)
	}
	if rewrite.Total != normal.Total {
		t.Fatalf("unproven join changed the cost: normal=%.2f rewrite=%.2f",
			normal.Total, rewrite.Total)
	}
}

// A column used only inside an aggregate expression still references its table:
// SUM(f.n * c.id) must keep the customers join out of REDUNDANT_JOIN.
func TestAggregateExpressionKeepsJoinedTable(t *testing.T) {
	res, err := Analyze(`SELECT SUM(f.n * c.id) FROM items f JOIN customers c ON c.id = f.order_id`,
		rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	for _, f := range res.Features {
		if strings.HasPrefix(f, "redundant_join:") {
			t.Fatalf("joined table used by the aggregate was flagged: %v", res.Features)
		}
	}
}

func TestRewriteRepeatedSubqueryScan(t *testing.T) {
	sql := `WITH v AS (SELECT id, n FROM items) SELECT id FROM v WHERE n > (SELECT AVG(n) FROM v)`
	normal, rewrite := analyzeBoth(t, sql)
	if !hasFeature(normal.Features, "repeated_subquery_scan") {
		t.Fatalf("repeated_subquery_scan missing: %v", normal.Features)
	}
	if kind, _ := bottleneckOf(normal); kind != BottleneckRepeatedSubqueryScan {
		t.Fatalf("bottleneck = %q, want %q", kind, BottleneckRepeatedSubqueryScan)
	}
	t.Logf("normal=%.2f rewrite=%.2f", normal.Total, rewrite.Total)
	if !(rewrite.Total < normal.Total) {
		t.Fatalf("rewrite total %.2f is not below normal %.2f", rewrite.Total, normal.Total)
	}
}

// TestClassifyBottleneckNeverNoneForAntipatterns locks the four feature sets out
// of the "already optimal" fallbacks.
func TestClassifyBottleneckNeverNoneForAntipatterns(t *testing.T) {
	cases := []struct {
		name string
		w    Workload
		want string
	}{
		{"correlated", Workload{Dialect: "postgres", Features: []string{"correlated_subquery"}, RowCount: 1_000, UsesIndex: true}, BottleneckCorrelatedSubquery},
		{"correlated exists", Workload{Dialect: "postgres", Features: []string{"correlated_exists"}, RowCount: 1_000, UsesIndex: true}, BottleneckCorrelatedSubquery},
		{"redundant join", Workload{Dialect: "postgres", Features: []string{"redundant_join:c"}, RowCount: 1_000, UsesIndex: true}, BottleneckRedundantJoin},
		{"repeated scan", Workload{Dialect: "postgres", Features: []string{"repeated_subquery_scan"}, RowCount: 1_000, UsesIndex: true}, BottleneckRepeatedSubqueryScan},
		{"unguarded upsert", Workload{Dialect: "postgres", Table: "orders", Features: []string{"unguarded_upsert"}, WriteRatePerSec: 0}, BottleneckUnguardedUpsert},
		{"uncorrelated in", Workload{Dialect: "postgres", Features: []string{"subquery:in"}, RowCount: 1_000}, BottleneckCorrelatedSubquery},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, detail := ClassifyBottleneck(tc.w)
			if kind == BottleneckNone || kind != tc.want {
				t.Fatalf("kind = %q (%q), want %q", kind, detail, tc.want)
			}
		})
	}
}

func TestClassifyBottleneckNoOverReporting(t *testing.T) {
	res, err := Analyze(`SELECT id FROM orders WHERE id = 42`, rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	kind, _ := ClassifyBottleneck(Workload{
		Dialect:   res.Dialect.Name,
		Features:  res.Features,
		RowCount:  100_000,
		UsesIndex: cost.UsesIndexScan(res.Root),
	})
	if kind != BottleneckNone {
		t.Fatalf("an index-friendly predicate classified as %q (%v)", kind, res.Features)
	}
}

func TestClassifyWriteUnguardedUpsert(t *testing.T) {
	cat := rewriteCatalog()
	unguarded := `INSERT INTO orders (id, status) VALUES (1, 'x') ON CONFLICT (id) DO UPDATE SET status = EXCLUDED.status`
	kind, detail := ClassifyWrite(unguarded, "insert", cat)
	if kind != BottleneckUnguardedUpsert || !strings.Contains(detail, "orders") {
		t.Fatalf("unguarded upsert = %q (%q)", kind, detail)
	}
	guarded := unguarded + ` WHERE orders.status IS DISTINCT FROM EXCLUDED.status`
	if kind, _ := ClassifyWrite(guarded, "insert", cat); kind == BottleneckUnguardedUpsert {
		t.Fatalf("guarded upsert still reported as %q", kind)
	}
}

func TestClassifyWriteUpdateInSubquery(t *testing.T) {
	cat := rewriteCatalog()
	unindexed := `UPDATE orders SET status = 'x' WHERE id IN (SELECT id FROM unknown_items)`
	if kind, detail := ClassifyWrite(unindexed, "update", cat); kind != BottleneckMissingIndex || !strings.Contains(detail, "unknown_items") {
		t.Fatalf("unknown inner table = %q (%q)", kind, detail)
	}
	indexed := `UPDATE orders SET status = 'x' WHERE id IN (SELECT id FROM items)`
	if kind, _ := ClassifyWrite(indexed, "update", cat); kind != BottleneckCorrelatedSubquery {
		t.Fatalf("indexed inner table = %q, want %q", kind, BottleneckCorrelatedSubquery)
	}
	plain := `UPDATE orders SET status = 'x' WHERE id = 7`
	if kind, _ := ClassifyWrite(plain, "update", cat); kind != "" {
		t.Fatalf("plain update classified as %q", kind)
	}
}
