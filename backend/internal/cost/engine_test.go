package cost

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func bigTable(name string, rows int, indexed bool) catalog.Table {
	t := catalog.Table{
		Name:     name,
		Rows:     rows,
		PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: rows, Indexed: true},
			{Name: "customer_id", Distinct: rows / 4},
			{Name: "created_at", Distinct: rows / 3},
		},
	}
	if indexed {
		t = t.EnsureIndex(catalog.Index{Name: "idx_" + name + "_customer", Columns: []string{"customer_id"}})
	}
	return t
}

func TestIndexScanWinsOnSelectiveFilter(t *testing.T) {
	tbl := bigTable("orders", 1_000_000, true)
	withIdx := BestScan(tbl, "customer_id", 0.001)
	if withIdx.Op != "IndexScan" {
		t.Fatalf("want IndexScan, got %s (cost %.1f)", withIdx.Op, withIdx.Cost)
	}
	seq := SeqScan(tbl, 0.001)
	if withIdx.Cost >= seq.Cost {
		t.Fatalf("index cost %.1f should beat seq cost %.1f", withIdx.Cost, seq.Cost)
	}
	// a non-indexed column must still fall back to a full scan
	if got := BestScan(tbl, "created_at", 0.001); got.Op != "SeqScan" {
		t.Fatalf("want SeqScan on unindexed column, got %s", got.Op)
	}
}

func TestJoinStrategyFollowsSize(t *testing.T) {
	bigLeft := SeqScan(bigTable("orders", 1_000_000, false), 1)
	bigRight := SeqScan(bigTable("customers", 500_000, false), 1)
	if got := Join(bigLeft, bigRight, 0.1); got.Op != "HashJoin" {
		t.Fatalf("large/large should hash join, got %s", got.Op)
	}

	smallLeft := SeqScan(bigTable("lookup", 10, false), 1)
	smallRight := SeqScan(bigTable("codes", 8, false), 1)
	if got := Join(smallLeft, smallRight, 0.1); got.Op != "NestedLoop" {
		t.Fatalf("tiny/tiny should nested loop, got %s", got.Op)
	}
}

func TestProjectRecommendsIndexAndExportsDDL(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{bigTable("orders", 1_000_000, false)}}
	q := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}

	before, err := Compute(cat, q)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if before.Root.Op != "SeqScan" {
		t.Fatalf("want SeqScan before, got %s", before.Root.Op)
	}

	res, err := Project(cat, q, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if res.After.Root.Op != "IndexScan" {
		t.Fatalf("want IndexScan after, got %s", res.After.Root.Op)
	}
	if res.DeltaPercent <= 0 || res.DeltaPercent > 100 {
		t.Fatalf("delta out of range: %.2f", res.DeltaPercent)
	}
	if len(res.Recommended) != 1 || !strings.Contains(res.ExportSQL, `CREATE INDEX "idx_orders_customer_id"`) {
		t.Fatalf("bad export: %q", res.ExportSQL)
	}
}

func TestComputeIsDeterministic(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{bigTable("orders", 250_000, true)}}
	q := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.02, Joins: []JoinSpec{{Table: "orders", Selectivity: 0.5}}}
	first, err := Compute(cat, q)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	for i := 0; i < 20; i++ {
		next, _ := Compute(cat, q)
		if next.Total != first.Total || next.Root.Op != first.Root.Op {
			t.Fatalf("plan drifted on run %d", i)
		}
	}
}

func TestComputeUnknownTable(t *testing.T) {
	if _, err := Compute(catalog.Catalog{}, PlanSpec{Table: "missing"}); err == nil {
		t.Fatal("want error for unknown table")
	}
}

func TestIndexDDL(t *testing.T) {
	tbl := catalog.Table{Name: "orders"}
	if got := IndexDDL(tbl, catalog.Index{Name: "idx_a", Columns: []string{"a", "b"}}); got != `CREATE INDEX "idx_a" ON "orders" ("a", "b");` {
		t.Fatalf("unexpected DDL: %s", got)
	}
}

