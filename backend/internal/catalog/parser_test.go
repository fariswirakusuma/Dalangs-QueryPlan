package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ddl = `
-- demo schema
CREATE TABLE orders (
  id BIGINT PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  created_at TIMESTAMP,
  total DECIMAL(10,2)
);
CREATE INDEX idx_orders_customer ON orders (customer_id);
CREATE TABLE customers (id BIGINT PRIMARY KEY, country CHAR(2));
`

func TestParseSQL(t *testing.T) {
	cat, err := Parse("sql", "", []byte(ddl))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cat.Tables) != 2 {
		t.Fatalf("want 2 tables, got %d", len(cat.Tables))
	}
	orders, ok := cat.Table("orders")
	if !ok {
		t.Fatal("orders missing")
	}
	if len(orders.Columns) != 4 {
		t.Fatalf("want 4 columns, got %d", len(orders.Columns))
	}
	if got := orders.Indexes; len(got) != 2 || got[1].Name != "idx_orders_customer" {
		t.Fatalf("indexes not parsed: %+v", got)
	}
	if !orders.Columns[0].Indexed {
		t.Fatal("primary key column should be flagged as indexed")
	}
}

func TestParseSQLAlterAddColumn(t *testing.T) {
	src := `
CREATE TABLE refund_requests (
  id BIGINT PRIMARY KEY,
  order_id BIGINT NOT NULL
);
ALTER TABLE refund_requests ADD COLUMN processed_at TIMESTAMPTZ;
ALTER TABLE refund_requests ADD COLUMN IF NOT EXISTS reason TEXT;
ALTER TABLE refund_requests ADD COLUMN "note text" VARCHAR(80);
ALTER TABLE refund_requests ADD COLUMN processed_at TIMESTAMPTZ;
ALTER TABLE refund_requests DROP COLUMN reason;
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	tbl, ok := cat.Table("refund_requests")
	if !ok {
		t.Fatalf("table missing: %+v", cat.Tables)
	}
	if len(tbl.Columns) != 5 {
		t.Fatalf("want 5 columns after additive ALTERs, got %d: %+v", len(tbl.Columns), tbl.Columns)
	}
	for _, name := range []string{"processed_at", "reason", "note text"} {
		if _, ok := tbl.Column(name); !ok {
			t.Fatalf("added column %q missing: %+v", name, tbl.Columns)
		}
	}
	if col, _ := tbl.Column("processed_at"); col.Type != "timestamptz" {
		t.Fatalf("added column type = %q, want timestamptz", col.Type)
	}
	// DROP COLUMN is destructive and must stay unapplied by the schema importer.
	if _, ok := tbl.Column("reason"); !ok {
		t.Fatal("DROP COLUMN must not remove a column during schema import")
	}
}

func TestParseCSVSized(t *testing.T) {
	cat, err := Parse("csv", "skip_log", []byte("user_id,reason\n1,a\n2,b\n3,a\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	tbl := cat.Tables[0]
	if tbl.Rows != 3 {
		t.Fatalf("want 3 rows, got %d", tbl.Rows)
	}
	if tbl.Columns[1].Distinct != 2 {
		t.Fatalf("want 2 distinct reasons, got %d", tbl.Columns[1].Distinct)
	}
}

func TestParseRejectsLargeInput(t *testing.T) {
	if _, err := Parse("sql", "", []byte(strings.Repeat("a", MaxInputBytes+1))); err != ErrTooLarge {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestParseRejectsBadFormatAndEmpty(t *testing.T) {
	if _, err := Parse("yaml", "", []byte("x")); err != ErrFormat {
		t.Fatalf("want ErrFormat, got %v", err)
	}
	if _, err := Parse("sql", "", []byte("   \n")); err != ErrEmpty {
		t.Fatalf("want ErrEmpty, got %v", err)
	}
	// Recognised SQL with no catalog object is permissive: the importer reports
	// zero mounted objects instead of failing the whole file.
	cat, err := Parse("sql", "", []byte("SELECT 1"))
	if err != nil || len(cat.Tables) != 0 {
		t.Fatalf("recognised statement without tables: cat=%+v err=%v", cat, err)
	}
	if _, err := Parse("sql", "", []byte("FROBNICATE t")); err != ErrNoTable {
		t.Fatalf("want ErrNoTable for an unrecognised statement, got %v", err)
	}
}

func TestEnsureIndexIsCopyOnWrite(t *testing.T) {
	base := Table{Name: "t", Rows: 10, Columns: []Column{{Name: "a"}}}
	next := base.EnsureIndex(Index{Name: "idx_a", Columns: []string{"a"}})
	if len(base.Indexes) != 0 {
		t.Fatal("EnsureIndex mutated the source table")
	}
	if len(next.Indexes) != 1 || !next.Columns[0].Indexed {
		t.Fatal("EnsureIndex did not apply")
	}
}

func TestParseSQLQuotedAndSpacedIdentifiers(t *testing.T) {
	src := `
CREATE TABLE "order items" (
  "id" BIGINT PRIMARY KEY,
  "total amount" NUMERIC(10,2) NOT NULL,
  [line no] INT
);
CREATE INDEX "idx order items total" ON "order items" ("total amount");
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	tbl, ok := cat.Table("order items")
	if !ok {
		t.Fatalf("quoted table name not parsed, got %+v", cat.Tables)
	}
	if len(tbl.Columns) != 3 {
		t.Fatalf("want 3 columns, got %d (%+v)", len(tbl.Columns), tbl.Columns)
	}
	if _, ok := tbl.Column("total amount"); !ok {
		t.Fatalf("spaced column lost: %+v", tbl.Columns)
	}
	if _, ok := tbl.Column("line no"); !ok {
		t.Fatalf("bracketed column lost: %+v", tbl.Columns)
	}
	found := false
	for _, idx := range tbl.Indexes {
		if idx.Name == "idx order items total" && len(idx.Columns) == 1 && idx.Columns[0] == "total amount" {
			found = true
		}
	}
	if !found {
		t.Fatalf("index on a spaced column not parsed: %+v", tbl.Indexes)
	}
}

