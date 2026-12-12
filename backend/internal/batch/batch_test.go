package batch

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/planner"
)

func table(name string, rows int, cols ...catalog.Column) catalog.Table {
	return catalog.Table{Name: name, Rows: rows, PageSize: 8192, Columns: cols}
}

func singleShard() []Database {
	return []Database{{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{
		table("orders", 1_000_000,
			catalog.Column{Name: "id", Distinct: 1_000_000, Indexed: true, Type: "integer"},
			catalog.Column{Name: "customer_id", Distinct: 250_000, Type: "integer"},
			catalog.Column{Name: "status", Distinct: 5, Type: "text"},
			catalog.Column{Name: "created_at", Distinct: 365, Type: "date"}),
		table("customers", 500_000,
			catalog.Column{Name: "id", Distinct: 500_000, Indexed: true, Type: "integer"},
			catalog.Column{Name: "country", Distinct: 40, Type: "text"}),
		table("items", 50_000,
			catalog.Column{Name: "id", Distinct: 50_000, Indexed: true, Type: "integer"},
			catalog.Column{Name: "order_id", Distinct: 40_000, Type: "integer"},
			catalog.Column{Name: "qty", Distinct: 100, Type: "integer"}),
	}}}}}
}

func hasFeaturePrefix(features []string, prefix string) bool {
	for _, feature := range features {
		if strings.HasPrefix(feature, prefix) {
			return true
		}
	}
	return false
}

func twoDatabases() []Database {
	return []Database{
		{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{
			table("orders", 1_000_000,
				catalog.Column{Name: "id", Distinct: 1_000_000, Indexed: true},
				catalog.Column{Name: "customer_id", Distinct: 250_000},
				catalog.Column{Name: "status", Distinct: 5}),
		}}}},
		{Name: "crm", Dialect: "mysql", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{
			table("customers", 500_000,
				catalog.Column{Name: "id", Distinct: 500_000, Indexed: true},
				catalog.Column{Name: "country", Distinct: 40}),
		}}}},
	}
}

func run(t *testing.T, req Request) Response {
	t.Helper()
	resp, _, err := Analyze(req)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	return resp
}

func TestThreePartJoinIsResolvedAndPenalised(t *testing.T) {
	dbs := twoDatabases()
	// Same two tables in one database for the baseline comparison.
	single := []Database{{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public",
		Tables: append(append([]catalog.Table{}, dbs[0].Schemas[0].Tables...), dbs[1].Schemas[0].Tables...)}}}}

	cross := run(t, Request{Databases: dbs, Statements: []Statement{{SQL: "SELECT o.id FROM shop.public.orders o JOIN crm.public.customers c ON c.id = o.customer_id"}}})
	if len(cross.TopSummaries) != 1 {
		t.Fatalf("want one summary, got %+v", cross.TopSummaries)
	}
	if !cross.TopSummaries[0].CrossDatabase || cross.CrossDatabaseJoins != 1 {
		t.Fatalf("cross-database join not flagged: %+v", cross.TopSummaries[0])
	}
	if !strings.Contains(cross.TopSummaries[0].Note, "cross-database") {
		t.Fatalf("penalty note missing: %q", cross.TopSummaries[0].Note)
	}

	one := run(t, Request{Databases: single, Statements: []Statement{{SQL: "SELECT o.id FROM shop.public.orders o JOIN shop.public.customers c ON c.id = o.customer_id"}}})
	if one.TopSummaries[0].Cost >= cross.TopSummaries[0].Cost {
		t.Fatalf("cross-db cost %.2f should exceed same-db cost %.2f", cross.TopSummaries[0].Cost, one.TopSummaries[0].Cost)
	}
}

func TestAmbiguousBareNameFailsClosed(t *testing.T) {
	dbs := []Database{
		{Name: "a", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{table("orders", 100, catalog.Column{Name: "id", Distinct: 100})}}}},
		{Name: "b", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{table("orders", 100, catalog.Column{Name: "id", Distinct: 100})}}}},
	}
	resp := run(t, Request{Databases: dbs, DefaultDatabase: "a", Statements: []Statement{{SQL: "SELECT id FROM orders"}}})
	if resp.Statements[0].Error == "" || !strings.Contains(resp.Statements[0].Error, "ambiguous") {
		t.Fatalf("want ambiguous failure, got %+v", resp.Statements[0])
	}
}

func TestQualifiedNameResolvesTheAmbiguity(t *testing.T) {
	dbs := []Database{
		{Name: "a", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{table("orders", 100, catalog.Column{Name: "id", Distinct: 100})}}}},
		{Name: "b", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{table("orders", 10_000, catalog.Column{Name: "id", Distinct: 10_000})}}}},
	}
	resp := run(t, Request{Databases: dbs, Statements: []Statement{{SQL: "SELECT id FROM b.public.orders"}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("qualified name failed: %s", resp.Statements[0].Error)
	}
	if resp.TopSummaries[0].Rows != 10_000 {
		t.Fatalf("resolved the wrong table: %+v", resp.TopSummaries[0])
	}
}

func TestSubRowEstimateReportsOneRow(t *testing.T) {
	dbs := []Database{{Name: "tiny", Dialect: "postgres", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{
		table("events", 10, catalog.Column{Name: "id", Distinct: 1_000_000}),
		table("empty", 0, catalog.Column{Name: "id", Distinct: 1_000_000}),
	}}}}}
	resp := run(t, Request{Databases: dbs, Statements: []Statement{
		{SQL: "SELECT id FROM tiny.public.events WHERE id = 42"},
		{SQL: "SELECT id FROM tiny.public.empty WHERE id = 42"},
	}})
	if got := summaryFor(t, resp, 0).Rows; got != 1 {
		t.Fatalf("a sub-row estimate on a non-empty table must report 1, got %v", got)
	}
	if got := summaryFor(t, resp, 1).Rows; got != 0 {
		t.Fatalf("an empty table must still report 0 rows, got %v", got)
	}
}

