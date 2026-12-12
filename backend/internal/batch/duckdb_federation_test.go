package batch

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/planner"
)

// duckDBBatchSQL is the exact 12-statement dw00..dw19 batch published by
// PRESET_QUERIES.duckdb_20db_800tables in web/src/lib/agents/examples.ts.
const duckDBBatchSQL = `
SELECT a.id, b.tenant_id, l.amount FROM dw00.main.dw00_t00 a JOIN dw01.main.dw01_t00 b ON b.id = a.tenant_id JOIN dw02.main.dw02_t00 c ON c.id = b.tenant_id JOIN dw03.main.dw03_t00 d ON d.id = c.tenant_id JOIN dw04.main.dw04_t00 e ON e.id = d.tenant_id JOIN dw05.main.dw05_t00 f ON f.id = e.tenant_id JOIN dw06.main.dw06_t00 g ON g.id = f.tenant_id JOIN dw07.main.dw07_t00 h ON h.id = g.tenant_id JOIN dw08.main.dw08_t00 i ON i.id = h.tenant_id JOIN dw09.main.dw09_t00 j ON j.id = i.tenant_id JOIN dw10.main.dw10_t00 k ON k.id = j.tenant_id JOIN dw11.main.dw11_t00 l ON l.id = k.tenant_id WHERE a.tenant_id = 4242;
SELECT a.id, j.region FROM dw10.main.dw10_t01 a JOIN dw11.main.dw11_t01 b ON b.id = a.tenant_id JOIN dw12.main.dw12_t01 c ON c.id = b.tenant_id JOIN dw13.main.dw13_t01 d ON d.id = c.tenant_id JOIN dw14.main.dw14_t01 e ON e.id = d.tenant_id JOIN dw15.main.dw15_t01 f ON f.id = e.tenant_id JOIN dw16.main.dw16_t01 g ON g.id = f.tenant_id JOIN dw17.main.dw17_t01 h ON h.id = g.tenant_id JOIN dw18.main.dw18_t01 i ON i.id = h.tenant_id JOIN dw19.main.dw19_t01 j ON j.id = i.tenant_id WHERE j.status = 'active';
SELECT a.region, COUNT(*) AS hits, SUM(h.amount) AS gross FROM dw02.main.dw02_t02 a JOIN dw03.main.dw03_t02 b ON b.id = a.tenant_id JOIN dw04.main.dw04_t02 c ON c.id = b.tenant_id JOIN dw05.main.dw05_t02 d ON d.id = c.tenant_id JOIN dw06.main.dw06_t02 e ON e.id = d.tenant_id JOIN dw07.main.dw07_t02 f ON f.id = e.tenant_id JOIN dw08.main.dw08_t02 g ON g.id = f.tenant_id JOIN dw09.main.dw09_t02 h ON h.id = g.tenant_id GROUP BY a.region ORDER BY gross DESC;
SELECT id, amount FROM dw03.main.dw03_t07 WHERE id = 918273;
SELECT id, tenant_id, amount FROM dw05.main.dw05_t12 WHERE tenant_id = 777;
SELECT a.region, COUNT(*) AS hits, SUM(f.amount) AS gross FROM dw12.main.dw12_t03 a JOIN dw13.main.dw13_t03 b ON b.id = a.tenant_id JOIN dw14.main.dw14_t03 c ON c.id = b.tenant_id JOIN dw15.main.dw15_t03 d ON d.id = c.tenant_id JOIN dw16.main.dw16_t03 e ON e.id = d.tenant_id JOIN dw17.main.dw17_t03 f ON f.id = e.tenant_id GROUP BY a.region ORDER BY hits DESC;
SELECT a.id, e.amount FROM dw00.main.dw00_t04 a JOIN dw01.main.dw01_t04 b ON b.id = a.tenant_id JOIN dw02.main.dw02_t04 c ON c.id = b.tenant_id JOIN dw03.main.dw03_t04 d ON d.id = c.tenant_id JOIN dw04.main.dw04_t04 e ON e.id = d.tenant_id WHERE YEAR(a.created_at) = 2026;
SELECT a.id, d.status FROM dw06.main.dw06_t05 a JOIN dw07.main.dw07_t05 b ON b.id = a.tenant_id JOIN dw08.main.dw08_t05 c ON c.id = b.tenant_id JOIN dw09.main.dw09_t05 d ON d.id = c.tenant_id WHERE LOWER(a.status) = 'active';
SELECT a.id, i.region FROM dw09.main.dw09_t06 a JOIN dw10.main.dw10_t06 b ON b.id = a.tenant_id JOIN dw11.main.dw11_t06 c ON c.id = b.tenant_id JOIN dw12.main.dw12_t06 d ON d.id = c.tenant_id JOIN dw13.main.dw13_t06 e ON e.id = d.tenant_id JOIN dw14.main.dw14_t06 f ON f.id = e.tenant_id JOIN dw15.main.dw15_t06 g ON g.id = f.tenant_id JOIN dw16.main.dw16_t06 h ON h.id = g.tenant_id JOIN dw17.main.dw17_t06 i ON i.id = h.tenant_id WHERE i.status = 'active';
SELECT a.region, COUNT(*) AS hits, SUM(g.amount) AS gross FROM dw04.main.dw04_t07 a JOIN dw05.main.dw05_t07 b ON b.id = a.tenant_id JOIN dw06.main.dw06_t07 c ON c.id = b.tenant_id JOIN dw07.main.dw07_t07 d ON d.id = c.tenant_id JOIN dw08.main.dw08_t07 e ON e.id = d.tenant_id JOIN dw09.main.dw09_t07 f ON f.id = e.tenant_id JOIN dw10.main.dw10_t07 g ON g.id = f.tenant_id GROUP BY a.region ORDER BY gross DESC;
SELECT a.id, j.tenant_id FROM dw05.main.dw05_t08 a JOIN dw06.main.dw06_t08 b ON b.id = a.tenant_id JOIN dw07.main.dw07_t08 c ON c.id = b.tenant_id JOIN dw08.main.dw08_t08 d ON d.id = c.tenant_id JOIN dw09.main.dw09_t08 e ON e.id = d.tenant_id JOIN dw10.main.dw10_t08 f ON f.id = e.tenant_id JOIN dw11.main.dw11_t08 g ON g.id = f.tenant_id JOIN dw12.main.dw12_t08 h ON h.id = g.tenant_id JOIN dw13.main.dw13_t08 i ON i.id = h.tenant_id JOIN dw14.main.dw14_t08 j ON j.id = i.tenant_id WHERE a.tenant_id = 2026;
SELECT a.region, COUNT(*) AS hits, SUM(h.amount) AS gross FROM dw11.main.dw11_t09 a JOIN dw12.main.dw12_t09 b ON b.id = a.tenant_id JOIN dw13.main.dw13_t09 c ON c.id = b.tenant_id JOIN dw14.main.dw14_t09 d ON d.id = c.tenant_id JOIN dw15.main.dw15_t09 e ON e.id = d.tenant_id JOIN dw16.main.dw16_t09 f ON f.id = e.tenant_id JOIN dw17.main.dw17_t09 g ON g.id = f.tenant_id JOIN dw18.main.dw18_t09 h ON h.id = g.tenant_id GROUP BY a.region ORDER BY gross DESC;
`

