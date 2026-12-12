package cost

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func synthTable(name string) catalog.Table {
	return catalog.Table{
		Name:     name,
		Rows:     1_000_000,
		PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "tenant_id", Distinct: 500_000},
			{Name: "status", Distinct: 20},
			{Name: "created_at", Distinct: 400_000},
			{Name: "payload", Distinct: 1_000},
			{Name: "user_id", Distinct: 100_000},
		},
	}
}

func findPlan(plans []candidatePlan, kind string) (candidatePlan, bool) {
	for _, plan := range plans {
		if plan.kind == kind {
			return plan, true
		}
	}
	return candidatePlan{}, false
}

func findCandidate(cands []Candidate, match func(Candidate) bool) (Candidate, bool) {
	for _, c := range cands {
		if match(c) {
			return c, true
		}
	}
	return Candidate{}, false
}

func TestCompositeKeyOrderEqualityThenRange(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{synthTable("events")}}
	spec := PlanSpec{
		Table: "events",
		Predicates: []PredicateSpec{
			{Table: "events", Column: "status", Op: "=", Selectivity: 0.05, Sargability: SargableEQ},
			{Table: "events", Column: "tenant_id", Op: "=", Selectivity: 0.001, Sargability: SargableEQ},
			{Table: "events", Column: "created_at", Op: ">=", Selectivity: 0.3, Sargability: SargableRange},
		},
		OrderBy: []OrderSpec{{Table: "events", Column: "payload"}},
	}
	plans := candidateIndexesFor(cat, spec, DialectPostgres)
	composite, ok := findPlan(plans, "composite")
	if !ok {
		t.Fatalf("no composite candidate: %+v", plans)
	}
	want := []string{"tenant_id", "status", "created_at"}
	if !equalFoldList(composite.idx.Columns, want) {
		t.Fatalf("key order = %v, want %v (equality cardinality desc, then one range; ORDER BY is dropped)",
			composite.idx.Columns, want)
	}
}

func TestCompositeKeyOrderAppendsSortWhenNoRange(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{synthTable("events")}}
	spec := PlanSpec{
		Table: "events",
		Predicates: []PredicateSpec{
			{Table: "events", Column: "status", Op: "=", Selectivity: 0.05, Sargability: SargableEQ},
			{Table: "events", Column: "tenant_id", Op: "=", Selectivity: 0.001, Sargability: SargableEQ},
		},
		OrderBy: []OrderSpec{{Table: "events", Column: "payload"}},
	}
	plans := candidateIndexesFor(cat, spec, DialectPostgres)
	composite, ok := findPlan(plans, "composite")
	if !ok {
		t.Fatalf("no composite candidate: %+v", plans)
	}
	want := []string{"tenant_id", "status", "payload"}
	if !equalFoldList(composite.idx.Columns, want) {
		t.Fatalf("key order = %v, want %v (sort column kept when no range breaks the prefix)",
			composite.idx.Columns, want)
	}
}

func TestCoveringCompositeUsesIncludeAndBeatsHeapFetch(t *testing.T) {
	tbl := synthTable("events")
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}
	spec := PlanSpec{
		Table: "events",
		Predicates: []PredicateSpec{
			{Table: "events", Column: "tenant_id", Op: "=", Selectivity: 0.001, Sargability: SargableEQ},
			{Table: "events", Column: "status", Op: "=", Selectivity: 0.01, Sargability: SargableEQ},
		},
		Projection: []ProjectionSpec{{Table: "events", Columns: []string{"tenant_id", "payload"}}},
	}
	before, err := ComputeProfile(cat, spec, DialectPostgres)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	cands := buildCandidatesFor(cat, spec, before, DialectPostgres)
	covering, ok := findCandidate(cands, func(c Candidate) bool { return c.Kind == "covering" })
	if !ok {
		t.Fatalf("no covering candidate: %+v", cands)
	}
	if !strings.Contains(covering.DDL, `INCLUDE ("payload")`) {
		t.Fatalf("covering DDL must carry the projection via INCLUDE: %q", covering.DDL)
	}
	if !strings.Contains(covering.DDL, `("tenant_id", "status")`) {
		t.Fatalf("composite key missing from DDL: %q", covering.DDL)
	}
	single, ok := findCandidate(cands, func(c Candidate) bool {
		return c.Kind == "single" && len(c.Index.Columns) == 1 && strings.EqualFold(c.Index.Columns[0], "tenant_id")
	})
	if !ok {
		t.Fatalf("single-column comparison candidate missing: %+v", cands)
	}
	if covering.ProjectedCost >= single.ProjectedCost {
		t.Fatalf("index-only covering must beat IndexScan+heap: covering=%.2f single=%.2f",
			covering.ProjectedCost, single.ProjectedCost)
	}
}

