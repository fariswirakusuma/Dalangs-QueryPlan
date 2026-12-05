package planner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func TestDetectDialectFromSyntaxCues(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		ddl  string
		want string
	}{
		{
			name: "postgresql",
			ddl: "CREATE TABLE users (id BIGSERIAL PRIMARY KEY, meta JSONB NOT NULL, " +
				"seen_at TIMESTAMPTZ); CREATE INDEX ix_users_meta ON users USING GIN (meta);",
			want: "postgres",
		},
		{
			name: "mysql innodb",
			ddl: "CREATE TABLE `orders` (`id` BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, " +
				"`created_at` DATETIME NOT NULL) ENGINE=InnoDB;",
			want: "mysql",
		},
		{
			name: "duckdb",
			sql:  "SELECT region, SUM(amount) FROM fact_events QUALIFY SUM(amount) > 0",
			ddl: "CREATE TABLE fact_events (amount HUGEINT, payload STRUCT(a INT)); " +
				"COPY fact_events TO 'events.parquet';",
			want: "duckdb",
		},
		{
			name: "sqlite",
			ddl: "CREATE TABLE sensor_log (id INTEGER PRIMARY KEY AUTOINCREMENT, status TEXT, " +
				"value REAL) WITHOUT ROWID;",
			want: "sqlite",
		},
		{
			name: "sql server",
			sql:  "SELECT TOP 10 [id] FROM [orders] WHERE [note] = N'x'",
			ddl:  "CREATE TABLE [orders] ([id] INT IDENTITY(1,1) PRIMARY KEY, [note] NVARCHAR(80));",
			want: "tsql",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectDialect(tc.sql, tc.ddl, "")
			if got.Name != tc.want {
				t.Fatalf("dialect = %q, want %q (cues %v)", got.Name, tc.want, got.Cues)
			}
			if got.Confidence <= 0 || got.Confidence > 1 {
				t.Fatalf("confidence %.2f outside (0,1]", got.Confidence)
			}
			if len(got.Cues) == 0 {
				t.Fatal("detection must name the cues it used")
			}
		})
	}
}

func TestDetectDialectFromRealWorldFixtures(t *testing.T) {
	cases := []struct {
		file string
		want string
	}{
		{"mysql_restaurant_schema.sql", "mysql"},
		{"duckdb_star_schema.sql", "duckdb"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "catalog", "testdata", tc.file))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			got := DetectDialect("", string(raw), "")
			if got.Name != tc.want {
				t.Fatalf("dialect = %q, want %q (cues %v)", got.Name, tc.want, got.Cues)
			}
		})
	}
}

func TestDetectDialectExplicitOverrideWins(t *testing.T) {
	got := DetectDialect("SELECT 1", "CREATE TABLE `t` (`id` INT)", "postgres")
	if got.Name != "postgres" || got.Confidence != 1 {
		t.Fatalf("override ignored: %+v", got)
	}
	if len(got.Cues) != 1 || !strings.Contains(got.Cues[0], "explicit") {
		t.Fatalf("override cue missing: %v", got.Cues)
	}
}

func TestAnalyzeReportsDeclaredDialectAndTypes(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{{
		Name: "users", Rows: 1000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 1000, Type: "bigint"},
			{Name: "meta", Distinct: 900, Type: "jsonb"},
		},
	}}}
	res, err := Analyze("SELECT id FROM users WHERE meta = 'x'", cat, Options{})
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if res.Dialect.Name != "postgres" {
		t.Fatalf("jsonb should detect postgres, got %+v", res.Dialect)
	}
}

func presetCatalog(tables ...catalog.Table) catalog.Catalog {
	return catalog.Catalog{Tables: tables}
}

func presetTable(name string, rows int, cols ...catalog.Column) catalog.Table {
	return catalog.Table{Name: name, Rows: rows, PageSize: 8192, Columns: cols}
}

