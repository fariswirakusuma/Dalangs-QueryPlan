package cost

import "strings"

// Dialect identifiers shared by the planner, the batch session and the UI.
const (
	DialectPostgres = "postgres"
	DialectMySQL    = "mysql"
	DialectSQLite   = "sqlite"
	DialectTSQL     = "tsql"
)

// Profile is the physical storage/access model one dialect gets. The constants
// describe engine behaviour, not measurements: deterministic so a plan can be
// replayed byte for byte.
type Profile struct {
	Name string
	// PageSize is the storage page the engine reads (MySQL InnoDB is 16 KiB;
	// the row stores and SQL Server are 8 KiB).
	PageSize int
	// HeapFetch is the extra per-row charge for reaching the row after the
	// index probe. MySQL pays a second clustered-index lookup; SQLite and SQL
	// Server pay a rowid/RID lookup; PostgreSQL pays a heap fetch.
	HeapFetch float64
	// MVCCPenalty is charged on an index-only scan (PostgreSQL's visibility
	// map check per tuple).
	MVCCPenalty float64
	// SupportsInclude marks `INCLUDE (...)` covering-index syntax.
	SupportsInclude bool
	// ClusteredPK marks a table stored by primary key (InnoDB, WITHOUT ROWID).
	ClusteredPK bool
	// Columnar marks vectorized row-group storage (DuckDB). B-tree indexes are
	// never proposed for it.
	Columnar bool
}

var profiles = map[string]Profile{
	DialectPostgres: {
		Name: DialectPostgres, PageSize: 8192,
		HeapFetch: 0.5, MVCCPenalty: 0.15,
		SupportsInclude: true,
	},
	DialectMySQL: {
		Name: DialectMySQL, PageSize: 16384,
		HeapFetch:   1.0,
		ClusteredPK: true,
	},
	DialectDuckDB: {
		Name: DialectDuckDB, PageSize: 8192,
		Columnar: true,
	},
	DialectSQLite: {
		Name: DialectSQLite, PageSize: 8192,
		HeapFetch: 0.75,
	},
	DialectTSQL: {
		Name: DialectTSQL, PageSize: 8192,
		HeapFetch:       0.9,
		SupportsInclude: true,
	},
}

// ProfileFor returns the profile for a dialect name; unknown names keep the
// PostgreSQL row-store defaults, which is the model's baseline.
func ProfileFor(name string) Profile {
	name = strings.ToLower(strings.TrimSpace(name))
	if p, ok := profiles[name]; ok {
		return p
	}
	return profiles[DialectPostgres]
}

// Normalize maps common engine labels onto a profile name.
func Normalize(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		return ""
	case "postgres", "postgresql", "pg":
		return DialectPostgres
	case "mysql", "innodb", "mariadb":
		return DialectMySQL
	case "duckdb", "duck":
		return DialectDuckDB
	case "sqlite", "sqlite3":
		return DialectSQLite
	case "tsql", "mssql", "sqlserver", "sql server":
		return DialectTSQL
	}
	return strings.ToLower(strings.TrimSpace(name))
}
