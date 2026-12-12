package catalog

import "math"

// MaxInputBytes caps every .sql/.csv payload before it reaches the parser.
const MaxInputBytes = 512 * 1024

// DefaultRows is the row estimate used when DDL carries no statistics.
const DefaultRows = 10000

type Column struct {
	Name     string `json:"name"`
	Distinct int    `json:"distinct"`
	Indexed  bool   `json:"indexed"`
	// Type is optional: when a preset or DDL declares it, the batch planner can
	// detect a comparison that forces an implicit cast.
	Type string `json:"type,omitempty"`
}

// Index belongs to the table it is nested under. Table is only set when an
// index is proposed across tables (what-if on a join key). Include holds the
// non-key columns a covering index carries (PostgreSQL / SQL Server INCLUDE).
type Index struct {
	Name    string   `json:"name"`
	Table   string   `json:"table,omitempty"`
	Columns []string `json:"columns"`
	Include []string `json:"include,omitempty"`
	// Covering marks an index that already carries every projected column
	// (a composite SQLite index, for example) so no table lookup remains.
	Covering bool `json:"covering,omitempty"`
	Unique   bool `json:"unique"`
	// Where makes the index partial: only rows matching this predicate are
	// stored. It is rendered verbatim after the key list.
	Where string `json:"where,omitempty"`
	// Expression marks Columns entries as expressions, not column names; DDL
	// renders each one parenthesized and EnsureIndex must not flag a column.
	Expression bool `json:"expression,omitempty"`
}

// ForeignKey is one declared REFERENCES relationship. The planner uses it to
// prove that an unused INNER join cannot filter rows before pruning it.
type ForeignKey struct {
	Columns    []string `json:"columns"`
	RefTable   string   `json:"refTable"`
	RefColumns []string `json:"refColumns,omitempty"`
}

type Table struct {
	Name        string       `json:"name"`
	Rows        int          `json:"rows"`
	PageSize    int          `json:"pageSize"`
	Columns     []Column     `json:"columns"`
	Indexes     []Index      `json:"indexes"`
	ForeignKeys []ForeignKey `json:"foreignKeys,omitempty"`
	// Partitions lists the partition-key columns. A predicate on one of them
	// prunes the scan to the surviving partitions; omitted means unpartitioned.
	Partitions []string `json:"partitions,omitempty"`
	// WriteRatePerSec is the row-change rate a workload declares. A write-heavy
	// table rejects secondary indexes whose read gain cannot repay their
	// maintenance cost (WRITE_AMPLIFICATION_REJECT).
	WriteRatePerSec int `json:"writeRatePerSec,omitempty"`
	// Dialect is session metadata the batch sets from the owning database. It
	// never crosses the module boundary, so it has no JSON form.
	Dialect string `json:"-"`
}

type Catalog struct {
	Tables []Table `json:"tables"`
}

func (c Catalog) Table(name string) (Table, bool) {
	for _, t := range c.Tables {
		if t.Name == name {
			return t, true
		}
	}
	return Table{}, false
}

// RowBytes is the deterministic row-width estimate used for page counts.
func (t Table) RowBytes() int { return 32 + 8*len(t.Columns) }

// Pages is the number of 8 KiB pages a sequential scan has to read.
func (t Table) Pages() float64 {
	pageSize := t.PageSize
	if pageSize <= 0 {
		pageSize = 8192
	}
	pages := float64(t.Rows) * float64(t.RowBytes()) / float64(pageSize)
	return math.Max(math.Ceil(pages), 1)
}

func (t Table) Column(name string) (Column, bool) {
	for _, c := range t.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return Column{}, false
}

// EnsureIndex adds idx to a copy of the table and flags its first column.
func (t Table) EnsureIndex(idx Index) Table {
	for _, existing := range t.Indexes {
		if existing.Name == idx.Name {
			return t
		}
	}
	out := t
	out.Indexes = append(append([]Index{}, t.Indexes...), idx)
	if len(idx.Columns) > 0 && !idx.Expression {
		cols := append([]Column{}, t.Columns...)
		for i := range cols {
			if cols[i].Name == idx.Columns[0] {
				cols[i].Indexed = true
			}
		}
		out.Columns = cols
	}
	return out
}

// WithTable replaces one table in a copy of the catalog.
func (c Catalog) WithTable(t Table) Catalog {
	out := Catalog{Tables: append([]Table{}, c.Tables...)}
	for i := range out.Tables {
		if out.Tables[i].Name == t.Name {
			out.Tables[i] = t
			return out
		}
	}
	return out
}