func duckDBFederation(t *testing.T) Request {
	t.Helper()
	raw, err := os.ReadFile("../../../web/static/presets/duckdb_20db_800tables.json")
	if err != nil {
		t.Fatalf("read preset: %v", err)
	}
	var preset struct {
		Databases []Database `json:"databases"`
	}
	if err := json.Unmarshal(raw, &preset); err != nil {
		t.Fatalf("parse preset: %v", err)
	}
	statements := catalog.SplitStatements(duckDBBatchSQL)
	req := Request{Databases: preset.Databases, DefaultDatabase: "dw00"}
	for _, sql := range statements {
		req.Statements = append(req.Statements, Statement{SQL: sql})
	}
	return req
}

// TestDuckDBFederationBatchClassifiesAntipatterns locks the exact 12-query
// batch out of FULL_SCAN_OPTIMAL. Only a GROUP BY that uses every joined table
// is a genuine full scan; the chain queries and selective lookups are not.
func TestDuckDBFederationBatchClassifiesAntipatterns(t *testing.T) {
	resp := run(t, duckDBFederation(t))
	if len(resp.Statements) != 12 {
		t.Fatalf("got %d statements, want 12", len(resp.Statements))
	}
	want := []string{
		planner.BottleneckRedundantJoin, // 0
		planner.BottleneckRedundantJoin, // 1
		planner.BottleneckRedundantJoin, // 2
		planner.BottleneckMissingIndex,  // 3 point id
		planner.BottleneckMissingIndex,  // 4 point tenant
		planner.BottleneckRedundantJoin, // 5
		planner.BottleneckNonSargable,   // 6 YEAR(...)
		planner.BottleneckNonSargable,   // 7 LOWER(...)
		planner.BottleneckRedundantJoin, // 8
		planner.BottleneckRedundantJoin, // 9
		planner.BottleneckRedundantJoin, // 10
		planner.BottleneckRedundantJoin, // 11
	}
	for i, result := range resp.Statements {
		if result.Error != "" {
			t.Fatalf("statement %d failed: %s", i, result.Error)
		}
		if result.Bottleneck != want[i] {
			t.Fatalf("statement %d bottleneck = %q, want %q (features %v)",
				i, result.Bottleneck, want[i], result.Features)
		}
		if result.Bottleneck == planner.BottleneckFullScanOptimal {
			t.Fatalf("statement %d was falsely called FULL_SCAN_OPTIMAL", i)
		}
	}
}