func TestPartialIndexDDLSizeAndWritePenalty(t *testing.T) {
	tbl := synthTable("events")
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}
	spec := PlanSpec{
		Table: "events",
		Predicates: []PredicateSpec{
			{Table: "events", Column: "status", Op: "=", Value: "'warning'", Selectivity: 0.02, Sargability: SargableEQ},
			{Table: "events", Column: "user_id", Op: "=", Selectivity: 0.001, Sargability: SargableEQ},
		},
	}
	before, err := ComputeProfile(cat, spec, DialectPostgres)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	cands := buildCandidatesFor(cat, spec, before, DialectPostgres)
	partial, ok := findCandidate(cands, func(c Candidate) bool { return c.Kind == "partial" })
	if !ok {
		t.Fatalf("no partial candidate: %+v", cands)
	}
	want := `CREATE INDEX "idx_events_user_id_partial_status" ON "events" ("user_id") WHERE "status" = 'warning';`
	if partial.DDL != want {
		t.Fatalf("partial DDL = %q, want %q", partial.DDL, want)
	}
	if partial.Index.Where != "status = 'warning'" {
		t.Fatalf("partial where = %q", partial.Index.Where)
	}
	full, ok := findCandidate(cands, func(c Candidate) bool {
		return c.Kind == "single" && len(c.Index.Columns) == 1 && strings.EqualFold(c.Index.Columns[0], "user_id")
	})
	if !ok {
		t.Fatalf("full index comparison missing: %+v", cands)
	}
	if partial.EstimatedSizeKb >= full.EstimatedSizeKb {
		t.Fatalf("partial size %.1f must be below full size %.1f", partial.EstimatedSizeKb, full.EstimatedSizeKb)
	}
	if partial.WriteOverheadPct >= full.WriteOverheadPct {
		t.Fatalf("partial write %.1f must be below full write %.1f", partial.WriteOverheadPct, full.WriteOverheadPct)
	}
}

func TestExpressionIndexDDL(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{synthTable("users")}}
	spec := PlanSpec{
		Table: "users",
		Predicates: []PredicateSpec{
			{Table: "users", Column: "user_id", Op: "=", Expr: "LOWER(user_id)", Selectivity: 0.001, Sargability: NonSargableFunc},
		},
	}
	before, err := ComputeProfile(cat, spec, DialectPostgres)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	cands := buildCandidatesFor(cat, spec, before, DialectPostgres)
	expr, ok := findCandidate(cands, func(c Candidate) bool { return c.Kind == "expression" })
	if !ok {
		t.Fatalf("no expression candidate: %+v", cands)
	}
	want := `CREATE INDEX "idx_users_LOWER_user_id" ON "users" ((LOWER("user_id")));`
	if expr.DDL != want {
		t.Fatalf("expression DDL = %q, want %q", expr.DDL, want)
	}
	if !expr.Index.Expression || len(expr.Index.Columns) != 1 || expr.Index.Columns[0] != "LOWER(user_id)" {
		t.Fatalf("expression index metadata lost: %+v", expr.Index)
	}
	if !strings.Contains(expr.Note, "expression index") {
		t.Fatalf("candidate must be distinguishable as an expression index: %q", expr.Note)
	}
}

func TestRedundantIndexWarningAndDropDDL(t *testing.T) {
	tbl := synthTable("events")
	tbl = tbl.EnsureIndex(catalog.Index{Name: "idx_events_tenant", Columns: []string{"tenant_id"}})
	tbl = tbl.EnsureIndex(catalog.Index{Name: "idx_events_tenant_created", Columns: []string{"tenant_id", "created_at"}})
	tbl = tbl.EnsureIndex(catalog.Index{Name: "idx_events_status", Columns: []string{"status"}})
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}

	res, err := ProjectProfile(cat, PlanSpec{Table: "events"}, nil, DialectPostgres)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	warning, ok := findWarning(res.Warnings, "REDUNDANT_INDEX")
	if !ok {
		t.Fatalf("no redundant-index warning: %+v", res.Warnings)
	}
	if warning.DDL != "DROP INDEX idx_events_tenant;" {
		t.Fatalf("drop DDL = %q", warning.DDL)
	}
	if !strings.Contains(warning.Message, "idx_events_tenant_created") {
		t.Fatalf("warning must name the covering index: %q", warning.Message)
	}
	for _, w := range res.Warnings {
		if string(w.DDL) == "DROP INDEX idx_events_tenant_created;" || string(w.DDL) == "DROP INDEX idx_events_status;" {
			t.Fatalf("non-redundant index was dropped: %+v", w)
		}
	}
}