func TestJoinOutputFollowsJoinSelectivity(t *testing.T) {
	left := SeqScan(bigTable("orders", 1_000_000, false), 0.01)
	right := SeqScan(bigTable("customers", 500_000, false), 0.01)

	wide := Join(left, right, 0.5)
	narrow := Join(left, right, 0.001)
	if wide.Rows <= narrow.Rows {
		t.Fatalf("join selectivity ignored: wide=%0.f narrow=%0.f", wide.Rows, narrow.Rows)
	}
	if wide.Op != narrow.Op {
		t.Fatalf("cost should not depend on selectivity, only rows: %s vs %s", wide.Op, narrow.Op)
	}
}

func TestSuggestIndexesCoversFilterAndJoinKey(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{
		bigTable("orders", 1_000_000, false),
		bigTable("customers", 500_000, false),
	}}
	q := PlanSpec{Table: "orders", FilterColumn: "customer_id", Joins: []JoinSpec{{Table: "customers", Column: "created_at"}}}

	suggestions := SuggestIndexes(cat, q)
	if len(suggestions) != 2 {
		t.Fatalf("want filter and join-key suggestions, got %+v", suggestions)
	}
	byTable := map[string]string{}
	for _, idx := range suggestions {
		if len(idx.Columns) != 1 {
			t.Fatalf("composite index suggested, keep it single-column: %+v", idx)
		}
		byTable[idx.Table] = idx.Columns[0]
	}
	if byTable["orders"] != "customer_id" || byTable["customers"] != "created_at" {
		t.Fatalf("suggestions attributed to the wrong tables: %+v", byTable)
	}
}

func TestProjectAppliesJoinKeyIndexToItsOwnTable(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{
		bigTable("orders", 1_000_000, false),
		bigTable("customers", 500_000, false),
	}}
	q := PlanSpec{
		Table: "orders", FilterColumn: "customer_id", Selectivity: 0.4,
		Joins: []JoinSpec{{Table: "customers", Column: "created_at", Selectivity: 0.001}},
	}
	res, err := Project(cat, q, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Recommended) != 1 {
		t.Fatalf("want exactly one winning index, got %+v", res.Recommended)
	}
	winner := res.Recommended[0]
	if winner.Table != "customers" {
		t.Fatalf("join-key index should win here, got %+v", winner)
	}
	if !strings.Contains(res.ExportSQL, `ON "customers" ("created_at")`) {
		t.Fatalf("DDL must name the join table: %q", res.ExportSQL)
	}
}

func TestIndexNameIsValidForQualifiedTable(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{bigTable("db.public.orders", 1_000_000, false)}}
	spec := PlanSpec{Table: "db.public.orders", FilterColumn: "id", Selectivity: 0.001}
	out, err := Project(cat, spec, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(out.Recommended) == 0 {
		t.Fatal("no recommendation")
	}
	if strings.Contains(out.Recommended[0].Name, ".") {
		t.Fatalf("index name is not a valid identifier: %q", out.Recommended[0].Name)
	}
	if !strings.Contains(out.ExportSQL, `CREATE INDEX "idx_db_public_orders_`) ||
		!strings.Contains(out.ExportSQL, `ON "db"."public"."orders" ("id")`) {
		t.Fatalf("unexpected DDL: %s", out.ExportSQL)
	}
}

func TestProjectDropsNonImprovingCandidates(t *testing.T) {
	// Selectivity 1 keeps every row, so the scan already satisfies the filter
	// and an index can only add B-tree descent on top of it.
	cat := catalog.Catalog{Tables: []catalog.Table{bigTable("orders", 1_000_000, false)}}
	q := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 1}

	res, err := Project(cat, q, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Candidates) != 0 {
		t.Fatalf("non-improving candidates must not exist: %+v", res.Candidates)
	}
	if len(res.Recommended) != 0 {
		t.Fatalf("nothing helps, want no recommendation: %+v", res.Recommended)
	}
	if res.DeltaPercent != 0 {
		t.Fatalf("want delta 0, got %.2f", res.DeltaPercent)
	}
	if res.ExportSQL != "" {
		t.Fatalf("want empty export, got %q", res.ExportSQL)
	}
}