func TestDuckDBGenuineAggregationStaysFullScanOptimal(t *testing.T) {
	req := duckDBFederation(t)
	req.Statements = []Statement{{SQL: `SELECT a.region, COUNT(*) AS hits, SUM(b.amount) AS gross
FROM dw00.main.dw00_t00 a
JOIN dw01.main.dw01_t00 b ON b.id = a.tenant_id
GROUP BY a.region ORDER BY SUM(b.amount) DESC`}}
	resp := run(t, req)
	summary := summaryFor(t, resp, 0)
	if summary.Bottleneck != planner.BottleneckFullScanOptimal {
		t.Fatalf("bottleneck = %q (%q), want FULL_SCAN_OPTIMAL",
			summary.Bottleneck, summary.BottleneckDetail)
	}
}

func TestDuckDBThreePartLookupUsesCatalogStats(t *testing.T) {
	req := duckDBFederation(t)
	// tenant_id is unindexed, so the plan must read the 5M-row table rather
	// than an empty default catalog.
	req.Statements = []Statement{{SQL: `SELECT id, tenant_id, amount FROM dw05.main.dw05_t12 WHERE tenant_id = 777`}}
	resp := run(t, req)
	statement := resp.Statements[0]
	if statement.Error != "" {
		t.Fatalf("statement failed: %s", statement.Error)
	}
	if statement.CostBefore < 100_000 {
		t.Fatalf("3-part table fell back to default stats: cost=%v features=%v",
			statement.CostBefore, statement.Features)
	}
	if statement.Bottleneck != planner.BottleneckMissingIndex {
		t.Fatalf("bottleneck = %q, want %q", statement.Bottleneck, planner.BottleneckMissingIndex)
	}
	if len(statement.Features) == 0 || statement.Features[0] != "dialect:duckdb" {
		t.Fatalf("features = %v", statement.Features)
	}
}
