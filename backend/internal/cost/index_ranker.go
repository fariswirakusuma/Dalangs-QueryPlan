package cost

import (
	"math"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// SuggestIndexes proposes single-column indexes on the filter column and on each
// join key. Composite indexes are deliberately out of scope: they would add
// planning complexity without improving the demo.
func SuggestIndexes(cat catalog.Catalog, spec PlanSpec) []catalog.Index {
	var out []catalog.Index

	propose := func(tableName, column string) {
		if tableName == "" || column == "" {
			return
		}
		tbl, ok := cat.Table(tableName)
		if !ok {
			return
		}
		if _, ok := tbl.Column(column); !ok {
			return
		}
		for _, idx := range tbl.Indexes {
			if len(idx.Columns) > 0 && strings.EqualFold(idx.Columns[0], column) {
				return
			}
		}
		out = append(out, catalog.Index{
			Name:    indexName(tbl.Name, column),
			Table:   tbl.Name,
			Columns: []string{column},
		})
	}

	propose(spec.Table, spec.FilterColumn)
	for _, join := range spec.Joins {
		propose(join.Table, join.Column)
	}
	return out
}

func estimateIndexSizeKb(t catalog.Table, cols int) float64 {
	// Rough B-tree size estimate: ~40 bytes/entry overhead + 8 bytes/column.
	bytesPerRow := 40.0 + float64(cols)*8.0
	kb := (float64(t.Rows) * bytesPerRow) / 1024.0
	if kb < 1 {
		kb = 1
	}
	return math.Round(kb*10) / 10
}

// indexName keeps a generated identifier valid when the table name is qualified
// (db.schema.table); a dot cannot appear in a CREATE INDEX identifier.
func indexName(parts ...string) string {
	return strings.NewReplacer(".", "_", " ", "_", "-", "_").Replace("idx_" + strings.Join(parts, "_"))
}

func writeOverheadPct(cols int, covering bool) float64 {
	// Simple deterministic heuristic for UI comparison, not a storage model.
	pct := 5.0 + float64(cols)*2.5
	if covering {
		pct += 4.0
	}
	if pct > 40 {
		pct = 40
	}
	return math.Round(pct*10) / 10
}

// buildCandidatesFor applies one dialect's index rules. The important ones:
// DuckDB gets no B-tree candidate at all, InnoDB never duplicates the primary
// key into a secondary index, and covering indexes use INCLUDE where the
// engine supports it (PostgreSQL, SQL Server) and a composite key elsewhere.
func buildCandidatesFor(cat catalog.Catalog, spec PlanSpec, before Plan, dialect string) []Candidate {
	profile := ProfileFor(dialect)
	if profile.Columnar {
		return nil
	}
	type cand struct {
		idx      catalog.Index
		covering bool
	}
	seen := map[string]bool{}
	add := func(out *[]cand, c cand) {
		key := c.idx.Table + ":" + strings.ToLower(strings.Join(c.idx.Columns, ",")) +
			"|" + strings.ToLower(strings.Join(c.idx.Include, ","))
		if seen[key] {
			return
		}
		if c.idx.Table == "" || len(c.idx.Columns) == 0 {
			return
		}
		tbl, ok := cat.Table(c.idx.Table)
		if !ok {
			return
		}
		for _, col := range append(append([]string{}, c.idx.Columns...), c.idx.Include...) {
			if _, ok := tbl.Column(col); !ok {
				return
			}
		}
		for _, existing := range tbl.Indexes {
			if len(existing.Columns) == len(c.idx.Columns) {
				same := true
				for i := range existing.Columns {
					if !strings.EqualFold(existing.Columns[i], c.idx.Columns[i]) {
						same = false
						break
					}
				}
				if same {
					return
				}
			}
		}
		seen[key] = true
		*out = append(*out, c)
	}

	pkColumns := map[string]bool{}
	if profile.ClusteredPK {
		if tbl, ok := cat.Table(spec.Table); ok {
			for _, idx := range tbl.Indexes {
				if idx.Unique && len(idx.Columns) > 0 {
					pkColumns[idx.Columns[0]] = true
				}
			}
		}
	}

	var raw []cand
	// 1) Single-column filter index.
	if spec.FilterColumn != "" {
		add(&raw, cand{idx: catalog.Index{Name: indexName(spec.Table, spec.FilterColumn), Table: spec.Table, Columns: []string{spec.FilterColumn}}})
	}
	// 2) Single-column join-key index on each joined table. The base table's
	// own join column is not in PlanSpec (only the joined side is), so a
	// "composite" cross-table index here would name a column that does not
	// belong to the table it indexes.
	for _, j := range spec.Joins {
		if j.Column != "" {
			add(&raw, cand{idx: catalog.Index{Name: indexName(j.Table, j.Column), Table: j.Table, Columns: []string{j.Column}}})
		}
	}
	// 3) Covering index: the filter key plus one projected column.
	if spec.FilterColumn != "" {
		cols := []string{spec.FilterColumn}
		var coverCol string
		if tbl, ok := cat.Table(spec.Table); ok {
			for _, c := range tbl.Columns {
				already := false
				for _, x := range cols {
					if strings.EqualFold(x, c.Name) || pkColumns[c.Name] {
						already = true
						break
					}
				}
				if !already {
					coverCol = c.Name
					break
				}
			}
		}
		if coverCol != "" {
			switch profile.Name {
			case DialectMySQL:
				// The clustered primary key is implicit in every secondary
				// index, so appending it would rebuild the same index wider.
			case DialectSQLite:
				key := append(append([]string{}, cols...), coverCol)
				add(&raw, cand{idx: catalog.Index{
					Name: indexName(spec.Table, "cover", strings.Join(key, "_")), Table: spec.Table,
					Columns: key, Covering: true,
				}, covering: true})
			default:
				add(&raw, cand{idx: catalog.Index{
					Name: indexName(spec.Table, strings.Join(cols, "_"), "include", coverCol), Table: spec.Table,
					Columns: cols, Include: []string{coverCol}, Covering: true,
				}, covering: true})
			}
		}
	}

	type scored struct {
		candidate Candidate
	}
	var scoredOut []scored
	for _, c := range raw {
		tbl, ok := cat.Table(c.idx.Table)
		if !ok {
			continue
		}
		after, err := ComputeProfile(cat.WithTable(tbl.EnsureIndex(c.idx)), spec, dialect)
		if err != nil {
			continue
		}
		reduction := 0.0
		if before.Total > 0 {
			reduction = (before.Total - after.Total) / before.Total * 100
		}
		reduction = math.Round(reduction*100) / 100
		// A recommendation that does not lower cost must not exist: it would
		// offer the UI a 0.0% index whose addition only removes the suggestion.
		if reduction <= 0 {
			continue
		}
		scoredOut = append(scoredOut, scored{candidate: Candidate{
			DDL:              IndexDDLFor(tbl, c.idx, dialect),
			ProjectedCost:    math.Round(after.Total*100) / 100,
			CostReductionPct: reduction,
			EstimatedSizeKb:  estimateIndexSizeKb(tbl, len(c.idx.Columns)+len(c.idx.Include)),
			WriteOverheadPct: writeOverheadPct(len(c.idx.Columns)+len(c.idx.Include), c.covering),
			Index:            c.idx,
		}})
	}
	// Rank by reduction desc, then cost asc.
	for i := 0; i < len(scoredOut); i++ {
		for j := i + 1; j < len(scoredOut); j++ {
			a, b := scoredOut[i].candidate, scoredOut[j].candidate
			if b.CostReductionPct > a.CostReductionPct || (b.CostReductionPct == a.CostReductionPct && b.ProjectedCost < a.ProjectedCost) {
				scoredOut[i], scoredOut[j] = scoredOut[j], scoredOut[i]
			}
		}
	}
	// Dedupe by DDL and cap at 3.
	out := make([]Candidate, 0, 3)
	ddlSeen := map[string]bool{}
	for _, s := range scoredOut {
		if ddlSeen[s.candidate.DDL] {
			continue
		}
		ddlSeen[s.candidate.DDL] = true
		out = append(out, s.candidate)
		if len(out) == 3 {
			break
		}
	}
	return out
}

// AcceptedCandidates applies the read-gain/write-tradeoff policy the UI uses:
// keep only candidates at least 5% cheaper with at most 15% more write
// maintenance. It reports how many pass and the best gain/write among them, so
// the classifier never calls an all-rejected list a missing index.
func AcceptedCandidates(cs []Candidate) (count int, bestReduction, bestWrite float64) {
	for _, c := range cs {
		if c.CostReductionPct < 5 || c.WriteOverheadPct > 15 {
			continue
		}
		count++
		if c.CostReductionPct > bestReduction {
			bestReduction = c.CostReductionPct
		}
		if c.WriteOverheadPct > bestWrite {
			bestWrite = c.WriteOverheadPct
		}
	}
	return count, bestReduction, bestWrite
}

// BestReduction is the strongest read gain among the scored candidates.
func BestReduction(candidates []Candidate) float64 {
	best := 0.0
	for _, c := range candidates {
		if c.CostReductionPct > best {
			best = c.CostReductionPct
		}
	}
	return best
}

// BestWriteOverhead is the highest write penalty among candidates that do lower
// cost; a candidate that does not improve read cost has no write case.
func BestWriteOverhead(candidates []Candidate) float64 {
	best := 0.0
	for _, c := range candidates {
		if c.CostReductionPct > 0 && c.WriteOverheadPct > best {
			best = c.WriteOverheadPct
		}
	}
	return best
}

// targetTable is the table an index belongs to: its own Table when set, else the
// queried table.
func targetTable(idx catalog.Index, spec PlanSpec) string {
	if idx.Table != "" {
		return idx.Table
	}
	return spec.Table
}
