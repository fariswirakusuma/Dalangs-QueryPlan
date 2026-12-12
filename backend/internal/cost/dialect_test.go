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
	if ddl := IndexDDLFor(tbl, idx, DialectPostgres); !strings.Contains(ddl, `INCLUDE ("status")`) {
		t.Fatalf("postgres DDL: %q", ddl)
	}
	if ddl := IndexDDLFor(tbl, idx, DialectTSQL); !strings.Contains(ddl, `INCLUDE ([status])`) {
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
	if !strings.Contains(ddl, "INCLUDE ([status])") {
		t.Fatalf("tsql covering DDL lost INCLUDE: %q", ddl)
	}
	if got := IndexDDLFor(tbl, idx, DialectPostgres); !strings.HasPrefix(got, "CREATE INDEX") {
		t.Fatalf("postgres keeps CREATE INDEX: %q", got)
	}
}

func TestIndexDDLQuotesIdentifiersForDialect(t *testing.T) {
	tbl := catalog.Table{Name: "order items"}
	idx := catalog.Index{Name: "ix orders", Columns: []string{"customer id"}, Include: []string{"created at"}}
	tests := []struct {
		dialect string
		want    string
	}{
		{DialectPostgres, `CREATE INDEX "ix orders" ON "order items" ("customer id") INCLUDE ("created at");`},
		{DialectMySQL, "CREATE INDEX `ix orders` ON `order items` (`customer id`);"},
		{DialectTSQL, `CREATE NONCLUSTERED INDEX [ix orders] ON [order items] ([customer id]) INCLUDE ([created at]);`},
	}
	for _, tt := range tests {
		t.Run(tt.dialect, func(t *testing.T) {
			got := IndexDDLFor(tbl, idx, tt.dialect)
			if got != tt.want {
				t.Fatalf("DDL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIndexDDLQuotesHostileIdentifiersAsData(t *testing.T) {
	tbl := catalog.Table{Name: `orders"; DROP TABLE users; --`}
	idx := catalog.Index{
		Name:    `ix"; DROP TABLE users; --`,
		Columns: []string{`column"; DROP TABLE users; --`},
	}
	got := IndexDDLFor(tbl, idx, DialectPostgres)
	want := `CREATE INDEX "ix""; DROP TABLE users; --" ON "orders""; DROP TABLE users; --" ("column""; DROP TABLE users; --");`
	if got != want {
		t.Fatalf("hostile identifiers were not escaped: got %q want %q", got, want)
	}
	if statements := catalog.SplitStatements(got); len(statements) != 1 {
		t.Fatalf("hostile identifier text produced %d statements: %q", len(statements), statements)
	}
}

func TestIndexDDLUsesDialectSpecificEscaping(t *testing.T) {
	tests := []struct {
		dialect string
		name    string
		want    string
	}{
		{DialectPostgres, `ix"name`, `CREATE INDEX "ix""name" ON "orders" ("id");`},
		{DialectMySQL, "ix`name", "CREATE INDEX `ix``name` ON `orders` (`id`);"},
		{DialectTSQL, "ix]name", `CREATE NONCLUSTERED INDEX [ix]]name] ON [orders] ([id]);`},
	}
	for _, tt := range tests {
		t.Run(tt.dialect, func(t *testing.T) {
			got := IndexDDLFor(catalog.Table{Name: "orders"}, catalog.Index{Name: tt.name, Columns: []string{"id"}}, tt.dialect)
			if got != tt.want {
				t.Fatalf("DDL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIndexDDLValidatesPartialPredicatesAndPreservesSupportedOnes(t *testing.T) {
	tbl := catalog.Table{Name: "orders"}
	base := catalog.Index{Name: "ix_status", Columns: []string{"id"}}
	base.Where = "status = 'paid'"
	if got, want := IndexDDLFor(tbl, base, DialectPostgres), `CREATE INDEX "ix_status" ON "orders" ("id") WHERE "status" = 'paid';`; got != want {
		t.Fatalf("ordinary partial index DDL = %q, want %q", got, want)
	}
	base.Where = `"status" IS NOT NULL`
	if got, want := IndexDDLFor(tbl, base, DialectPostgres), `CREATE INDEX "ix_status" ON "orders" ("id") WHERE "status" IS NOT NULL;`; got != want {
		t.Fatalf("IS NOT NULL DDL = %q, want %q", got, want)
	}

	for _, predicate := range []string{
		`status = 'paid'; DROP TABLE orders; --`,
		`status = 'paid' OR 1 = 1`,
		`status = 'paid\' ; DROP TABLE orders; --'`,
	} {
		base.Where = predicate
		got := IndexDDLFor(tbl, base, DialectPostgres)
		if got != "" {
			t.Errorf("unsupported predicate %q must fail closed, got %q", predicate, got)
		}
		if statements := catalog.SplitStatements(got); len(statements) != 0 {
			t.Errorf("unsupported predicate %q produced statements: %q", predicate, statements)
		}
	}
}

func TestIndexDDLRejectsUnsafeExpressionText(t *testing.T) {
	tbl := catalog.Table{Name: "users"}
	idx := catalog.Index{Name: "ix_lower_email", Columns: []string{"LOWER(email)"}, Expression: true}
	if got, want := IndexDDLFor(tbl, idx, DialectPostgres), `CREATE INDEX "ix_lower_email" ON "users" ((LOWER("email")));`; got != want {
		t.Fatalf("safe expression DDL = %q, want %q", got, want)
	}
	idx.Columns[0] = "LOWER(email)); DROP TABLE users; --"
	if got := IndexDDLFor(tbl, idx, DialectPostgres); got != "" {
		t.Fatalf("unsupported expression must fail closed, got %q", got)
	}
}

func TestProjectSkipsIndexesWithoutRenderableDDL(t *testing.T) {
	tbl := shopTable()
	cat := catalog.Catalog{Tables: []catalog.Table{tbl}}
	spec := PlanSpec{Table: "orders", FilterColumn: "customer_id", Selectivity: 0.001}
	unsafe := catalog.Index{
		Name: "ix_unsafe_partial", Table: "orders", Columns: []string{"customer_id"},
		Where: `status = 'paid'; DROP TABLE orders; --`,
	}
	res, err := ProjectProfile(cat, spec, []catalog.Index{unsafe}, DialectPostgres)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(res.Recommended) != 0 || res.ExportSQL != "" {
		t.Fatalf("unrenderable index escaped into recommendations/export: %+v", res)
	}
	for _, candidate := range res.Candidates {
		if candidate.DDL == "" {
			t.Fatalf("candidate with empty DDL was returned: %+v", candidate)
		}
	}
}
