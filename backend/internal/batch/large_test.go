package batch

import (
	"fmt"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// heavyJoin is the 12-relation query the opt-in DuckDB fixture uses. The
// planner must resolve it without materialising a row.
const heavyJoin = `SELECT t0.id
FROM dw000.main.dw000_t00 t0
JOIN dw000.main.dw000_t01 t1 ON t1.id = t0.tenant_id
JOIN dw000.main.dw000_t02 t2 ON t2.id = t1.tenant_id
JOIN dw000.main.dw000_t03 t3 ON t3.id = t2.tenant_id
JOIN dw000.main.dw000_t04 t4 ON t4.id = t3.tenant_id
JOIN dw000.main.dw000_t05 t5 ON t5.id = t4.tenant_id
JOIN dw000.main.dw000_t06 t6 ON t6.id = t5.tenant_id
JOIN dw000.main.dw000_t07 t7 ON t7.id = t6.tenant_id
JOIN dw000.main.dw000_t08 t8 ON t8.id = t7.tenant_id
JOIN dw000.main.dw000_t09 t9 ON t9.id = t8.tenant_id
JOIN dw000.main.dw000_t10 t10 ON t10.id = t9.tenant_id
JOIN dw000.main.dw000_t11 t11 ON t11.id = t10.tenant_id
WHERE t0.tenant_id = 42`

func heavyTable(name string) catalog.Table {
	return catalog.Table{
		Name: name, Rows: 1_000_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 1_000_000, Indexed: true, Type: "bigint"},
			{Name: "tenant_id", Distinct: 250_000, Type: "bigint"},
			{Name: "created_at", Distinct: 365, Type: "timestamp"},
			{Name: "amount", Distinct: 10_000, Type: "decimal"},
		},
	}
}

func heavyTables() []catalog.Table {
	tables := make([]catalog.Table, 0, 2_002)
	for database := 0; database < 200; database++ {
		count := 10
		if database == 0 {
			count = 12
		}
		for index := 0; index < count; index++ {
			tables = append(tables, heavyTable(fmt.Sprintf("dw%03d_t%02d", database, index)))
		}
	}
	return tables
}

// TestAnalyzeTwoHundredDatabases proves the raised database limit and the
// 12-relation join in one batch, without touching the 250-table assumption.
func TestAnalyzeTwoHundredDatabases(t *testing.T) {
	databases := make([]Database, 0, 200)
	base := heavyTables()
	at := 0
	for database := 0; database < 200; database++ {
		count := 10
		if database == 0 {
			count = 12
		}
		databases = append(databases, Database{
			Name:    fmt.Sprintf("dw%03d", database),
			Dialect: "duckdb",
			Schemas: []Schema{{Name: "main", Tables: append([]catalog.Table{}, base[at:at+count]...)}},
		})
		at += count
	}

	response, trace, err := Analyze(Request{
		Databases:       databases,
		DefaultDatabase: "dw000",
		Statements:      []Statement{{SQL: heavyJoin}},
	})
	if err != nil {
		t.Fatalf("analyze 200 databases: %v", err)
	}
	if trace.Statements != 1 || len(response.TopSummaries) != 1 {
		t.Fatalf("want one statement/summary, got %+v", response)
	}
	if response.Statements[0].Error != "" {
		t.Fatalf("heavy join failed: %s", response.Statements[0].Error)
	}
	if response.TopSummaries[0].Bottleneck == "" {
		t.Fatal("heavy join produced no bottleneck")
	}
}

// TestAnalyzeAliasedHeavyCatalog proves the browser's collapsed batch shape:
// one database/schema carrying the base names plus the browser's qualified
// aliases. This is the 200-db / 2,002-table fixture after withQualifiedAliases.
func TestAnalyzeAliasedHeavyCatalog(t *testing.T) {
	tables := make([]catalog.Table, 0, 6_006)
	for _, table := range heavyTables() {
		database := table.Name[:5]
		tables = append(tables,
			table,
			catalog.Table{Name: "main." + table.Name, Rows: table.Rows, PageSize: table.PageSize, Columns: table.Columns, Indexes: table.Indexes},
			catalog.Table{Name: database + ".main." + table.Name, Rows: table.Rows, PageSize: table.PageSize, Columns: table.Columns, Indexes: table.Indexes},
		)
	}

	response, _, err := Analyze(Request{
		Databases: []Database{{
			Name:    "dalangs",
			Dialect: "duckdb",
			Schemas: []Schema{{Name: "public", Tables: tables}},
		}},
		Statements: []Statement{{SQL: heavyJoin}},
	})
	if err != nil {
		t.Fatalf("analyze aliased heavy catalog: %v", err)
	}
	if len(response.TopSummaries) != 1 {
		t.Fatalf("want one summary, got %+v", response)
	}
	if response.Statements[0].Error != "" {
		t.Fatalf("aliased heavy join failed: %s", response.Statements[0].Error)
	}
	if response.TopSummaries[0].DetectedDialect != "duckdb" {
		t.Fatalf("want duckdb profile, got %q", response.TopSummaries[0].DetectedDialect)
	}
}
