package batch

import (
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func presetCol(name string, distinct int, typ string) catalog.Column {
	return catalog.Column{Name: name, Distinct: distinct, Type: typ}
}

func preset(t *testing.T, dialect string, sql string, tables ...catalog.Table) PlanSummary {
	t.Helper()
	resp := run(t, Request{Databases: []Database{{
		Name: "app", Dialect: dialect,
		Schemas: []Schema{{Name: "public", Tables: tables}},
	}}, Statements: []Statement{{SQL: sql}}})
	if resp.Statements[0].Error != "" {
		t.Fatalf("statement failed: %s", resp.Statements[0].Error)
	}
	if len(resp.TopSummaries) != 1 {
		t.Fatalf("want one summary, got %+v", resp.TopSummaries)
	}
	return resp.TopSummaries[0]
}

// The five dialect presets must land on five different outcomes; a preset bar
// that only ever shows MISSING_INDEX is the bug this test locks out.
func TestDialectPresetsReportTheirOwnBottleneck(t *testing.T) {
	pg := preset(t, "postgres",
		"SELECT e.id, e.grade, c.code, s.campus_id FROM enrollments e JOIN courses c ON e.course_id = c.id "+
			"JOIN students s ON e.student_id = s.id WHERE e.course_id = 4242 AND e.enrolled_at >= '2026-01-01'",
		presetTableWith("enrollments", 480_000_000,
			presetCol("id", 480_000_000, "bigint"),
			presetCol("course_id", 120_000, "bigint"),
			presetCol("student_id", 6_000_000, "bigint"),
			presetCol("enrolled_at", 400_000_000, "timestamptz"),
			presetCol("grade", 12, "smallint"),
			presetCol("meta", 400_000_000, "jsonb")),
		presetTableWith("courses", 120_000,
			presetCol("id", 120_000, "bigint"),
			presetCol("code", 120_000, "text")),
		presetTableWith("students", 6_000_000,
			presetCol("id", 6_000_000, "bigint"),
			presetCol("campus_id", 40, "int")),
	)
	if pg.Bottleneck != "MISSING_INDEX" || pg.DetectedDialect != "postgres" {
		t.Fatalf("postgres preset: %+v", pg)
	}
	if len(pg.RecommendedDDL) == 0 {
		t.Fatal("postgres preset should export DDL")
	}

	mysql := preset(t, "mysql",
		"SELECT `l`.`id`, `l`.`sku_id`, `p`.`sku` FROM `order_lines` `l` JOIN `products` `p` ON `l`.`sku_id` = `p`.`id` "+
			"WHERE `l`.`sku_id` = 99123 AND `l`.`created_at` >= '2026-01-01'",
		presetTableWith("orders", 60_000_000,
			presetCol("id", 60_000_000, "bigint unsigned"),
			presetCol("customer_id", 6_000_000, "bigint unsigned"),
			presetCol("status", 6, "varchar")),
		presetTableWith("order_lines", 750_000_000,
			presetCol("id", 750_000_000, "bigint unsigned"),
			presetCol("order_id", 60_000_000, "bigint unsigned"),
			presetCol("sku_id", 2_000_000, "bigint unsigned"),
			presetCol("created_at", 500_000_000, "datetime")),
		presetTableWith("products", 2_000_000,
			presetCol("id", 2_000_000, "bigint unsigned"),
			presetCol("sku", 2_000_000, "varchar")),
	)
	if mysql.Bottleneck != "MISSING_INDEX" || mysql.DetectedDialect != "mysql" {
		t.Fatalf("mysql preset: %+v", mysql)
	}
	for _, ddl := range mysql.RecommendedDDL {
		if containsWord(ddl, "INCLUDE") {
			t.Fatalf("InnoDB has no INCLUDE: %q", ddl)
		}
	}

	duck := preset(t, "duckdb",
		"SELECT region, channel, COUNT(*) AS events, SUM(amount_cents) AS gross FROM fact_events "+
			"WHERE status = 'paid' AND event_ts >= '2026-01-01' GROUP BY region, channel",
		presetTableWith("fact_events", 2_400_000_000,
			presetCol("event_id", 2_400_000_000, "hugeint"),
			presetCol("region", 40, "varchar"),
			presetCol("channel", 12, "varchar"),
			presetCol("status", 3, "varchar"),
			presetCol("amount_cents", 900_000_000, "bigint"),
			presetCol("event_ts", 2_000_000_000, "timestamp")),
	)
	if duck.Bottleneck != "FULL_SCAN_OPTIMAL" || duck.DetectedDialect != "duckdb" {
		t.Fatalf("duckdb preset: %+v", duck)
	}
	if len(duck.RecommendedDDL) != 0 {
		t.Fatalf("DuckDB must emit zero index recommendations: %+v", duck.RecommendedDDL)
	}

	heavy := presetTableWith("sensor_readings", 900_000_000,
		presetCol("id", 900_000_000, "integer"),
		presetCol("device_id", 250_000, "integer"),
		presetCol("status", 8, "text"),
		presetCol("value", 800_000_000, "real"),
		presetCol("recorded_at", 900_000_000, "text"))
	heavy.WriteRatePerSec = 18_000
	sqlite := preset(t, "sqlite",
		"SELECT id, value, recorded_at FROM sensor_readings WHERE status = 'warning'", heavy)
	if sqlite.Bottleneck != "WRITE_AMPLIFICATION_REJECT" || sqlite.DetectedDialect != "sqlite" {
		t.Fatalf("sqlite preset: %+v", sqlite)
	}
	if len(sqlite.RecommendedDDL) != 0 {
		t.Fatalf("write-heavy log must not export an index: %+v", sqlite.RecommendedDDL)
	}

	tsql := preset(t, "tsql",
		"SELECT [id], [customer_id], [total_cents] FROM [orders] WHERE YEAR([order_date]) = 2026 AND [status] = 'OPEN'",
		presetTableWith("orders", 1_800_000_000,
			presetCol("id", 1_800_000_000, "bigint"),
			presetCol("customer_id", 90_000_000, "bigint"),
			presetCol("order_date", 4_000, "date"),
			presetCol("status", 8, "nvarchar"),
			presetCol("total_cents", 900_000_000, "bigint")),
	)
	if tsql.Bottleneck != "NON_SARGABLE_PREDICATE" || tsql.DetectedDialect != "tsql" {
		t.Fatalf("tsql preset: %+v", tsql)
	}
	if !containsWord(tsql.BottleneckDetail, ">= '2026-01-01'") {
		t.Fatalf("rewrite advice missing: %q", tsql.BottleneckDetail)
	}
}

func presetTableWith(name string, rows int, cols ...catalog.Column) catalog.Table {
	return catalog.Table{Name: name, Rows: rows, PageSize: 8192, Columns: cols}
}

func containsWord(text, want string) bool {
	for i := 0; i+len(want) <= len(text); i++ {
		if text[i:i+len(want)] == want {
			return true
		}
	}
	return false
}