func TestAcceptedCandidatesRejectsWeakAndWriteHeavy(t *testing.T) {
	cs := []Candidate{
		{CostReductionPct: 3, WriteOverheadPct: 7.5},  // too little read gain
		{CostReductionPct: 40, WriteOverheadPct: 20},  // too much write maintenance
		{CostReductionPct: 12, WriteOverheadPct: 9.5}, // accepted
	}
	count, bestReduction, bestWrite := AcceptedCandidates(cs)
	if count != 1 || bestReduction != 12 || bestWrite != 9.5 {
		t.Fatalf("accepted = (%d, %.2f, %.2f), want (1, 12, 9.5)", count, bestReduction, bestWrite)
	}
}

func TestProjectCandidatesAllImproveAndExportOnlyThem(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{bigTable("orders", 1_000_000, false)}}
	q := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}

	res, err := Project(cat, q, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Candidates) == 0 {
		t.Fatal("index helps here, want candidates")
	}
	improving := map[string]bool{}
	for _, c := range res.Candidates {
		if c.CostReductionPct <= 0 {
			t.Fatalf("candidate does not lower cost: %+v", c)
		}
		improving[c.DDL] = true
	}
	if len(res.Recommended) == 0 {
		t.Fatal("want a recommendation")
	}
	for _, line := range strings.Split(strings.TrimSpace(res.ExportSQL), "\n") {
		if line != "" && !improving[line] {
			t.Fatalf("export carries a non-improving statement: %q", line)
		}
	}
}

func TestCandidatesVanishOnceWinnerExists(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{bigTable("orders", 1_000_000, false)}}
	q := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}

	first, err := Project(cat, q, nil)
	if err != nil || len(first.Recommended) == 0 {
		t.Fatalf("setup: want a winning index, got %+v (err %v)", first.Recommended, err)
	}
	tbl, ok := cat.Table("orders")
	if !ok {
		t.Fatal("orders missing")
	}
	withIdx := cat.WithTable(tbl.EnsureIndex(first.Recommended[0]))

	res, err := Project(withIdx, q, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Candidates) != 0 {
		t.Fatalf("already-indexed column must not be re-offered: %+v", res.Candidates)
	}
	if res.DeltaPercent != 0 {
		t.Fatalf("want delta 0 once the index exists, got %.2f", res.DeltaPercent)
	}
}

func TestColumnarPagesScaleWithReferencedWidth(t *testing.T) {
	tbl := bigTable("events", 1_000_000, false)
	full := SeqScan(tbl, 1)
	narrow := SeqScanColumns(tbl, 1, 1)
	if narrow.Pages >= full.Pages {
		t.Fatalf("one projected column of %d should read fewer pages: full=%.0f narrow=%.0f",
			len(tbl.Columns), full.Pages, narrow.Pages)
	}
	if full.Pages != ColumnarPages(tbl, len(tbl.Columns)) {
		t.Fatal("referencing every column must keep the full page count")
	}
	if got := ColumnarPages(tbl, 0); got != full.Pages {
		t.Fatalf("unknown width must not reduce pages, got %.0f", got)
	}
}

func TestDuckDBHashJoinSpillsAboveVectorBudget(t *testing.T) {
	large := Node{Op: "SeqScan", Rows: 2_000_000, Cost: 1000}
	small := Node{Op: "SeqScan", Rows: 1_000, Cost: 10}

	plain := Join(large, large, 0.1)
	spilled := JoinDialect(large, large, 0.1, DialectDuckDB)
	if spilled.Op != "HashJoin" {
		t.Fatalf("large/large should hash join, got %s", spilled.Op)
	}
	if spilled.Cost <= plain.Cost {
		t.Fatalf("spill penalty missing: duckdb=%.2f plain=%.2f", spilled.Cost, plain.Cost)
	}

	base := Join(small, small, 0.1)
	under := JoinDialect(small, small, 0.1, DialectDuckDB)
	if under.Cost != base.Cost {
		t.Fatalf("a build side under the budget must not spill: %.2f vs %.2f", under.Cost, base.Cost)
	}
}