// The published presets must parse: a dialect preset that fails the lexer is
// a demo that never runs, regardless of how good its statistics are.
func TestPresetQueriesAnalyze(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		cat  catalog.Catalog
	}{
		{
			name: "postgres oltp join",
			sql: "SELECT e.id, e.grade, c.code FROM enrollments e JOIN courses c ON e.course_id = c.id " +
				"JOIN students s ON e.student_id = s.id WHERE e.course_id = 4242 AND e.enrolled_at >= '2026-01-01'",
			cat: presetCatalog(
				presetTable("enrollments", 480_000_000,
					catalog.Column{Name: "id", Distinct: 480_000_000},
					catalog.Column{Name: "course_id", Distinct: 120_000},
					catalog.Column{Name: "student_id", Distinct: 6_000_000},
					catalog.Column{Name: "enrolled_at", Distinct: 400_000_000, Type: "timestamptz"},
					catalog.Column{Name: "grade", Distinct: 12},
					catalog.Column{Name: "meta", Distinct: 400_000_000, Type: "jsonb"}),
				presetTable("courses", 120_000,
					catalog.Column{Name: "id", Distinct: 120_000},
					catalog.Column{Name: "code", Distinct: 120_000}),
				presetTable("students", 6_000_000,
					catalog.Column{Name: "id", Distinct: 6_000_000},
					catalog.Column{Name: "campus_id", Distinct: 40}),
			),
		},
		{
			name: "mysql innodb join",
			sql: "SELECT `l`.`id`, `l`.`sku_id`, `p`.`sku` FROM `order_lines` `l` JOIN `products` `p` " +
				"ON `l`.`sku_id` = `p`.`id` WHERE `l`.`sku_id` = 99123 AND `l`.`created_at` >= '2026-01-01'",
			cat: presetCatalog(
				presetTable("orders", 60_000_000,
					catalog.Column{Name: "id", Distinct: 60_000_000},
					catalog.Column{Name: "customer_id", Distinct: 6_000_000},
					catalog.Column{Name: "status", Distinct: 6, Type: "varchar"}),
				presetTable("order_lines", 750_000_000,
					catalog.Column{Name: "id", Distinct: 750_000_000},
					catalog.Column{Name: "order_id", Distinct: 60_000_000},
					catalog.Column{Name: "sku_id", Distinct: 2_000_000},
					catalog.Column{Name: "created_at", Distinct: 500_000_000, Type: "datetime"}),
				presetTable("products", 2_000_000,
					catalog.Column{Name: "id", Distinct: 2_000_000},
					catalog.Column{Name: "sku", Distinct: 2_000_000}),
			),
		},
		{
			name: "duckdb warehouse aggregation",
			sql: "SELECT region, channel, COUNT(*) AS events, SUM(amount_cents) AS gross FROM fact_events " +
				"WHERE status = 'paid' AND event_ts >= '2026-01-01' GROUP BY region, channel",
			cat: presetCatalog(presetTable("fact_events", 2_400_000_000,
				catalog.Column{Name: "event_id", Distinct: 2_400_000_000, Type: "hugeint"},
				catalog.Column{Name: "region", Distinct: 40, Type: "varchar"},
				catalog.Column{Name: "channel", Distinct: 12, Type: "varchar"},
				catalog.Column{Name: "status", Distinct: 3, Type: "varchar"},
				catalog.Column{Name: "amount_cents", Distinct: 900_000_000},
				catalog.Column{Name: "event_ts", Distinct: 2_000_000_000, Type: "timestamp"})),
		},
		{
			name: "sqlite telemetry",
			sql:  "SELECT id, value, recorded_at FROM sensor_readings WHERE status = 'warning'",
			cat: presetCatalog(presetTable("sensor_readings", 900_000_000,
				catalog.Column{Name: "id", Distinct: 900_000_000, Type: "integer"},
				catalog.Column{Name: "device_id", Distinct: 250_000, Type: "integer"},
				catalog.Column{Name: "status", Distinct: 8, Type: "text"},
				catalog.Column{Name: "value", Distinct: 800_000_000, Type: "real"},
				catalog.Column{Name: "recorded_at", Distinct: 900_000_000, Type: "text"})),
		},
		{
			name: "tsql non sargable",
			sql:  "SELECT [id], [customer_id], [total_cents] FROM [orders] WHERE YEAR([order_date]) = 2026 AND [status] = 'OPEN'",
			cat: presetCatalog(presetTable("orders", 1_800_000_000,
				catalog.Column{Name: "id", Distinct: 1_800_000_000, Type: "bigint"},
				catalog.Column{Name: "customer_id", Distinct: 90_000_000, Type: "bigint"},
				catalog.Column{Name: "order_date", Distinct: 4_000, Type: "date"},
				catalog.Column{Name: "status", Distinct: 8, Type: "nvarchar"},
				catalog.Column{Name: "total_cents", Distinct: 900_000_000, Type: "bigint"})),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Analyze(tc.sql, tc.cat, Options{})
			if err != nil {
				t.Fatalf("preset SQL must analyze: %v", err)
			}
			if res.Dialect.Name == "" {
				t.Fatal("dialect missing from the result")
			}
		})
	}
}

