package cost

import (
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// Project is the what-if entry point: recompute the plan with each candidate
// index alone and keep the cheapest result.
func Project(cat catalog.Catalog, spec PlanSpec, candidates []catalog.Index) (Result, error) {
	return ProjectProfile(cat, spec, candidates, DialectPostgres)
}

// ProjectProfile is Project under one dialect's physical model and index rules.
func ProjectProfile(cat catalog.Catalog, spec PlanSpec, candidates []catalog.Index, dialect string) (Result, error) {
	before, err := ComputeProfile(cat, spec, dialect)
	if err != nil {
		return Result{}, err
	}
	if candidates == nil {
		candidates = SuggestIndexes(cat, spec)
	}

	best := before
	var applied []catalog.Index
	for _, cand := range candidates {
		tbl, ok := cat.Table(targetTable(cand, spec))
		if !ok {
			continue
		}
		if IndexDDLFor(tbl, cand, dialect) == "" {
			continue
		}
		after, err := ComputeProfile(cat.WithTable(tbl.EnsureIndex(cand)), spec, dialect)
		if err != nil {
			return Result{}, err
		}
		if after.Total < best.Total {
			best, applied = after, append(applied, cand)
		}
	}

	res := Result{Before: before, After: best, Recommended: applied, Spec: spec}
	if before.Total > 0 {
		res.DeltaPercent = (before.Total - best.Total) / before.Total * 100
	}
	for _, idx := range applied {
		if tbl, ok := cat.Table(targetTable(idx, spec)); ok {
			if ddl := IndexDDLFor(tbl, idx, dialect); ddl != "" {
				res.ExportSQL += ddl + "\n"
			}
		}
	}

	// Build structured plan trees with bottleneck markers.
	baseTree := cloneNode(before.Root)
	markBottleneck(&baseTree)
	projTree := cloneNode(best.Root)
	// Mark bottleneck on projected only when still expensive relative to before.
	if best.Total >= before.Total*0.95 {
		markBottleneck(&projTree)
	}
	res.PlanTree = &PlanTreeResult{Baseline: baseTree, Projected: projTree}
	res.Candidates = buildCandidatesFor(cat, spec, before, dialect)
	res.Warnings = planWarnings(cat, spec)
	return res, nil
}

// targetTable is the table an index belongs to: its own Table when set, else the
// queried table.
