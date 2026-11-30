package catalog

import "testing"

// The fuzz targets run on their seed corpus during `go test ./...`, so a normal
// CI run covers them without spending time on mutation.

func FuzzParseDDL(f *testing.F) {
	f.Add("CREATE TABLE t (id BIGINT PRIMARY KEY, amount DECIMAL(10,2));")
	f.Add(`CREATE TABLE "order items" ("id" BIGINT, "total amount" NUMERIC(10,2));`)
	f.Add("CREATE TABLE t (a INT); CREATE INDEX idx_a ON t (a);")
	f.Add("CREATE TABLE")
	f.Add("-- only a comment")
	f.Add("/* unterminated")
	f.Add("CREATE TABLE t ();")
	f.Fuzz(func(t *testing.T, src string) {
		cat, err := Parse("sql", "", []byte(src))
		if err != nil {
			return
		}
		// A parsed catalog must still be internally consistent enough to cost.
		for _, table := range cat.Tables {
			if table.Name == "" {
				t.Fatalf("parsed a table without a name from %q", src)
			}
			for _, idx := range table.Indexes {
				if len(idx.Columns) == 0 {
					t.Fatalf("index %q without columns from %q", idx.Name, src)
				}
			}
		}
	})
}

func FuzzParseCSV(f *testing.F) {
	f.Add("a,b\n1,2\n")
	f.Add("a,b\n\"x,y\",2\n")
	f.Add("a,b\n1,\"unclosed\n")
	f.Add("\xef\xbb\xbfa,b\n1,2\n")
	f.Add("a,b\n1,2,3\n")
	f.Add("")
	f.Fuzz(func(t *testing.T, src string) {
		cat, err := Parse("csv", "t", []byte(src))
		if err != nil {
			return
		}
		if len(cat.Tables) != 1 {
			t.Fatalf("csv must produce exactly one table, got %d", len(cat.Tables))
		}
		table := cat.Tables[0]
		if table.Rows <= 0 {
			t.Fatalf("parsed %d rows from %q", table.Rows, src)
		}
		for _, column := range table.Columns {
			if column.Distinct > table.Rows {
				t.Fatalf("distinct %d exceeds rows %d for %q", column.Distinct, table.Rows, column.Name)
			}
		}
	})
}