func TestClassifyBottleneckKinds(t *testing.T) {
	cases := []struct {
		name       string
		w          Workload
		want       string
		wantDetail string
	}{
		{
			name: "missing index",
			w: Workload{Dialect: "mysql", Table: "orders", FilterColumn: "customer_id",
				RowCount: 5_000_000, CandidateCount: 2, BestReductionPct: 82.4},
			want:       BottleneckMissingIndex,
			wantDetail: "clustered lookup",
		},
		{
			name: "full scan optimal",
			w: Workload{Dialect: "duckdb", Table: "fact_events", RowCount: 240_000_000,
				CandidateCount: 0, Pages: 190_000},
			want:       BottleneckFullScanOptimal,
			wantDetail: "zone maps",
		},
		{
			name: "write amplification reject",
			w: Workload{Dialect: "sqlite", Table: "sensor_log", FilterColumn: "status",
				RowCount: 12_000_000, WriteRatePerSec: 2400, CandidateCount: 1, BestReductionPct: 12},
			want:       BottleneckWriteAmplification,
			wantDetail: "2400 row changes/s",
		},
		{
			name: "no accepted candidate is a full scan",
			w: Workload{Dialect: "postgres", Table: "orders",
				RowCount: 10_000, CandidateCount: 0, UsesIndex: false},
			want:       BottleneckFullScanOptimal,
			wantDetail: "sequential scan",
		},
		{
			name: "already indexed",
			w: Workload{Dialect: "postgres", Table: "orders", RowCount: 1_000_000,
				CandidateCount: 0, UsesIndex: true},
			want:       BottleneckNone,
			wantDetail: "probes an index",
		},
		{
			name: "non sargable predicate",
			w: Workload{Dialect: "tsql", Table: "orders", FilterColumn: "order_date",
				Sql:      "SELECT [id] FROM [orders] WHERE YEAR([order_date]) = 2026",
				Features: []string{"non_sargable:year(order_date)"}},
			want:       BottleneckNonSargable,
			wantDetail: ">= '2026-01-01'",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, detail := ClassifyBottleneck(tc.w)
			if kind != tc.want {
				t.Fatalf("kind = %q, want %q", kind, tc.want)
			}
			if !strings.Contains(detail, tc.wantDetail) {
				t.Fatalf("detail %q does not mention %q", detail, tc.wantDetail)
			}
		})
	}
}

func TestDetectDialectFromNewCues(t *testing.T) {
	cases := []struct{ name, sql, ddl, want string }{
		{"postgres json/uuid", "", "CREATE TABLE t (id UUID PRIMARY KEY, doc BYTEA, tags JSONB);", "postgres"},
		{"mysql charset", "", "CREATE TABLE t (id INT) DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;", "mysql"},
		{"duckdb group by all", "SELECT region FROM events GROUP BY ALL", "", "duckdb"},
		{"sqlite strict", "", "CREATE TABLE t (id INTEGER PRIMARY KEY) STRICT;", "sqlite"},
		{"tsql datetime2", "", "CREATE TABLE t (id UNIQUEIDENTIFIER PRIMARY KEY, seen DATETIME2);", "tsql"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectDialect(tc.sql, tc.ddl, "")
			if got.Name != tc.want {
				t.Fatalf("dialect = %q, want %q (cues %v)", got.Name, tc.want, got.Cues)
			}
		})
	}
}