func TestRejectedCandidateEndsAsFullScanOptimal(t *testing.T) {
	// The covering index on bucket buys about 2% here, below the 5% policy, so
	// the plan must not advertise a missing index the UI would refuse to apply.
	dbs := []Database{{Name: "tiny", Dialect: "postgres", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{
		table("metrics", 10_000,
			catalog.Column{Name: "id", Distinct: 10_000, Indexed: true},
			catalog.Column{Name: "bucket", Distinct: 280}),
	}}}}}
	resp := run(t, Request{Databases: dbs, Statements: []Statement{{SQL: "SELECT id FROM tiny.public.metrics WHERE bucket = 42"}}})
	summary := summaryFor(t, resp, 0)
	if summary.Bottleneck != planner.BottleneckFullScanOptimal {
		t.Fatalf("bottleneck = %q, want %q", summary.Bottleneck, planner.BottleneckFullScanOptimal)
	}
}

func TestDDLChangesLaterStatementsInTheSameBatch(t *testing.T) {
	dbs := twoDatabases()
	before := run(t, Request{Databases: dbs, Statements: []Statement{{SQL: "SELECT id FROM shop.public.orders WHERE customer_id = 7"}}})
	if !strings.HasPrefix(before.TopSummaries[0].Plan, "SeqScan") {
		t.Fatalf("expected a seq scan before the index: %s", before.TopSummaries[0].Plan)
	}

	after := run(t, Request{Databases: dbs, Statements: []Statement{
		{SQL: "CREATE INDEX idx_orders_customer ON shop.public.orders (customer_id)"},
		{SQL: "SELECT id FROM shop.public.orders WHERE customer_id = 7"},
	}})
	if strings.Contains(after.Statements[0].Error, "unsupported") || len(after.Statements[0].Affected) == 0 {
		t.Fatalf("DDL did not apply: %+v", after.Statements[0])
	}
	if !strings.Contains(after.TopSummaries[0].Plan, "IndexScan") {
		t.Fatalf("later SELECT did not see the new index: %s", after.TopSummaries[0].Plan)
	}
	if after.TopSummaries[0].Cost >= before.TopSummaries[0].Cost {
		t.Fatalf("index did not reduce cost: before %.2f after %.2f", before.TopSummaries[0].Cost, after.TopSummaries[0].Cost)
	}
}

func TestDropTableMakesLaterQueryFail(t *testing.T) {
	resp := run(t, Request{Databases: twoDatabases(), Statements: []Statement{
		{SQL: "DROP TABLE shop.public.orders"},
		{SQL: "SELECT id FROM shop.public.orders"},
	}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("drop failed: %s", resp.Statements[0].Error)
	}
	if !strings.Contains(resp.Statements[1].Error, "not in the catalog") {
		t.Fatalf("select after drop should fail closed: %+v", resp.Statements[1])
	}
}

func TestCommitReturnsTheSessionCatalog(t *testing.T) {
	ephemeral := run(t, Request{Databases: twoDatabases(), Statements: []Statement{{SQL: "CREATE INDEX idx ON shop.public.orders (status)"}}})
	if ephemeral.Committed || len(ephemeral.Catalog) != 0 {
		t.Fatalf("an uncommitted batch must not leak catalog changes: %+v", ephemeral.Catalog)
	}
	committed := run(t, Request{Commit: true, Databases: twoDatabases(), Statements: []Statement{{SQL: "CREATE INDEX idx ON shop.public.orders (status)"}}})
	if !committed.Committed || len(committed.Catalog) != 2 {
		t.Fatalf("commit did not return the session catalog: committed=%v dbs=%d", committed.Committed, len(committed.Catalog))
	}
}

func TestLimitsFailClosedBeforeWork(t *testing.T) {
	dbs := twoDatabases()
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"statements", Request{Databases: dbs, Statements: make([]Statement, MaxStatements+1)}, "E_LIMIT_STATEMENTS"},
		{"databases", Request{Databases: make([]Database, MaxDatabases+1)}, "E_LIMIT_DATABASES"},
		{"schemas", Request{Databases: []Database{{Name: "d", Schemas: make([]Schema, MaxSchemasPerDB+1)}}}, "E_LIMIT_SCHEMAS"},
		{"tables", Request{Databases: []Database{{Name: "d", Schemas: []Schema{{Name: "s", Tables: make([]catalog.Table, MaxTablesPerSchema+1)}}}}}, "E_LIMIT_TABLES"},
		{"nesting", Request{Databases: dbs, Statements: []Statement{{SQL: strings.Repeat("SELECT * FROM (", MaxNestingDepth+1)}}}, "E_LIMIT_NESTING"},
	}
	for _, tc := range cases {
		if _, _, err := Analyze(tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s limit: want %s, got %v", tc.name, tc.want, err)
		}
	}
}

func TestTopKAndPayloadCaps(t *testing.T) {
	tables := make([]catalog.Table, 0, 8)
	stmts := make([]Statement, 0, 8)
	for i := 0; i < 8; i++ {
		name := "t" + string(rune('a'+i))
		tables = append(tables, table(name, 1_000*(i+1), catalog.Column{Name: "id", Distinct: 1000}))
		stmts = append(stmts, Statement{SQL: "SELECT id FROM " + name})
	}
	resp := run(t, Request{Databases: []Database{{Name: "d", Schemas: []Schema{{Name: "public", Tables: tables}}}}, Statements: stmts})
	if len(resp.TopSummaries) != TopKSummaries {
		t.Fatalf("want %d summaries, got %d", TopKSummaries, len(resp.TopSummaries))
	}
	for i := 1; i < len(resp.TopSummaries); i++ {
		if resp.TopSummaries[i-1].Cost < resp.TopSummaries[i].Cost {
			t.Fatalf("summaries are not sorted by cost: %+v", resp.TopSummaries)
		}
	}
	for _, summary := range resp.TopSummaries {
		b, _ := json.Marshal(summary)
		if len(b) > MaxSummaryBytes {
			t.Fatalf("summary exceeds %d bytes: %d", MaxSummaryBytes, len(b))
		}
	}
	if resp.SummaryBytes > MaxLLMPayloadBytes || resp.SummaryBytes != payloadLen(resp.TopSummaries) {
		t.Fatalf("payload %d exceeds %d or is misreported", resp.SummaryBytes, MaxLLMPayloadBytes)
	}
}

func payloadLen(summaries []PlanSummary) int {
	total := 0
	for _, summary := range summaries {
		b, _ := json.Marshal(summary)
		total += len(b)
	}
	return total
}

