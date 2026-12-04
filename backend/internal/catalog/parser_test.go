package catalog

import (
	"errors"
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
	if _, err := Parse("sql", "", []byte("SELECT 1")); err != ErrNoTable {
		t.Fatalf("want ErrNoTable, got %v", err)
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
