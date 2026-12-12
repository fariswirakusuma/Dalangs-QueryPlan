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
	p := ProfileFor(dialect)
	root := bestScanForSpec(tbl, spec, p, projectedWidth(spec, spec.Table))

	for _, join := range spec.Joins {
		jt, ok := cat.Table(join.Table)
		if !ok {
			return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, join.Table)
		}
		joinSel := selectivity(join.Selectivity)
		choice := JoinChoice{
			Left: root, Right: BestScanProfileWidth(jt, join.Column, joinSel, dialect, projectedWidth(spec, join.Table)),
			JoinSelectivity: joinSel, Dialect: dialect,
		}
		if join.Kind == "" && join.Column != "" {
			// CROSS/FULL keep the generic cost: a full outer join cannot run
			// as an index loop or a one-sided merge.
			choice.Key = join.Column
			choice.InnerIndexes = jt.Indexes
			choice.InnerPages = jt.Pages()
		}
		root = JoinNode(choice)
	}
	return Plan{Root: root, Total: root.Cost}, nil
}