func TestSummaryFitsEightHundredBytes(t *testing.T) {
	if MaxSummaryBytes != 800 {
		t.Fatalf("summary cap is %d, want 800", MaxSummaryBytes)
	}
	long := strings.Repeat("detail ", 120)
	in := make([]PlanSummary, 0, TopKSummaries)
	for i := 0; i < TopKSummaries; i++ {
		in = append(in, PlanSummary{
			Statement:        i,
			Kind:             "select",
			Tables:           []string{"d.public.orders"},
			Plan:             long,
			Cost:             float64(100 + i),
			Rows:             10,
			Bottleneck:       planner.BottleneckMissingIndex,
			BottleneckDetail: long,
			RecommendedDDL:   []string{"CREATE INDEX ix ON orders (id)", long},
			Note:             long,
			Risk:             long,
		})
	}
	packed, total := packSummaries(in)
	if len(packed) != TopKSummaries {
		t.Fatalf("want %d summaries, got %d", TopKSummaries, len(packed))
	}
	for _, summary := range packed {
		b, _ := json.Marshal(summary)
		if len(b) > MaxSummaryBytes {
			t.Fatalf("summary is %d bytes, want <= %d", len(b), MaxSummaryBytes)
		}
		if summary.Kind == "" || summary.Cost <= 0 || summary.Statement < 0 {
			t.Fatalf("count/kind/cost must survive trimming: %+v", summary)
		}
	}
	t.Logf("max serialized summary = %d bytes (cap %d); five-summary payload = %d bytes", maxSummaryLen(packed), MaxSummaryBytes, total)
	if total != payloadLen(packed) || total > TopKSummaries*MaxSummaryBytes || total > MaxLLMPayloadBytes {
		t.Fatalf("payload %d is not compact (%d summaries)", total, len(packed))
	}
}

func maxSummaryLen(summaries []PlanSummary) int {
	max := 0
	for _, summary := range summaries {
		b, _ := json.Marshal(summary)
		if len(b) > max {
			max = len(b)
		}
	}
	return max
}

func TestInsertGrowsLaterSelect(t *testing.T) {
	dbs := twoDatabases()
	resp := run(t, Request{Databases: dbs, Statements: []Statement{
		{SQL: "SELECT id FROM shop.public.orders"},
		{SQL: "INSERT INTO shop.public.orders (id) VALUES (1), (2), (3)"},
		{SQL: "SELECT id FROM shop.public.orders"},
	}})
	if len(resp.Statements[1].Affected) == 0 {
		t.Fatalf("insert did not report an affected object: %+v", resp.Statements[1])
	}
	if resp.Statements[2].CostBefore <= resp.Statements[0].CostBefore {
		t.Fatalf("insert did not grow the table: %.2f -> %.2f", resp.Statements[0].CostBefore, resp.Statements[2].CostBefore)
	}
}

func TestNestedCTEIsEvaluatedBottomUp(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{SQL: `
WITH recent AS (
	SELECT id, customer_id FROM shop.public.orders WHERE status = 'paid'
), totals AS (
	SELECT customer_id, count(*) AS n FROM recent GROUP BY customer_id
)
SELECT customer_id, n FROM totals`}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("nested CTE failed: %s", resp.Statements[0].Error)
	}
	if len(resp.TopSummaries) != 1 {
		t.Fatalf("want one summary, got %+v", resp.TopSummaries)
	}
	summary := resp.TopSummaries[0]
	if !strings.Contains(summary.Plan, "Aggregate") {
		t.Fatalf("group-by aggregate missing from the plan: %s", summary.Plan)
	}
	if !hasFeaturePrefix(resp.Statements[0].Features, "group_by:") {
		t.Fatalf("group-by feature missing: %+v", resp.Statements[0].Features)
	}
	if !strings.Contains(summary.Note, "features:") {
		t.Fatalf("PlanSummary note must carry the features: %q", summary.Note)
	}
	if len(summary.Tables) == 0 || summary.Tables[0] != "shop.public.orders" {
		t.Fatalf("CTE base table not attributed: %+v", summary.Tables)
	}
}

func TestUnionAllBlockIsCosted(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{SQL: `
SELECT id FROM shop.public.orders
UNION ALL
SELECT id FROM shop.public.items`}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("UNION ALL failed: %s", resp.Statements[0].Error)
	}
	summary := resp.TopSummaries[0]
	if !strings.Contains(summary.Plan, "UnionAll") {
		t.Fatalf("set operation missing from the plan: %s", summary.Plan)
	}
	if !hasFeaturePrefix(resp.Statements[0].Features, "setop:") {
		t.Fatalf("set-op feature missing: %+v", resp.Statements[0].Features)
	}
	if summary.Rows < 1_000_001 {
		t.Fatalf("union rows should sum both sides, got %.0f", summary.Rows)
	}
}

func TestCorrelatedExistsIsRepresented(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{SQL: `
SELECT o.id
FROM shop.public.orders o
WHERE EXISTS (
	SELECT 1 FROM shop.public.customers c WHERE c.id = o.customer_id
)`}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("correlated EXISTS failed: %s", resp.Statements[0].Error)
	}
	if !hasFeaturePrefix(resp.Statements[0].Features, "correlated_exists") {
		t.Fatalf("correlation not detected: %+v", resp.Statements[0].Features)
	}
	if !strings.Contains(resp.TopSummaries[0].Plan, "SemiJoin") {
		t.Fatalf("EXISTS must be planned as a semi join: %s", resp.TopSummaries[0].Plan)
	}
}

func TestRecursiveCTETerminates(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{SQL: `
WITH RECURSIVE reach AS (
	SELECT id FROM shop.public.orders
	UNION ALL
	SELECT o.id FROM shop.public.orders o JOIN reach r ON o.customer_id = r.id
)
SELECT id FROM reach`}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("recursive CTE failed: %s", resp.Statements[0].Error)
	}
	if !hasFeaturePrefix(resp.Statements[0].Features, "recursive_cte") {
		t.Fatalf("recursion not reported: %+v", resp.Statements[0].Features)
	}
	if !strings.Contains(resp.TopSummaries[0].Plan, "UnionAll") {
		t.Fatalf("recursive member plan missing: %s", resp.TopSummaries[0].Plan)
	}
}

