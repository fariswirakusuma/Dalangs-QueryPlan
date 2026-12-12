package planner

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

// chainCatalog is a -> b -> c, where a is projected and b/c are only equality
// bridges. The query is the shape the multi-DB batch uses.
func chainCatalog() catalog.Catalog {
	col := func(name string, distinct int) catalog.Column {
		return catalog.Column{Name: name, Distinct: distinct}
	}
	return catalog.Catalog{Tables: []catalog.Table{
		{
			Name: "a", Rows: 1_000_000, PageSize: 8192,
			Columns:     []catalog.Column{col("id", 1_000_000), col("k", 500_000)},
			ForeignKeys: []catalog.ForeignKey{{Columns: []string{"k"}, RefTable: "b", RefColumns: []string{"id"}}},
		},
		{
			Name: "b", Rows: 2_000_000, PageSize: 8192,
			Columns:     []catalog.Column{col("id", 2_000_000), col("k", 100_000)},
			Indexes:     []catalog.Index{{Name: "pk_b", Columns: []string{"id"}, Unique: true}},
			ForeignKeys: []catalog.ForeignKey{{Columns: []string{"k"}, RefTable: "c", RefColumns: []string{"id"}}},
		},
		{
			Name: "c", Rows: 3_000_000, PageSize: 8192,
			Columns: []catalog.Column{col("id", 3_000_000), col("k", 100_000)},
			Indexes: []catalog.Index{{Name: "pk_c", Columns: []string{"id"}, Unique: true}},
		},
	}}
}

func TestPassThroughJoinChainIsReportedRedundant(t *testing.T) {
	normal, err := Analyze(`SELECT a.id FROM a JOIN b ON b.id = a.k JOIN c ON c.id = b.k`,
		chainCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("normal analyze: %v", err)
	}
	for _, ref := range []string{"b", "c"} {
		if !hasFeature(normal.Features, "redundant_join:"+ref) {
			t.Fatalf("pass-through %q not flagged: %v", ref, normal.Features)
		}
	}
	if kind, _ := bottleneckOf(normal); kind != BottleneckRedundantJoin {
		t.Fatalf("bottleneck = %q, want %q", kind, BottleneckRedundantJoin)
	}

	rewrite, err := Analyze(`SELECT a.id FROM a JOIN b ON b.id = a.k JOIN c ON c.id = b.k`,
		chainCatalog(), Options{MaxRelations: 32, MaxDepth: 16, Rewrite: true})
	if err != nil {
		t.Fatalf("rewrite analyze: %v", err)
	}
	if rewrite.Total >= normal.Total {
		t.Fatalf("rewrite %.2f is not below normal %.2f", rewrite.Total, normal.Total)
	}
}

func TestUsedJoinIsNotRedundant(t *testing.T) {
	res, err := Analyze(`SELECT a.id, b.k FROM a JOIN b ON b.id = a.k`, chainCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	for _, f := range res.Features {
		if strings.HasPrefix(f, "redundant_join:") {
			t.Fatalf("referenced join flagged: %v", res.Features)
		}
	}
}

func TestColumnarSelectiveLookupIsMissingIndex(t *testing.T) {
	kind, detail := ClassifyBottleneck(Workload{
		Dialect:            cost.DialectDuckDB,
		RowCount:           5_000_000,
		Pages:              100_000,
		FilterTable:        "dw05.main.dw05_t12",
		FilterColumn:       "tenant_id",
		FilterSelectivity:  0.00001,
		HasSelectiveFilter: true,
	})
	if kind != BottleneckMissingIndex {
		t.Fatalf("kind = %q, want %q", kind, BottleneckMissingIndex)
	}
	if !strings.Contains(detail, "row group") || !strings.Contains(detail, "zone-map") {
		t.Fatalf("detail = %q, want a zone-map recommendation", detail)
	}
}

func TestColumnarIndexedLookupNamesTheZoneMap(t *testing.T) {
	kind, detail := ClassifyBottleneck(Workload{
		Dialect:            cost.DialectDuckDB,
		FilterTable:        "dw03.main.dw03_t07",
		FilterColumn:       "id",
		FilterSelectivity:  0.0000001,
		HasSelectiveFilter: true,
		FilterIndexed:      true,
	})
	if kind != BottleneckMissingIndex {
		t.Fatalf("kind = %q, want %q", kind, BottleneckMissingIndex)
	}
	if !strings.Contains(detail, "indexed") || !strings.Contains(detail, "zone-map") {
		t.Fatalf("detail = %q, want the existing-index caveat", detail)
	}
}

func TestColumnarUnfilteredAggregationStaysFullScanOptimal(t *testing.T) {
	kind, _ := ClassifyBottleneck(Workload{
		Dialect:  cost.DialectDuckDB,
		RowCount: 2_000_000,
		Pages:    50_000,
		Features: []string{"group_by:hash"},
	})
	if kind != BottleneckFullScanOptimal {
		t.Fatalf("kind = %q, want %q", kind, BottleneckFullScanOptimal)
	}
}

func TestColumnarAntipatternsWinBeforeFullScan(t *testing.T) {
	cases := []struct {
		name     string
		features []string
		want     string
	}{
		{"non-sargable", []string{"non_sargable:year(created_at)"}, BottleneckNonSargable},
		{"redundant", []string{"redundant_join:b"}, BottleneckRedundantJoin},
		{"correlated", []string{"correlated_subquery"}, BottleneckCorrelatedSubquery},
		{"repeated", []string{"repeated_subquery_scan"}, BottleneckRepeatedSubqueryScan},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, _ := ClassifyBottleneck(Workload{
				Dialect:            cost.DialectDuckDB,
				Features:           tc.features,
				HasSelectiveFilter: true,
				FilterSelectivity:  0.001,
			})
			if kind != tc.want {
				t.Fatalf("kind = %q, want %q", kind, tc.want)
			}
		})
	}
}

func TestSelectivePredicateResolvesThreePartTable(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "dw00.main.dw00_t00", Rows: 5_000_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 5_000_000, Indexed: true},
			{Name: "tenant_id", Distinct: 500_000},
		},
		Indexes: []catalog.Index{{Name: "pk", Columns: []string{"id"}, Unique: true}},
	}}}
	spec := cost.PlanSpec{
		Table: "dw00.main.dw00_t00",
		Predicates: []cost.PredicateSpec{
			{Table: "dw00.main.dw00_t00", Column: "tenant_id", Op: "=", Selectivity: 0.000002, Sargability: cost.SargableEQ},
			{Table: "dw00.main.dw00_t00", Column: "id", Op: "=", Selectivity: 0.2, Sargability: cost.SargableEQ},
		},
	}
	table, column, sel, indexed := SelectivePredicate(spec, cat)
	if table != "dw00.main.dw00_t00" || column != "tenant_id" || sel != 0.000002 || indexed {
		t.Fatalf("got %q.%q sel=%v indexed=%v", table, column, sel, indexed)
	}

	spec.Predicates = []cost.PredicateSpec{
		{Table: "dw00.main.dw00_t00", Column: "id", Op: "=", Selectivity: 0.0000001, Sargability: cost.SargableEQ},
	}
	if _, column, _, indexed := SelectivePredicate(spec, cat); column != "id" || !indexed {
		t.Fatalf("indexed predicate = %q indexed=%v", column, indexed)
	}
}
