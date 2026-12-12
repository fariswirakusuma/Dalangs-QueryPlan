package planner

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func TestCorrelatedRewriteOptions(t *testing.T) {
	sql := `SELECT o.id, (SELECT COUNT(*) FROM items i WHERE i.order_id = o.id) AS n FROM orders o`
	res, err := Analyze(sql, rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(res.RewriteOptions) != 2 {
		t.Fatalf("options = %+v, want safe + advanced", res.RewriteOptions)
	}
	safe, advanced := res.RewriteOptions[0], res.RewriteOptions[1]
	if safe.Kind != "safe" || !strings.Contains(safe.SQL, "LEFT JOIN") {
		t.Fatalf("safe option = %+v", safe)
	}
	if advanced.Kind != "advanced" || !strings.Contains(advanced.SQL, "AS MATERIALIZED") {
		t.Fatalf("advanced option = %+v", advanced)
	}
}

func TestRedundantJoinRewriteOptionsKeepSafeNote(t *testing.T) {
	res, err := Analyze(`SELECT a.id FROM a JOIN b ON b.id = a.k JOIN c ON c.id = b.k`,
		chainCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(res.RewriteOptions) != 2 {
		t.Fatalf("options = %+v", res.RewriteOptions)
	}
	if !strings.Contains(res.RewriteOptions[0].Note, "PK/UNIQUE") ||
		!strings.Contains(res.RewriteOptions[0].Note, "FK") {
		t.Fatalf("safe option does not name the constraint proof: %+v", res.RewriteOptions[0])
	}
	if res.RewriteOptions[1].Kind != "advanced" || res.RewriteOptions[1].Note == "" {
		t.Fatalf("advanced option missing: %+v", res.RewriteOptions[1])
	}
}

func TestNonSargableRewriteOptions(t *testing.T) {
	res, err := Analyze(`SELECT id FROM orders WHERE YEAR(order_date) = 2026`, rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(res.RewriteOptions) != 2 {
		t.Fatalf("options = %+v", res.RewriteOptions)
	}
	if !strings.Contains(res.RewriteOptions[0].SQL, "CREATE INDEX") ||
		!strings.Contains(strings.ToUpper(res.RewriteOptions[0].SQL), "YEAR(") {
		t.Fatalf("safe expression index missing: %+v", res.RewriteOptions[0])
	}
	if !strings.Contains(res.RewriteOptions[1].SQL, ">= '2026-01-01'") {
		t.Fatalf("advanced range missing: %+v", res.RewriteOptions[1])
	}
}

func TestRepeatedRewriteOptionsMaterialize(t *testing.T) {
	res, err := Analyze(`WITH v AS (SELECT id, n FROM items) SELECT id FROM v WHERE n > (SELECT AVG(n) FROM v)`,
		rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(res.RewriteOptions) != 2 || !strings.Contains(res.RewriteOptions[0].SQL, "AS MATERIALIZED") {
		t.Fatalf("options = %+v", res.RewriteOptions)
	}
}

func TestUpsertRewriteOptions(t *testing.T) {
	sql := `INSERT INTO orders (id, status) VALUES (1, 'x') ON CONFLICT (id) DO UPDATE SET status = EXCLUDED.status;`
	opts := RewriteWriteOptions(sql, cost.DialectPostgres)
	if len(opts) != 2 {
		t.Fatalf("options = %+v", opts)
	}
	if !strings.Contains(opts[0].SQL, "IS DISTINCT FROM EXCLUDED") {
		t.Fatalf("safe guard missing: %+v", opts[0])
	}
	if !strings.Contains(opts[1].SQL, "RETURNING") {
		t.Fatalf("advanced audit draft missing: %+v", opts[1])
	}
}