func TestDerivedTableAndSetOperators(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{
		{SQL: `SELECT x.id FROM (SELECT id, customer_id FROM shop.public.orders WHERE status = 'paid') x
WHERE x.customer_id = 7`},
		{SQL: `SELECT id FROM shop.public.orders INTERSECT SELECT id FROM shop.public.items`},
		{SQL: `SELECT id FROM shop.public.orders EXCEPT SELECT id FROM shop.public.items`},
		{SQL: `SELECT id FROM shop.public.orders WHERE id = (SELECT max(id) FROM shop.public.items)`},
	}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("derived table failed: %s", resp.Statements[0].Error)
	}
	derived := summaryFor(t, resp, 0)
	intersect := summaryFor(t, resp, 1)
	except := summaryFor(t, resp, 2)
	if !strings.Contains(derived.Plan, "CTEScan") {
		t.Fatalf("derived plan not nested: %s", derived.Plan)
	}
	if resp.Statements[1].Error != "" || !strings.Contains(intersect.Plan, "IntersectDistinct") {
		t.Fatalf("INTERSECT not planned: %+v", resp.Statements[1])
	}
	if resp.Statements[2].Error != "" || !strings.Contains(except.Plan, "ExceptDistinct") {
		t.Fatalf("EXCEPT not planned: %+v", resp.Statements[2])
	}
	if resp.Statements[3].Error != "" {
		t.Fatalf("scalar subquery failed: %s", resp.Statements[3].Error)
	}
	if !hasFeaturePrefix(resp.Statements[3].Features, "subquery:scalar") {
		t.Fatalf("scalar subquery not detected: %+v", resp.Statements[3].Features)
	}
}

func summaryFor(t *testing.T, resp Response, statement int) PlanSummary {
	t.Helper()
	for _, summary := range resp.TopSummaries {
		if summary.Statement == statement {
			return summary
		}
	}
	t.Fatalf("statement %d has no summary: %+v", statement, resp.TopSummaries)
	return PlanSummary{}
}

func TestCorrelatedScalarSubqueryInSelectList(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{SQL: `
SELECT c.id,
	(SELECT max(o.id) FROM shop.public.orders o WHERE o.customer_id = c.id) AS last_order
FROM shop.public.customers c`}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("scalar subquery in SELECT failed: %s", resp.Statements[0].Error)
	}
	for _, prefix := range []string{"subquery:scalar_select", "correlated_subquery"} {
		if !hasFeaturePrefix(resp.Statements[0].Features, prefix) {
			t.Fatalf("%s feature missing: %+v", prefix, resp.Statements[0].Features)
		}
	}
	if !strings.Contains(summaryFor(t, resp, 0).Plan, "Subquery") {
		t.Fatalf("scalar subquery missing from the plan: %s", summaryFor(t, resp, 0).Plan)
	}
}

func TestAdvancedOperatorsAndPredicatesAreDetected(t *testing.T) {
	dbs := singleShard()
	dbs[0].Schemas[0].Tables[0].Partitions = []string{"created_at"}
	resp := run(t, Request{Databases: dbs, Statements: []Statement{
		{SQL: `SELECT DISTINCT customer_id, row_number() OVER (PARTITION BY customer_id ORDER BY id) AS rn
FROM shop.public.orders
GROUP BY customer_id
HAVING count(*) > 1`},
		{SQL: `SELECT id FROM shop.public.orders
WHERE LOWER(status) = 'paid' AND id = '42' AND created_at = '2024-01-01'
	AND customer_id + 1 = 7`},
	}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("advanced operators failed: %s", resp.Statements[0].Error)
	}
	for _, prefix := range []string{"group_by:", "having", "window:", "distinct"} {
		if !hasFeaturePrefix(resp.Statements[0].Features, prefix) {
			t.Fatalf("%s feature missing: %+v", prefix, resp.Statements[0].Features)
		}
	}
	if resp.Statements[1].Error != "" {
		t.Fatalf("advanced predicates failed: %s", resp.Statements[1].Error)
	}
	for _, prefix := range []string{"non_sargable:lower(", "non_sargable:customer_id+1", "implicit_cast:", "partition_pruning:"} {
		if !hasFeaturePrefix(resp.Statements[1].Features, prefix) {
			t.Fatalf("%s feature missing: %+v", prefix, resp.Statements[1].Features)
		}
	}
}

func TestTwelveRelationJoinStaysFastAndDeterministic(t *testing.T) {
	tables := make([]catalog.Table, 0, 12)
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("t%d", i)
		tables = append(tables, table(name, 100_000+i*1000,
			catalog.Column{Name: "id", Distinct: 100_000 + i*1000, Indexed: i == 0, Type: "integer"},
			catalog.Column{Name: "k", Distinct: 1000, Type: "integer"}))
	}
	sql := "SELECT t0.id FROM d.public.t0 t0"
	for i := 1; i < 12; i++ {
		sql += fmt.Sprintf(" JOIN d.public.t%d t%d ON t%d.k = t0.k", i, i, i)
	}
	req := Request{Databases: []Database{{Name: "d", Schemas: []Schema{{Name: "public", Tables: tables}}}},
		Statements: []Statement{{SQL: sql}}}

	started := time.Now()
	first := run(t, req)
	elapsed := time.Since(started)
	if first.Statements[0].Error != "" {
		t.Fatalf("12-relation join failed: %s", first.Statements[0].Error)
	}
	// 3^12 subsets plus the normal CI load/race detector can exceed a few
	// milliseconds; keep the guard sub-second and leave the Wasm E2E to prove
	// the browser budget.
	if elapsed > 500*time.Millisecond {
		t.Fatalf("12-relation planning took %s, want sub-second", elapsed)
	}
	second := run(t, req)
	if first.TopSummaries[0].Cost != second.TopSummaries[0].Cost || first.TopSummaries[0].Plan != second.TopSummaries[0].Plan {
		t.Fatalf("join order is not deterministic:\n%s\n%s", first.TopSummaries[0].Plan, second.TopSummaries[0].Plan)
	}
}

func duckTable(name string, rows int) catalog.Table {
	cols := []catalog.Column{}
	for _, col := range []string{"id", "user_id", "status", "created_at", "region", "amount", "currency", "channel"} {
		cols = append(cols, catalog.Column{Name: col, Distinct: rows})
	}
	return table(name, rows, cols...)
}