func findWarning(warnings []Warning, kind string) (Warning, bool) {
	for _, w := range warnings {
		if w.Kind == kind {
			return w, true
		}
	}
	return Warning{}, false
}

func TestProjectionPrunesDuckDBPages(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{synthTable("events")}}
	full, err := ComputeProfile(cat, PlanSpec{Table: "events"}, DialectDuckDB)
	if err != nil {
		t.Fatalf("full: %v", err)
	}
	narrow, err := ComputeProfile(cat, PlanSpec{
		Table:      "events",
		Projection: []ProjectionSpec{{Table: "events", Columns: []string{"payload"}}},
	}, DialectDuckDB)
	if err != nil {
		t.Fatalf("narrow: %v", err)
	}
	if narrow.Root.Pages >= full.Root.Pages {
		t.Fatalf("one projected column of %d must read fewer pages: full=%.0f narrow=%.0f",
			len(cat.Tables[0].Columns), full.Root.Pages, narrow.Root.Pages)
	}
	if full.Root.Pages != ColumnarPages(cat.Tables[0], columnarWidth(cat.Tables[0])) {
		t.Fatal("no projection must keep the conservative default width")
	}
}

func TestSelectivityCutoffRecordsFullScanReason(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{synthTable("events")}}
	res, err := ProjectProfile(cat, PlanSpec{
		Table: "events", FilterColumn: "status", Selectivity: 0.4,
	}, nil, DialectPostgres)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Candidates) != 0 {
		t.Fatalf("a 0.4 selectivity must not recommend an index: %+v", res.Candidates)
	}
	warning, ok := findWarning(res.Warnings, "FULL_SCAN_OPTIMAL")
	if !ok {
		t.Fatalf("cutoff reason not recorded: %+v", res.Warnings)
	}
	if !strings.Contains(warning.Message, "0.4") || !strings.Contains(warning.Message, "writes") {
		t.Fatalf("cutoff message is not explanatory: %q", warning.Message)
	}
}

func TestIndexJSONCarriesPartialAndExpressionShape(t *testing.T) {
	partial := catalog.Index{
		Name: "idx_events_user_partial", Columns: []string{"user_id"}, Where: "status = 'warning'",
	}
	b, err := json.Marshal(partial)
	if err != nil {
		t.Fatalf("marshal partial: %v", err)
	}
	if !strings.Contains(string(b), `"where":"status = 'warning'"`) {
		t.Fatalf("partial WHERE lost from JSON: %s", b)
	}
	expression := catalog.Index{
		Name: "idx_users_lower_email", Columns: []string{"LOWER(email)"}, Expression: true,
	}
	b, err = json.Marshal(expression)
	if err != nil {
		t.Fatalf("marshal expression: %v", err)
	}
	if !strings.Contains(string(b), `"expression":true`) {
		t.Fatalf("expression flag lost from JSON: %s", b)
	}
}

func TestPlanSpecJSONRoundTripsAndStaysCompact(t *testing.T) {
	spec := PlanSpec{
		Table: "events", FilterColumn: "tenant_id", Selectivity: 0.001,
		Predicates: []PredicateSpec{
			{Table: "events", Column: "tenant_id", Op: "=", Selectivity: 0.001, Sargability: SargableEQ},
		},
		OrderBy:    []OrderSpec{{Table: "events", Column: "created_at", Desc: true}},
		GroupBy:    []OrderSpec{{Table: "events", Column: "status"}},
		Projection: []ProjectionSpec{{Table: "events", Columns: []string{"tenant_id", "payload"}}},
	}
	b, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, field := range []string{`"predicates"`, `"orderBy"`, `"groupBy"`, `"projection"`} {
		if !strings.Contains(string(b), field) {
			t.Fatalf("missing %s in %s", field, b)
		}
	}
	var back PlanSpec
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Predicates) != 1 || back.Predicates[0].Sargability != SargableEQ {
		t.Fatalf("predicate round trip lost: %+v", back.Predicates)
	}
	if len(back.OrderBy) != 1 || !back.OrderBy[0].Desc {
		t.Fatalf("order round trip lost: %+v", back.OrderBy)
	}
	if len(back.Projection) != 1 || len(back.Projection[0].Columns) != 2 {
		t.Fatalf("projection round trip lost: %+v", back.Projection)
	}
	if len(b) > 512 {
		t.Fatalf("PlanSpec JSON is not compact: %d bytes", len(b))
	}
}