func TestParseSQLDecimalAndComments(t *testing.T) {
	src := `
-- leading comment with comma, and (parens)
CREATE TABLE invoices ( /* inline */ id BIGINT, amount DECIMAL(10,2), note VARCHAR(80) );
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := len(cat.Tables[0].Columns); got != 3 {
		t.Fatalf("DECIMAL(10,2) split wrongly: want 3 columns, got %d", got)
	}
}

func TestParseCSVRejectsUnclosedQuote(t *testing.T) {
	if _, err := Parse("csv", "t", []byte("a,b\n1,\"unclosed\n")); !errors.Is(err, ErrCSVBroken) {
		t.Fatalf("want ErrCSVBroken for an unterminated quote, got %v", err)
	}
}

func TestParseCSVRejectsRaggedRows(t *testing.T) {
	_, err := Parse("csv", "t", []byte("a,b\n1,2,3\n"))
	if !errors.Is(err, ErrCSVRagged) {
		t.Fatalf("want ErrCSVRagged for extra fields, got %v", err)
	}
}

func TestParseCSVAllowsShortRowsAndStripsBOM(t *testing.T) {
	cat, err := Parse("csv", "t", []byte("\xef\xbb\xbfa,b,c\n1,2\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	tbl := cat.Tables[0]
	if tbl.Columns[0].Name != "a" {
		t.Fatalf("BOM leaked into the first column: %q", tbl.Columns[0].Name)
	}
	if tbl.Rows != 1 {
		t.Fatalf("want 1 row, got %d", tbl.Rows)
	}
}

func TestColumnTypeIsCapturedForCastDetection(t *testing.T) {
	cat, err := Parse("sql", "", []byte(`CREATE TABLE t (
		id INTEGER PRIMARY KEY,
		name VARCHAR(20),
		"total amount" NUMERIC(10,2)
	);`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := map[string]string{"id": "integer", "name": "varchar", "total amount": "numeric"}
	for _, col := range cat.Tables[0].Columns {
		if got := col.Type; got != want[col.Name] {
			t.Fatalf("column %q type: want %q, got %q", col.Name, want[col.Name], got)
		}
	}
}

func TestParseCTASInfersColumns(t *testing.T) {
	const star = `
CREATE SCHEMA IF NOT EXISTS mart;
CREATE OR REPLACE TABLE mart.dim_date AS
WITH dates AS (
  SELECT DISTINCT CAST(order_date AS DATE) AS date_key FROM raw.orders
)
SELECT
  date_key,
  EXTRACT(YEAR FROM date_key)::INTEGER AS year,
  CAST(unit_price AS DOUBLE) AS unit_price
FROM dates;
CREATE OR REPLACE TABLE mart.dim_customer AS
SELECT customer_id, full_name FROM raw.customers;
`
	cat, err := Parse("sql", "", []byte(star))
	if err != nil {
		t.Fatalf("parse CTAS: %v", err)
	}
	if len(cat.Tables) != 2 {
		t.Fatalf("want 2 CTAS tables, got %d: %+v", len(cat.Tables), cat.Tables)
	}
	date := cat.Tables[0]
	if date.Name != "dim_date" || len(date.Columns) != 3 {
		t.Fatalf("dim_date shape: %+v", date)
	}
	if date.Columns[1].Name != "year" || date.Columns[1].Type != "integer" {
		t.Fatalf("EXTRACT alias/type: %+v", date.Columns[1])
	}
	if date.Columns[2].Name != "unit_price" || date.Columns[2].Type != "double" {
		t.Fatalf("CAST alias/type: %+v", date.Columns[2])
	}
}

func TestParseCTASInferenceEdgeCases(t *testing.T) {
	cases := []struct {
		name      string
		sql       string
		wantNames map[string][]string // table -> columns in order, "" type means don't care
		wantType  map[string]string   // "table.column" -> type
	}{
		{
			name: "cte inner select does not win",
			sql: `CREATE TABLE cte_out AS
WITH totals AS (SELECT inner_only, id FROM raw.orders)
SELECT o.order_id AS order_id, totals.inner_only AS total
FROM totals JOIN raw.orders o ON o.id = totals.id;`,
			wantNames: map[string][]string{"cte_out": {"order_id", "total"}},
		},
		{
			name: "quoted alias and cast",
			sql: `CREATE TABLE expr_out AS
SELECT a AS "quoted alias", CAST(x AS DOUBLE) AS price FROM raw.t;`,
			wantNames: map[string][]string{"expr_out": {"quoted alias", "price"}},
			wantType:  map[string]string{"expr_out.price": "double"},
		},
		{
			name: "union first select wins",
			sql: `CREATE TABLE union_out AS
SELECT a AS first_col, b AS second_col FROM raw.t1
UNION ALL
SELECT c, d FROM raw.t2;`,
			wantNames: map[string][]string{"union_out": {"first_col", "second_col"}},
		},
		{
			name: "union first arm without from still wins",
			sql: `CREATE TABLE union_const AS
SELECT 1 AS one UNION SELECT x FROM raw.t;`,
			wantNames: map[string][]string{"union_const": {"one"}},
		},
		{
			name: "distinct and all modifiers",
			sql: `CREATE TABLE distinct_out AS SELECT DISTINCT a, b FROM raw.t;
CREATE TABLE all_out AS SELECT ALL c FROM raw.t;`,
			wantNames: map[string][]string{"distinct_out": {"a", "b"}, "all_out": {"c"}},
		},
		{
			name: "star is skipped not invented",
			sql: `CREATE TABLE star_out AS SELECT * FROM raw.t;
CREATE TABLE mixed_out AS SELECT *, id AS real_id FROM raw.t;`,
			wantNames: map[string][]string{"mixed_out": {"real_id"}},
		},
		{
			name: "normal column list still parses",
			sql: `CREATE TABLE IF NOT EXISTS plain_a (id INT PRIMARY KEY, name TEXT);
CREATE OR REPLACE TABLE plain_b (a INT, b DOUBLE);`,
			wantNames: map[string][]string{"plain_a": {"id", "name"}, "plain_b": {"a", "b"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := Parse("sql", "", []byte(tc.sql))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(cat.Tables) != len(tc.wantNames) {
				t.Fatalf("want %d tables, got %d: %+v", len(tc.wantNames), len(cat.Tables), cat.Tables)
			}
			for table, want := range tc.wantNames {
				tbl, ok := cat.Table(table)
				if !ok {
					t.Fatalf("table %q missing: %+v", table, cat.Tables)
				}
				if len(tbl.Columns) != len(want) {
					t.Fatalf("%s: want columns %v, got %+v", table, want, tbl.Columns)
				}
				for i, name := range want {
					if tbl.Columns[i].Name != name {
						t.Fatalf("%s column %d: want %q, got %q", table, i, name, tbl.Columns[i].Name)
					}
				}
			}
			for key, want := range tc.wantType {
				table, column, _ := strings.Cut(key, ".")
				tbl, _ := cat.Table(table)
				col, ok := tbl.Column(column)
				if !ok || col.Type != want {
					t.Fatalf("%s type: want %q, got %+v", key, want, col)
				}
			}
		})
	}
}

func TestParseForeignKeysAndUniqueConstraints(t *testing.T) {
	cat, err := Parse("sql", "", []byte(`
CREATE TABLE customers (customer_id INT PRIMARY KEY, email TEXT UNIQUE);
CREATE TABLE orders (
  order_id INT PRIMARY KEY,
  customer_id INT REFERENCES customers(customer_id),
  code TEXT,
  UNIQUE (code)
);`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	customers, _ := cat.Table("customers")
	emailUnique := false
	for _, idx := range customers.Indexes {
		if idx.Unique && len(idx.Columns) == 1 && idx.Columns[0] == "email" {
			emailUnique = true
		}
	}
	if !emailUnique {
		t.Fatalf("inline UNIQUE was not parsed: %+v", customers.Indexes)
	}
	orders, _ := cat.Table("orders")
	if len(orders.ForeignKeys) != 1 {
		t.Fatalf("foreign keys = %+v, want one", orders.ForeignKeys)
	}
	fk := orders.ForeignKeys[0]
	if len(fk.Columns) != 1 || fk.Columns[0] != "customer_id" ||
		fk.RefTable != "customers" || len(fk.RefColumns) != 1 || fk.RefColumns[0] != "customer_id" {
		t.Fatalf("foreign key = %+v", fk)
	}
	codeUnique := false
	for _, idx := range orders.Indexes {
		if idx.Unique && len(idx.Columns) == 1 && idx.Columns[0] == "code" {
			codeUnique = true
		}
	}
	if !codeUnique {
		t.Fatalf("table-level UNIQUE was not parsed: %+v", orders.Indexes)
	}
}

func TestParseMySQLPrimaryKeyDoesNotDuplicateColumns(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "mysql_restaurant_schema.sql"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	cat, err := Parse("sql", "", raw)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for name, want := range map[string]int{"orders": 9, "order_item": 4} {
		tbl, ok := cat.Table(name)
		if !ok {
			t.Fatalf("table %q missing", name)
		}
		if len(tbl.Columns) != want {
			t.Fatalf("%s: want %d columns (PK must not duplicate), got %d: %+v",
				name, want, len(tbl.Columns), tbl.Columns)
		}
		found := false
		for _, idx := range tbl.Indexes {
			if idx.Name == "pk_"+name {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: primary-key index missing: %+v", name, tbl.Indexes)
		}
	}
	item, _ := cat.Table("order_item")
	pkFound := false
	for _, idx := range item.Indexes {
		if idx.Name == "pk_order_item" && len(idx.Columns) == 2 && idx.Unique &&
			idx.Columns[0] == "order_id" && idx.Columns[1] == "menu_item_id" {
			pkFound = true
		}
	}
	if !pkFound {
		t.Fatalf("order_item: composite primary-key index missing: %+v", item.Indexes)
	}
	orders, _ := cat.Table("orders")
	if col, ok := orders.Column("order_id"); !ok || !col.Indexed {
		t.Fatalf("orders.order_id must stay one indexed column: %+v", orders.Columns)
	}
	for _, name := range []string{"order_id", "menu_item_id"} {
		if col, ok := item.Column(name); !ok || !col.Indexed {
			t.Fatalf("order_item.%s must be indexed: %+v", name, item.Columns)
		}
	}
}

func TestParseRealWorldFixtures(t *testing.T) {
	cases := []struct {
		file      string
		tables    []string
		exactCols map[string]int
		colType   map[string]string
	}{
		{
			file: "mysql_restaurant_schema.sql",
			tables: []string{
				"customer", "payment", "manager", "waiter", "dining",
				"chef", "menu_item", "orders", "order_item",
			},
		},
		{
			file:      "duckdb_star_schema.sql",
			tables:    []string{"dim_date", "dim_customer", "dim_product"},
			exactCols: map[string]int{"dim_date": 7, "dim_customer": 6, "dim_product": 6},
			colType:   map[string]string{"dim_product.unit_price": "double"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			cat, err := Parse("sql", "", raw)
			if err != nil {
				t.Fatalf("parse fixture: %v", err)
			}
			if len(cat.Tables) != len(tc.tables) {
				t.Fatalf("want %d tables, got %d", len(tc.tables), len(cat.Tables))
			}
			for _, name := range tc.tables {
				tbl, ok := cat.Table(name)
				if !ok {
					t.Fatalf("table %q missing: %+v", name, cat.Tables)
				}
				if len(tbl.Columns) == 0 {
					t.Fatalf("table %q parsed with no columns", name)
				}
				if want, ok := tc.exactCols[name]; ok && len(tbl.Columns) != want {
					t.Fatalf("%s: want %d columns, got %d (%+v)", name, want, len(tbl.Columns), tbl.Columns)
				}
			}
			for key, want := range tc.colType {
				table, column, _ := strings.Cut(key, ".")
				tbl, _ := cat.Table(table)
				col, ok := tbl.Column(column)
				if !ok || col.Type != want {
					t.Fatalf("%s type: want %q, got %+v", key, want, col)
				}
			}
		})
	}
}

func TestParseTempAndTemporaryTables(t *testing.T) {
	src := `
CREATE TEMP TABLE scratch (id INT, label TEXT);
CREATE TEMPORARY TABLE scratch_ctas AS SELECT id, label FROM scratch;
CREATE OR REPLACE TEMP TABLE replaced (id INT);
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cat.Tables) != 3 {
		t.Fatalf("want 3 temp tables, got %d (%+v)", len(cat.Tables), cat.Tables)
	}
	if tbl, ok := cat.Table("scratch"); !ok || len(tbl.Columns) != 2 {
		t.Fatalf("CREATE TEMP TABLE columns not parsed: %+v", cat.Tables)
	}
	if tbl, ok := cat.Table("scratch_ctas"); !ok || len(tbl.Columns) != 2 {
		t.Fatalf("CREATE TEMPORARY TABLE AS columns not inferred: %+v", cat.Tables)
	}
	if _, ok := cat.Table("replaced"); !ok {
		t.Fatalf("CREATE OR REPLACE TEMP TABLE not parsed: %+v", cat.Tables)
	}
}