func TestDuckDBProjectionWidthBeatsPostgres(t *testing.T) {
	sql := "SELECT id, user_id FROM shop.public.events WHERE status = 'paid'"
	pg := []Database{{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{duckTable("events", 1_000_000)}}}}}
	duck := []Database{{Name: "shop", Dialect: "duckdb", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{duckTable("events", 1_000_000)}}}}}

	pgResp := run(t, Request{Databases: pg, Statements: []Statement{{SQL: sql}}})
	duckResp := run(t, Request{Databases: duck, Statements: []Statement{{SQL: sql}}})
	if len(pgResp.TopSummaries) != 1 || len(duckResp.TopSummaries) != 1 {
		t.Fatalf("want one summary each: pg=%+v duck=%+v", pgResp.TopSummaries, duckResp.TopSummaries)
	}
	if duckResp.TopSummaries[0].Cost >= pgResp.TopSummaries[0].Cost {
		t.Fatalf("duckdb projection width %.2f should beat postgres %.2f",
			duckResp.TopSummaries[0].Cost, pgResp.TopSummaries[0].Cost)
	}
	if !hasFeaturePrefix(duckResp.Statements[0].Features, "dialect:duckdb") {
		t.Fatalf("duckdb profile not reported: %+v", duckResp.Statements[0].Features)
	}
}

func TestDuckDBZonemapPruningApplies(t *testing.T) {
	sql := "SELECT id FROM shop.public.events WHERE created_at = '2024-01-01'"
	plain := duckTable("events", 1_000_000)
	partitioned := duckTable("events", 1_000_000)
	partitioned.Partitions = []string{"created_at"}

	base := run(t, Request{Databases: []Database{{Name: "shop", Dialect: "duckdb", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{plain}}}}}, Statements: []Statement{{SQL: sql}}})
	zones := run(t, Request{Databases: []Database{{Name: "shop", Dialect: "duckdb", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{partitioned}}}}}, Statements: []Statement{{SQL: sql}}})
	if zones.Statements[0].Error != "" {
		t.Fatalf("zonemap query failed: %s", zones.Statements[0].Error)
	}
	if !hasFeaturePrefix(zones.Statements[0].Features, "partition_pruning:") {
		t.Fatalf("zonemap pruning not applied: %+v", zones.Statements[0].Features)
	}
	if zones.TopSummaries[0].Cost >= base.TopSummaries[0].Cost {
		t.Fatalf("zonemap cost %.2f should be below the unpartitioned %.2f",
			zones.TopSummaries[0].Cost, base.TopSummaries[0].Cost)
	}
}

func TestDuckDBCrossDatabaseAttachPenaltyExceedsSameDatabase(t *testing.T) {
	const crossSQL = "SELECT * FROM shop.public.orders o JOIN crm.public.customers c ON c.id = o.customer_id"
	const sameSQL = "SELECT * FROM shop.public.orders o JOIN shop.public.customers c ON c.id = o.customer_id"

	duckTwo := twoDatabases()
	duckTwo[0].Dialect, duckTwo[1].Dialect = "duckdb", "duckdb"
	pgTwo := twoDatabases()
	pgTwo[0].Dialect, pgTwo[1].Dialect = "postgres", "postgres"
	duckOne := []Database{{Name: "shop", Dialect: "duckdb", Schemas: []Schema{{Name: "public",
		Tables: append(append([]catalog.Table{}, duckTwo[0].Schemas[0].Tables...), duckTwo[1].Schemas[0].Tables...)}}}}

	duckCross := run(t, Request{Databases: duckTwo, Statements: []Statement{{SQL: crossSQL}}})
	pgCross := run(t, Request{Databases: pgTwo, Statements: []Statement{{SQL: crossSQL}}})
	duckSame := run(t, Request{Databases: duckOne, Statements: []Statement{{SQL: sameSQL}}})

	if duckCross.TopSummaries[0].Cost <= duckSame.TopSummaries[0].Cost {
		t.Fatalf("duckdb cross-db cost %.2f should exceed same-db %.2f",
			duckCross.TopSummaries[0].Cost, duckSame.TopSummaries[0].Cost)
	}
	if duckCross.TopSummaries[0].Cost <= pgCross.TopSummaries[0].Cost {
		t.Fatalf("duckdb ATTACH penalty %.2f should exceed postgres cross-db %.2f",
			duckCross.TopSummaries[0].Cost, pgCross.TopSummaries[0].Cost)
	}
	if !strings.Contains(duckCross.TopSummaries[0].Note, "ATTACH") {
		t.Fatalf("attach note missing: %q", duckCross.TopSummaries[0].Note)
	}
}

func TestDDLImportSurfaceMountsAttachedDatabase(t *testing.T) {
	resp := run(t, Request{Databases: []Database{{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public"}}}}, Statements: []Statement{
		{SQL: "ATTACH 'analytics.duckdb' AS analytics (TYPE DUCKDB)"},
		{SQL: "USE analytics"},
		{SQL: "CREATE SCHEMA raw"},
		{SQL: "CREATE TABLE raw.events (id INTEGER, user_id INTEGER)"},
		{SQL: "SELECT id FROM analytics.raw.events"},
	}})
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("statement %d failed: %s", i, result.Error)
		}
	}
	if len(resp.DiscoveredDatabases) != 0 {
		t.Fatalf("nothing should be discovered under the limit: %+v", resp.DiscoveredDatabases)
	}
	summary := summaryFor(t, resp, 4)
	if len(summary.Tables) == 0 || summary.Tables[0] != "analytics.raw.events" {
		t.Fatalf("attached table not resolved: %+v", summary.Tables)
	}
}

// attachRequest commits so the test also proves the secret never reaches the
// returned catalog, not just the per-statement results.
func attachRequest(statements ...string) Request {
	stmts := make([]Statement, len(statements))
	for i, sql := range statements {
		stmts[i] = Statement{SQL: sql}
	}
	return Request{
		Databases:  []Database{{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public"}}}},
		Statements: stmts,
		Commit:     true,
	}
}

func TestAttachURICredentialsAreStrippedBeforeStorage(t *testing.T) {
	const (
		target   = "postgres://appuser:s3cr3t-pass@db.internal:5432/app?password=s3cr3t-pass&ssl=true"
		redacted = "postgres://db.internal:5432/app?ssl=true"
	)
	resp := run(t, attachRequest(
		"ATTACH '"+target+"' AS app (TYPE postgres)",
		"USE app",
		"CREATE TABLE main.events (id INTEGER, user_id INTEGER)",
		"SELECT id FROM app.main.events",
	))
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("statement %d failed: %s", i, result.Error)
		}
	}
	blob, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	for _, needle := range []string{"appuser", "s3cr3t-pass", "password=", "@db.internal"} {
		if strings.Contains(string(blob), needle) {
			t.Fatalf("response leaks %q: %s", needle, blob)
		}
	}
	if !strings.Contains(string(blob), redacted) {
		t.Fatalf("redacted ATTACH target missing from the response: %s", blob)
	}
	if got := resp.Statements[0].Affected; len(got) != 1 || got[0] != "database app ("+redacted+")" {
		t.Fatalf("unexpected ATTACH label: %+v", got)
	}
	if summary := summaryFor(t, resp, 3); len(summary.Tables) == 0 || summary.Tables[0] != "app.main.events" {
		t.Fatalf("attached database not usable by a later SELECT: %+v", summary.Tables)
	}
}

