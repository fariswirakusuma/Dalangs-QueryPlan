package cost

import (
	"fmt"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// IndexDDL renders the CREATE INDEX statement for one table using the table's
// own dialect metadata. Callers that resolved a dialect explicitly use
// IndexDDLFor instead.
func IndexDDL(t catalog.Table, idx catalog.Index) string {
	return IndexDDLFor(t, idx, t.Dialect)
}

// IndexDDLFor renders CREATE INDEX for one dialect. INCLUDE is only emitted for
// engines whose profile supports it; the analyzer never builds an include list
// for the others. SQL Server uses CREATE NONCLUSTERED INDEX. Expression keys
// are wrapped in an extra pair of parentheses, and a partial index appends its
// WHERE predicate verbatim.
func IndexDDLFor(t catalog.Table, idx catalog.Index, dialect string) string {
	prefix := "CREATE INDEX"
	if ProfileFor(dialect).Name == DialectTSQL {
		prefix = "CREATE NONCLUSTERED INDEX"
	}
	keys := make([]string, len(idx.Columns))
	for i, col := range idx.Columns {
		if idx.Expression {
			keys[i] = "(" + col + ")"
		} else {
			keys[i] = col
		}
	}
	ddl := fmt.Sprintf("%s %s ON %s (%s)", prefix, idx.Name, t.Name, strings.Join(keys, ", "))
	if len(idx.Include) > 0 && ProfileFor(dialect).SupportsInclude {
		ddl += " INCLUDE (" + strings.Join(idx.Include, ", ") + ")"
	}
	if idx.Where != "" {
		ddl += " WHERE " + idx.Where
	}
	return ddl + ";"
}
