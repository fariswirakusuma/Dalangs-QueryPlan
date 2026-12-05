package cost

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func shopTable() catalog.Table {
	return catalog.Table{
		Name: "orders", Rows: 2_000_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 2_000_000, Indexed: true, Type: "bigint"},
			{Name: "customer_id", Distinct: 400_000, Type: "bigint"},
			{Name: "status", Distinct: 8, Type: "varchar"},
			{Name: "created_at", Distinct: 900_000, Type: "timestamptz"},
		},
		Indexes: []catalog.Index{{Name: "pk_orders", Columns: []string{"id"}, Unique: true}},
	}
}

func TestDuckDBDeclinesBTreeCandidates(t *testing.T) {
	cat := catalog.Catalog{Tables: []catalog.Table{shopTable()}}
	spec := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}
	res, err := ProjectProfile(cat, spec, nil, DialectDuckDB)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Candidates) != 0 || len(res.Recommended) != 0 || res.ExportSQL != "" {
		t.Fatalf("DuckDB must not propose B-tree indexes: %+v", res.Candidates)
	}
	if res.Before.Root.Op != "SeqScan" {
		t.Fatalf("columnar baseline should be a scan, got %s", res.Before.Root.Op)
	}
}

func TestMySQLNeverAppendsTheImplicitPrimaryKey(t *testing.T) {
	tbl := shopTable()
	tbl.Dialect = DialectMySQL
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}
	spec := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}
	res, err := ProjectProfile(cat, spec, nil, DialectMySQL)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Candidates) == 0 {
		t.Fatal("want a secondary-index candidate")
	}
	for _, c := range res.Candidates {
		if len(c.Index.Include) > 0 {
			t.Fatalf("InnoDB has no INCLUDE: %+v", c.Index)
		}
		for _, col := range c.Index.Columns {
			if strings.EqualFold(col, "id") {
				t.Fatalf("primary key is implicit in every secondary index: %+v", c.Index.Columns)
			}
		}
	}
}

func TestPostgresCoveringCandidateUsesInclude(t *testing.T) {
	tbl := shopTable()
	tbl.Dialect = DialectPostgres
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}
	spec := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}
	res, err := ProjectProfile(cat, spec, nil, DialectPostgres)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	found := false
	for _, c := range res.Candidates {
		if len(c.Index.Include) > 0 {
			found = true
			if !strings.Contains(c.DDL, "INCLUDE (") {
				t.Fatalf("PostgreSQL covering DDL must use INCLUDE: %q", c.DDL)
			}
		}
	}
	if !found {
		t.Fatal("want an INCLUDE covering candidate")
	}
}

func TestSQLiteCoveringCandidateIsComposite(t *testing.T) {
	tbl := shopTable()
	tbl.Dialect = DialectSQLite
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}
	spec := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}
	res, err := ProjectProfile(cat, spec, nil, DialectSQLite)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	for _, c := range res.Candidates {
		if c.Index.Covering {
			if len(c.Index.Columns) < 2 || strings.Contains(c.DDL, "INCLUDE") {
				t.Fatalf("SQLite covering index must be composite without INCLUDE: %+v", c)
			}
			return
		}
	}
	t.Fatal("want a covering composite SQLite candidate")
}

func TestIndexDDLForOnlyEmitsIncludeWhereSupported(t *testing.T) {
	tbl := shopTable()
	idx := catalog.Index{Name: "ix_orders_customer_id_cover", Columns: []string{"customer_id"}, Include: []string{"status"}}
	if ddl := IndexDDLFor(tbl, idx, DialectPostgres); !strings.Contains(ddl, "INCLUDE (status)") {
		t.Fatalf("postgres DDL: %q", ddl)
	}
	if ddl := IndexDDLFor(tbl, idx, DialectTSQL); !strings.Contains(ddl, "INCLUDE (status)") {
		t.Fatalf("tsql DDL: %q", ddl)
	}
	for _, dialect := range []string{DialectMySQL, DialectSQLite, DialectDuckDB} {
		if ddl := IndexDDLFor(tbl, idx, dialect); strings.Contains(ddl, "INCLUDE") {
			t.Fatalf("%s must not emit INCLUDE: %q", dialect, ddl)
		}
	}
}

func TestMySQLBookmarkLookupCostsMoreThanPostgresHeapFetch(t *testing.T) {
	tbl := shopTable()
	idx := catalog.Index{Name: "ix_orders_customer_id", Columns: []string{"customer_id"}}
	mysql := IndexScanProfile(tbl, idx, 0.001, ProfileFor(DialectMySQL))
	pg := IndexScanProfile(tbl, idx, 0.001, ProfileFor(DialectPostgres))
	if mysql.Cost <= pg.Cost {
		t.Fatalf("InnoDB double lookup should cost more: mysql=%.2f pg=%.2f", mysql.Cost, pg.Cost)
	}
}

func TestTSQLIndexDDLIsNonclustered(t *testing.T) {
	tbl := shopTable()
	idx := catalog.Index{Name: "ix_orders_customer_id_cover", Columns: []string{"customer_id"}, Include: []string{"status"}}
	ddl := IndexDDLFor(tbl, idx, DialectTSQL)
	if !strings.HasPrefix(ddl, "CREATE NONCLUSTERED INDEX") {
		t.Fatalf("tsql DDL must be NONCLUSTERED: %q", ddl)
	}
	if !strings.Contains(ddl, "INCLUDE (status)") {
		t.Fatalf("tsql covering DDL lost INCLUDE: %q", ddl)
	}
	if got := IndexDDLFor(tbl, idx, DialectPostgres); !strings.HasPrefix(got, "CREATE INDEX") {
		t.Fatalf("postgres keeps CREATE INDEX: %q", got)
	}
}