func TestAttachURIWithoutCredentialsIsUnchanged(t *testing.T) {
	resp := run(t, attachRequest(
		"ATTACH 'file.db' AS x (TYPE sqlite)",
		"CREATE TABLE x.main.t (id INTEGER)",
		"SELECT id FROM x.main.t",
	))
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("statement %d failed: %s", i, result.Error)
		}
	}
	if got := resp.Statements[0].Affected; len(got) != 1 || got[0] != "database x (file.db)" {
		t.Fatalf("credential-free ATTACH label changed: %+v", got)
	}
	if summary := summaryFor(t, resp, 2); len(summary.Tables) == 0 || summary.Tables[0] != "x.main.t" {
		t.Fatalf("plain ATTACH not mounted: %+v", summary.Tables)
	}
}

func TestAttachURIUserinfoOnlyLosesTheUser(t *testing.T) {
	resp := run(t, attachRequest("ATTACH 'postgres://appuser@db.internal/app' AS app (TYPE postgres)"))
	if err := resp.Statements[0].Error; err != "" {
		t.Fatalf("attach failed: %s", err)
	}
	blob, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	if strings.Contains(string(blob), "appuser@") || strings.Contains(string(blob), "appuser") {
		t.Fatalf("userinfo survived redaction: %s", blob)
	}
	if !strings.Contains(string(blob), "postgres://db.internal/app") {
		t.Fatalf("redacted URI missing: %s", blob)
	}
}

func TestAttachURITooLongIsRejected(t *testing.T) {
	tooLong := "file-" + strings.Repeat("a", MaxAttachURIBytes)
	resp := run(t, attachRequest("ATTACH '"+tooLong+"' AS big", "USE big"))
	if !strings.Contains(resp.Statements[0].Error, "E_LIMIT_ATTACH_URI") {
		t.Fatalf("over-long ATTACH URI not rejected with a named error: %+v", resp.Statements[0])
	}
	if !strings.Contains(resp.Statements[0].Error, ErrAttachURI.Error()) {
		t.Fatalf("error does not wrap ErrAttachURI: %q", resp.Statements[0].Error)
	}
	if resp.Statements[1].Error == "" {
		t.Fatalf("over-long ATTACH must not mount a database")
	}

	// Exactly at the bound is still accepted: the limit bounds, it does not
	// shrink the normal case.
	atLimit := strings.Repeat("a", MaxAttachURIBytes)
	if got := run(t, attachRequest("ATTACH '"+atLimit+"' AS bigdb")); got.Statements[0].Error != "" {
		t.Fatalf("ATTACH at the URI bound failed: %s", got.Statements[0].Error)
	}
}

func TestRedactURIStripsUserinfoAndCredentialParams(t *testing.T) {
	cases := []struct{ in, want string }{
		{"postgres://user:secret@db.internal:5432/app", "postgres://db.internal:5432/app"},
		{"postgres://user@db.internal/app", "postgres://db.internal/app"},
		{"postgres://user:se@cret@db.internal/app", "postgres://db.internal/app"},
		{"postgres://db.internal/app?password=x&ssl=true", "postgres://db.internal/app?ssl=true"},
		{"postgres://db.internal/app?Password=x&PWD=y&token=t&key=k&sig=s&keep=1", "postgres://db.internal/app?keep=1"},
		{"postgres://db.internal/app?access_key=a&secret_key=b&credential=c&signature=d", "postgres://db.internal/app"},
		{"duckdb://u:p@h:1/p?secret=k&ssl=true#frag", "duckdb://h:1/p?ssl=true#frag"},
		{"file.db", "file.db"},
		{"file.db?secret=x", "file.db"},
	}
	for _, tc := range cases {
		got, err := redactURI(tc.in)
		if err != nil {
			t.Fatalf("redactURI(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("redactURI(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := redactURI(strings.Repeat("a", MaxAttachURIBytes+1)); !errors.Is(err, ErrAttachURI) {
		t.Fatalf("over-long URI did not yield ErrAttachURI: %v", err)
	}
}

func TestMoreThanSixteenDatabasesIsReportedNotFatal(t *testing.T) {
	dbs := make([]Database, MaxDatabases)
	for i := range dbs {
		dbs[i] = Database{Name: fmt.Sprintf("d%d", i), Dialect: "postgres", Schemas: []Schema{{Name: "public"}}}
	}
	resp := run(t, Request{Databases: dbs, Statements: []Statement{
		{SQL: "ATTACH 'extra.duckdb' AS extra_duck (TYPE DUCKDB)"},
		{SQL: "CREATE DATABASE extra_pg"},
		{SQL: "ATTACH 'extra.db' AS extra_lite (TYPE SQLITE)"},
	}})
	if len(resp.DiscoveredDatabases) != 3 {
		t.Fatalf("want 3 discovered databases, got %+v", resp.DiscoveredDatabases)
	}
	if resp.DiscoveredDatabases[0].Name != "extra_duck" || resp.DiscoveredDatabases[0].Dialect != "duckdb" ||
		resp.DiscoveredDatabases[1].Name != "extra_pg" || resp.DiscoveredDatabases[1].Dialect != "postgres" ||
		resp.DiscoveredDatabases[2].Name != "extra_lite" || resp.DiscoveredDatabases[2].Dialect != "sqlite" {
		t.Fatalf("unexpected discovered databases: %+v", resp.DiscoveredDatabases)
	}
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("declaration %d failed the import: %s", i, result.Error)
		}
	}
}

func TestDestructiveClassification(t *testing.T) {
	cases := []struct {
		sql  string
		want string
	}{
		{"DROP TABLE shop.public.orders", "destructive"},
		{"DROP SCHEMA shop.public", "destructive"},
		{"DROP INDEX idx_orders_customer ON shop.public.orders", "destructive"},
		{"TRUNCATE TABLE shop.public.orders", "destructive"},
		{"DELETE FROM shop.public.orders", "destructive"},
		{"UPDATE shop.public.orders SET status = 'x'", "destructive"},
		{"ALTER TABLE shop.public.orders DROP COLUMN status", "destructive"},
		{"DELETE FROM shop.public.orders WHERE id = 1", "write"},
		{"UPDATE shop.public.orders SET status = 'x' WHERE id = 1", "write"},
		{"INSERT INTO shop.public.orders (id) VALUES (1)", "write"},
		{"SELECT id FROM shop.public.orders", "read"},
		{"CREATE INDEX idx_x ON shop.public.orders (id)", "write"},
	}
	for _, tc := range cases {
		t.Run(tc.want+" "+tc.sql, func(t *testing.T) {
			resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{SQL: tc.sql}}})
			if got := resp.Statements[0].Effect; got != tc.want {
				t.Fatalf("%q classified %q, want %q (%+v)", tc.sql, got, tc.want, resp.Statements[0])
			}
			if tc.want == "destructive" {
				summary := summaryFor(t, resp, 0)
				if summary.Risk == "" || !strings.HasPrefix(summary.Risk, "destructive:") {
					t.Fatalf("%q has no risk note: %+v", tc.sql, summary)
				}
			}
		})
	}
}

