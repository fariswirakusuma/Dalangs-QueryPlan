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

func buildCandidates(cat catalog.Catalog, spec PlanSpec, before Plan) []Candidate {
	type cand struct {
		idx      catalog.Index
		covering bool
	}
	seen := map[string]bool{}
	add := func(out *[]cand, c cand) {
		key := c.idx.Table + ":" + strings.ToLower(strings.Join(c.idx.Columns, ","))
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
		for _, col := range c.idx.Columns {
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

	var raw []cand
	// 1) Single-column filter index.
	if spec.FilterColumn != "" {
		add(&raw, cand{idx: catalog.Index{Name: indexName(spec.Table, spec.FilterColumn), Table: spec.Table, Columns: []string{spec.FilterColumn}}})
	}
	// 2) Composite join+filter index when join exists.
	if len(spec.Joins) > 0 && spec.FilterColumn != "" {
		j := spec.Joins[0]
		if j.Column != "" {
			add(&raw, cand{idx: catalog.Index{Name: indexName(spec.Table, spec.FilterColumn, j.Column), Table: spec.Table, Columns: []string{spec.FilterColumn, j.Column}}})
			add(&raw, cand{idx: catalog.Index{Name: indexName(j.Table, j.Column, spec.FilterColumn), Table: j.Table, Columns: []string{j.Column, spec.FilterColumn}}})
		}
		// Single-column join key on joined table.
		if j.Column != "" {
			add(&raw, cand{idx: catalog.Index{Name: indexName(j.Table, j.Column), Table: j.Table, Columns: []string{j.Column}}})
		}
	}
	// 3) Covering index: filter + join key (if any) as included-ish leading columns.
	if spec.FilterColumn != "" {
		cols := []string{spec.FilterColumn}
		if len(spec.Joins) > 0 && spec.Joins[0].Column != "" {
			jc := spec.Joins[0].Column
			exists := false
			for _, c := range cols {
				if strings.EqualFold(c, jc) {
					exists = true
				}
			}
			if !exists {
				cols = append(cols, jc)
			}
		}
		// Add one more table column as covering if available.
		if tbl, ok := cat.Table(spec.Table); ok {
			for _, c := range tbl.Columns {
				already := false
				for _, x := range cols {
					if strings.EqualFold(x, c.Name) {
						already = true
						break
					}
				}
				if !already {
					cols = append(cols, c.Name)
					break
				}
			}
		}
		name := indexName(spec.Table, strings.Join(cols, "_"), "cover")
		add(&raw, cand{idx: catalog.Index{Name: name, Table: spec.Table, Columns: cols}, covering: len(cols) > 2 || (len(cols) > 1 && len(spec.Joins) == 0)})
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
		after, err := Compute(cat.WithTable(tbl.EnsureIndex(c.idx)), spec)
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
			DDL:              IndexDDL(tbl, c.idx),
			ProjectedCost:    math.Round(after.Total*100) / 100,
			CostReductionPct: reduction,
			EstimatedSizeKb:  estimateIndexSizeKb(tbl, len(c.idx.Columns)),
			WriteOverheadPct: writeOverheadPct(len(c.idx.Columns), c.covering),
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

// Project is the what-if entry point: recompute the plan with each candidate
// index alone and keep the cheapest result.

// targetTable is the table an index belongs to: its own Table when set, else the
// queried table.
func targetTable(idx catalog.Index, spec PlanSpec) string {
	if idx.Table != "" {
		return idx.Table
	}
	return spec.Table
}
