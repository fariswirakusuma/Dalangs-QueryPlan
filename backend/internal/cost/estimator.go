package cost

import (
	"fmt"
	"math"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func selectivity(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || v > 1 {
		return DefaultSelectivity
	}
	return v
}

// Compute folds the scans and joins left-deep: FROM first, then each join.
func Compute(cat catalog.Catalog, spec PlanSpec) (Plan, error) {
	return ComputeProfile(cat, spec, DialectPostgres)
}

// ComputeProfile is Compute under one dialect's physical access model.
func ComputeProfile(cat catalog.Catalog, spec PlanSpec, dialect string) (Plan, error) {
	tbl, ok := cat.Table(spec.Table)
	if !ok {
		return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, spec.Table)
	}
	root := BestScanProfile(tbl, spec.FilterColumn, selectivity(spec.Selectivity), dialect)

	for _, join := range spec.Joins {
		jt, ok := cat.Table(join.Table)
		if !ok {
			return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, join.Table)
		}
		joinSel := selectivity(join.Selectivity)
		root = Join(root, BestScanProfile(jt, join.Column, joinSel, dialect), joinSel)
	}
	return Plan{Root: root, Total: root.Cost}, nil
}

// SuggestIndexes proposes single-column indexes on the filter column and on each
// join key. Composite indexes are deliberately out of scope: they would add
// planning complexity without improving the demo.