func TestClassifyScriptCountsEffects(t *testing.T) {
	const script = `
-- schema first, then a workload that must not be imported
CREATE TABLE shop.public.orders (id BIGINT PRIMARY KEY, customer_id BIGINT);
INSERT INTO shop.public.orders (id) VALUES (1);
SELECT id FROM shop.public.orders;
DROP TABLE shop.public.orders;
`
	got := ClassifyScript(script)
	if got.Read != 1 || got.Write != 2 || got.Destructive != 1 || got.Ignored != 2 {
		t.Fatalf("counts read=%d write=%d destructive=%d ignored=%d, want 1/2/1/2 (%+v)",
			got.Read, got.Write, got.Destructive, got.Ignored, got.Statements)
	}
	want := []ScriptStatement{
		{Index: 0, Kind: "ddl", Effect: "write", Classification: "write"},
		{Index: 1, Kind: "insert", Effect: "write", Classification: "write"},
		{Index: 2, Kind: "select", Effect: "read", Classification: "read"},
		{Index: 3, Kind: "ddl", Effect: "destructive", Classification: "destructive",
			Risk: "destructive: full table lock + downstream dependency breakage"},
	}
	if len(got.Statements) != len(want) {
		t.Fatalf("want %d statement rows, got %+v", len(want), got.Statements)
	}
	for i := range want {
		if got.Statements[i] != want[i] {
			t.Fatalf("statement %d = %+v, want %+v", i, got.Statements[i], want[i])
		}
	}
}

func TestClassifyScriptCountsUnsupportedAsIgnored(t *testing.T) {
	got := ClassifyScript("FROBNICATE shop;")
	if got.Ignored != 1 || len(got.Statements) != 1 || got.Statements[0].Kind != "unsupported" {
		t.Fatalf("unsupported statement not ignored: %+v", got)
	}
}

func TestClassifyScriptIsBounded(t *testing.T) {
	const total = MaxScriptStatements + 50
	got := ClassifyScript(strings.Repeat("CREATE TABLE t (id INT);", total))
	if got.Write != total || got.Ignored != 0 {
		t.Fatalf("counters must cover the whole script: %+v", got)
	}
	if len(got.Statements) > MaxScriptStatements {
		t.Fatalf("statement rows not capped: %d", len(got.Statements))
	}
	b, _ := json.Marshal(got)
	if len(b) > MaxScriptSummaryBytes {
		t.Fatalf("summary is %d bytes, want <= %d", len(b), MaxScriptSummaryBytes)
	}
}

func TestDestructiveStatementLeavesCatalogUsable(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{
		{SQL: "DROP TABLE shop.public.orders"},
		{SQL: "SELECT id FROM shop.public.customers"},
		{SQL: "INSERT INTO shop.public.items (id) VALUES (1)"},
	}})
	if resp.Statements[0].Effect != "destructive" {
		t.Fatalf("DROP TABLE classified %q", resp.Statements[0].Effect)
	}
	if resp.Statements[0].Error != "" {
		t.Fatalf("simulated drop failed: %s", resp.Statements[0].Error)
	}
	if resp.Statements[1].Error != "" || resp.Statements[1].Effect != "read" {
		t.Fatalf("later select did not run: %+v", resp.Statements[1])
	}
	if resp.Statements[2].Error != "" || resp.Statements[2].Effect != "write" {
		t.Fatalf("later write did not run: %+v", resp.Statements[2])
	}
	if summary := summaryFor(t, resp, 0); summary.Risk == "" {
		t.Fatalf("destructive risk summary missing: %+v", summary)
	}
}

func TestUtilityStatementsAreIgnored(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{
		{SQL: "PRAGMA foreign_keys = ON"},
		{SQL: "SET search_path TO public"},
		{SQL: "BEGIN"},
		{SQL: "COMMIT"},
		{SQL: "ANALYZE shop.public.orders"},
		{SQL: "-- leading note\n/* block */ SELECT id FROM shop.public.orders"},
	}})
	for i := 0; i < 5; i++ {
		if resp.Statements[i].Error != "" || resp.Statements[i].Kind != "utility" {
			t.Fatalf("utility %d not ignored: %+v", i, resp.Statements[i])
		}
		if resp.Statements[i].Effect != "" {
			t.Fatalf("utility %d must not carry an effect: %+v", i, resp.Statements[i])
		}
	}
	if resp.Statements[5].Error != "" || resp.Statements[5].Kind != "select" {
		t.Fatalf("commented SELECT did not plan: %+v", resp.Statements[5])
	}
	if len(resp.TopSummaries) != 1 || resp.TopSummaries[0].Statement != 5 {
		t.Fatalf("only the SELECT may be summarised: %+v", resp.TopSummaries)
	}
}

func TestClassifyScriptSkipsUtilityStatements(t *testing.T) {
	got := ClassifyScript("PRAGMA journal_mode=WAL;\nBEGIN;\nCOMMIT;")
	if got.Ignored != 3 || len(got.Statements) != 3 {
		t.Fatalf("utility statements not ignored: %+v", got)
	}
	for _, stmt := range got.Statements {
		if stmt.Kind != "utility" || stmt.Effect != "" {
			t.Fatalf("utility row wrong: %+v", stmt)
		}
	}
}

