package catalog

import (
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