func TestParseViewsAndMaterializedViews(t *testing.T) {
	src := `
CREATE VIEW v AS SELECT id, name AS label FROM users;
CREATE MATERIALIZED VIEW mv (a, b) AS SELECT x, y FROM t;
CREATE OR REPLACE TEMP MATERIALIZED VIEW mv2 AS SELECT CAST(x AS INTEGER) AS n FROM t;
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cat.Tables) != 3 {
		t.Fatalf("want 3 views, got %d (%+v)", len(cat.Tables), cat.Tables)
	}
	v, ok := cat.Table("v")
	if !ok || len(v.Columns) != 2 || v.Columns[1].Name != "label" {
		t.Fatalf("view columns not inferred: %+v", v)
	}
	mv, ok := cat.Table("mv")
	if !ok || len(mv.Columns) != 2 || mv.Columns[0].Name != "a" || mv.Columns[1].Name != "b" {
		t.Fatalf("materialized view column list lost: %+v", mv)
	}
	mv2, ok := cat.Table("mv2")
	if !ok || len(mv2.Columns) != 1 || mv2.Columns[0].Name != "n" || mv2.Columns[0].Type != "integer" {
		t.Fatalf("materialized view CTAS inference lost: %+v", mv2)
	}
	if len(v.Indexes) != 0 {
		t.Fatalf("views must carry no indexes: %+v", v.Indexes)
	}
}

func TestParseSQLRowsDirective(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		table string
		want  int
	}{
		{
			name: "directive applies to the next table",
			src: `
-- rows: 500000000
CREATE TABLE orders (id BIGINT PRIMARY KEY);
`,
			table: "orders",
			want:  500000000,
		},
		{
			name: "blank lines and comments do not break the directive",
			src: `
-- ROWS: 42

-- a note about the table

CREATE TABLE customers (id BIGINT);
`,
			table: "customers",
			want:  42,
		},
		{
			name:  "no directive keeps the default",
			src:   `CREATE TABLE plain (id BIGINT);`,
			table: "plain",
			want:  DefaultRows,
		},
		{
			name: "directive before a view does not leak to a later table",
			src: `
-- rows: 999
CREATE VIEW v AS SELECT id FROM t;
CREATE TABLE after_view (id BIGINT);
`,
			table: "after_view",
			want:  DefaultRows,
		},
		{
			name: "directive before a non-table statement is discarded",
			src: `
-- rows: 7
SELECT 1;
CREATE TABLE after_select (id BIGINT);
`,
			table: "after_select",
			want:  DefaultRows,
		},
		{
			name: "invalid directive falls back",
			src: `
-- rows: lots
CREATE TABLE bad_words (id BIGINT);
-- rows: 0
CREATE TABLE zero_rows (id BIGINT);
-- rows: 99999999999999999999
CREATE TABLE overflow_rows (id BIGINT);
`,
			table: "bad_words",
			want:  DefaultRows,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := Parse("sql", "", []byte(tc.src))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			tbl, ok := cat.Table(tc.table)
			if !ok {
				t.Fatalf("table %q missing: %+v", tc.table, cat.Tables)
			}
			if tbl.Rows != tc.want {
				t.Fatalf("%s rows: want %d, got %d", tc.table, tc.want, tbl.Rows)
			}
			if tbl.PageSize != 8192 {
				t.Fatalf("%s page size changed: %d", tc.table, tbl.PageSize)
			}
		})
	}
}

// An ignored directive is still consumed by its own statement, so it must not
// fall through to a later table.
func TestParseSQLInvalidRowsDirectiveDoesNotLeak(t *testing.T) {
	src := `
-- rows: 0
CREATE TABLE zero_rows (id BIGINT);
-- rows: 99999999999999999999
CREATE TABLE overflow_rows (id BIGINT);
CREATE TABLE plain (id BIGINT);
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, name := range []string{"zero_rows", "overflow_rows", "plain"} {
		tbl, ok := cat.Table(name)
		if !ok || tbl.Rows != DefaultRows {
			t.Fatalf("%s: want DefaultRows, got %+v", name, tbl)
		}
	}
}

func TestParseScriptWithViewAndManipulation(t *testing.T) {
	src := `
CREATE VIEW v AS SELECT id FROM t;
UPDATE t SET id = 1 WHERE id = 2;
DELETE FROM t WHERE id = 3;
MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET id = 1;
`
	cat, err := Parse("sql", "", []byte(src))
	if err != nil {
		t.Fatalf("view + manipulation must not error: %v", err)
	}
	if len(cat.Tables) != 1 || cat.Tables[0].Name != "v" {
		t.Fatalf("only the view should mount: %+v", cat.Tables)
	}
}

func TestParseRecognisedStatementsWithoutObjects(t *testing.T) {
	for _, src := range []string{
		"GRANT SELECT ON t TO analyst",
		"REVOKE SELECT ON t FROM analyst",
		"COMMENT ON TABLE t IS 'note'",
		"VACUUM t",
		"ANALYZE t",
		"REFRESH MATERIALIZED VIEW v",
		"DROP VIEW v",
	} {
		cat, err := Parse("sql", "", []byte(src))
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if len(cat.Tables) != 0 {
			t.Fatalf("%q mounted tables: %+v", src, cat.Tables)
		}
	}
}