func TestClassifyRecognizesAnalyticalManipulationAndDDL(t *testing.T) {
	cases := []struct {
		sql    string
		kind   string
		effect string
	}{
		{"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET x = 1", "merge", "write"},
		{"REPLACE INTO t (id) VALUES (1)", "replace", "write"},
		{"UPSERT INTO t (id) VALUES (1)", "upsert", "write"},
		{"COMMENT ON TABLE t IS 'x'", "utility", ""},
		{"GRANT SELECT ON t TO u", "utility", ""},
		{"REVOKE SELECT ON t FROM u", "utility", ""},
		{"VACUUM t", "utility", ""},
		{"ANALYZE t", "utility", ""},
		{"REFRESH MATERIALIZED VIEW v", "utility", ""},
		{"EXPLAIN SELECT * FROM t", "utility", ""},
	}
	for _, tc := range cases {
		kind, err := classify(tc.sql)
		if err != nil {
			t.Fatalf("%q: %v", tc.sql, err)
		}
		if kind != tc.kind || classifyEffect(kind, tc.sql) != tc.effect {
			t.Fatalf("%q = %q/%q, want %q/%q", tc.sql, kind, classifyEffect(kind, tc.sql), tc.kind, tc.effect)
		}
	}
}

func TestViewsAndManipulationAreSimulated(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{
		{SQL: "CREATE VIEW active_orders AS SELECT id, customer_id FROM shop.public.orders"},
		{SQL: "SELECT id FROM shop.public.active_orders"},
		{SQL: "MERGE INTO shop.public.orders o USING shop.public.orders s ON o.id = s.id WHEN MATCHED THEN UPDATE SET status = 'x'"},
		{SQL: "REPLACE INTO shop.public.orders (id) VALUES (1)"},
		{SQL: "UPSERT INTO shop.public.orders (id) VALUES (2)"},
		{SQL: "INSERT INTO shop.public.orders (id) VALUES (3) ON CONFLICT (id) DO NOTHING"},
		{SQL: "REFRESH MATERIALIZED VIEW shop.public.active_orders"},
		{SQL: "COMMENT ON TABLE shop.public.orders IS 'x'"},
		{SQL: "GRANT SELECT ON shop.public.orders TO analyst"},
		{SQL: "VACUUM shop.public.orders"},
		{SQL: "DROP VIEW active_orders"},
	}})
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("statement %d (%s) failed: %s", i, result.Kind, result.Error)
		}
	}
	if resp.Statements[1].Effect != "read" || resp.Statements[1].Kind != "select" {
		t.Fatalf("view SELECT did not resolve: %+v", resp.Statements[1])
	}
	for _, i := range []int{2, 3, 4, 5} {
		if resp.Statements[i].Effect != "write" {
			t.Fatalf("statement %d should be a write: %+v", i, resp.Statements[i])
		}
	}
	if resp.Statements[10].Effect != "destructive" {
		t.Fatalf("DROP VIEW should be destructive: %+v", resp.Statements[10])
	}
}

// rowDeltaDb is the 5M-row table the row-delta estimates are specified against:
// tenant_id has 250k distinct values, so an equality filter keeps 20 rows.
func rowDeltaDb() []Database {
	return []Database{{Name: "shop", Dialect: "postgres", Schemas: []Schema{{Name: "public", Tables: []catalog.Table{
		table("events", 5_000_000,
			catalog.Column{Name: "id", Distinct: 5_000_000, Indexed: true},
			catalog.Column{Name: "tenant_id", Distinct: 250_000},
			catalog.Column{Name: "status", Distinct: 5}),
	}}}}}
}

func jsonHasField(t *testing.T, value any, field string) bool {
	t.Helper()
	// The published PlanSummary schema is strict (additionalProperties:false),
	// so presence/absence of the key in JSON is the contract that matters.
	blob, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(blob, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	_, ok := fields[field]
	return ok
}

func TestRowDeltaEstimates(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want float64
	}{
		{"update where", "UPDATE shop.public.events SET status = 'x' WHERE tenant_id = 7", 20},
		{"update all rows", "UPDATE shop.public.events SET status = 'x'", 5_000_000},
		{"delete selective", "DELETE FROM shop.public.events WHERE id = 42", 1},
		{"insert two tuples", "INSERT INTO shop.public.events (id) VALUES (1), (2)", 2},
		{"delete without usable stat", "DELETE FROM shop.public.events WHERE lower(status) = 'x'", round(5_000_000.0 / 3)},
		{"merge full scan", "MERGE INTO shop.public.events e USING shop.public.events s ON e.id = s.id WHEN MATCHED THEN UPDATE SET status = 'x'", 5_000_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := run(t, Request{Databases: rowDeltaDb(), Statements: []Statement{{SQL: tc.sql}}})
			if resp.Statements[0].Error != "" {
				t.Fatalf("%q failed: %s", tc.sql, resp.Statements[0].Error)
			}
			if got := resp.Statements[0].RowDelta; got != tc.want {
				t.Fatalf("%q row_delta = %v, want %v", tc.sql, got, tc.want)
			}
			if !jsonHasField(t, resp.Statements[0], "row_delta") {
				t.Fatalf("%q: row_delta missing from the statement result", tc.sql)
			}
			summary := summaryFor(t, resp, 0)
			if summary.RowDelta != tc.want {
				t.Fatalf("%q summary row_delta = %v, want %v", tc.sql, summary.RowDelta, tc.want)
			}
			if !jsonHasField(t, summary, "row_delta") {
				t.Fatalf("%q: row_delta missing from the PlanSummary", tc.sql)
			}
		})
	}
}

func TestRowDeltaOmittedForSelectAndDDL(t *testing.T) {
	resp := run(t, Request{Databases: rowDeltaDb(), Statements: []Statement{
		{SQL: "CREATE INDEX idx_events_tenant ON shop.public.events (tenant_id)"},
		{SQL: "SELECT id FROM shop.public.events WHERE tenant_id = 7"},
	}})
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("statement %d failed: %s", i, result.Error)
		}
		if jsonHasField(t, result, "row_delta") {
			t.Fatalf("statement %d (%s) must not carry row_delta: %+v", i, result.Kind, result)
		}
	}
	summary := summaryFor(t, resp, 1)
	if jsonHasField(t, summary, "row_delta") {
		t.Fatalf("SELECT summary must not carry row_delta: %+v", summary)
	}
}
