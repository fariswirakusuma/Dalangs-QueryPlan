package cost

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// Cost constants follow the PostgreSQL planner defaults documented in
// src/include/optimizer/cost.h (cpu_tuple_cost = 0.01, random_page_cost = 4.0),
// so an estimate here reads like a PostgreSQL EXPLAIN number rather than an
// invented score.
const (
	CPUPerRow      = 0.01
	RandomPageCost = 4.0
)

// HashBuildPenalty is not from PostgreSQL: it is a fixed startup charge for
// building the hash table, so a tuple nested loop wins on genuinely tiny inputs.
const HashBuildPenalty = 4.0

const DefaultSelectivity = 0.01

var ErrUnknownTable = errors.New("cost: table not in catalog")

type Node struct {
	Op       string  `json:"op"`
	Relation string  `json:"relation"`
	Index    string  `json:"index,omitempty"`
	Rows     float64 `json:"rows"`
	Pages    float64 `json:"pages"`
	Cost     float64 `json:"cost"`
}

type Plan struct {
	Root  Node    `json:"root"`
	Total float64 `json:"total"`
}

// JoinSpec is one lowered join: the table, the key column used to reach it, and
// the fraction of pairs that survive the ON clause.
type JoinSpec struct {
	Table       string  `json:"table"`
	Column      string  `json:"column,omitempty"`
	Selectivity float64 `json:"selectivity,omitempty"`
}

// PlanSpec is what lowering produces and what the cost model consumes. It holds
// no SQL text and no predicate tree: only resolved names and selectivities, so
// the cost model stays a pure function of numbers.
type PlanSpec struct {
	Table        string     `json:"table"`
	FilterColumn string     `json:"filterColumn,omitempty"`
	Selectivity  float64    `json:"selectivity,omitempty"`
	Joins        []JoinSpec `json:"joins,omitempty"`
}

// Result is the what-if answer returned to the runtime.
type Result struct {
	Before       Plan            `json:"before"`
	After        Plan            `json:"after"`
	DeltaPercent float64         `json:"deltaPercent"`
	Recommended  []catalog.Index `json:"recommended"`
	ExportSQL    string          `json:"exportSql"`
	Spec         PlanSpec        `json:"spec"`
}

func selectivity(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || v > 1 {
		return DefaultSelectivity
	}
	return v
}

func SeqScan(t catalog.Table, sel float64) Node {
	return Node{
		Op:       "SeqScan",
		Relation: t.Name,
		Rows:     float64(t.Rows) * sel,
		Pages:    t.Pages(),
		Cost:     t.Pages() + float64(t.Rows)*CPUPerRow,
	}
}

func IndexScan(t catalog.Table, idx catalog.Index, sel float64) Node {
	height := math.Log2(math.Max(t.Pages(), 2)) + 1
	return Node{
		Op:       "IndexScan",
		Relation: t.Name,
		Index:    idx.Name,
		Rows:     float64(t.Rows) * sel,
		Pages:    height,
		Cost:     height + float64(t.Rows)*sel*(RandomPageCost+CPUPerRow),
	}
}

// BestScan returns the cheapest access path for one table. When column is set,
// only indexes leading with that column are considered.
func BestScan(t catalog.Table, column string, sel float64) Node {
	best := SeqScan(t, sel)
	for _, idx := range t.Indexes {
		if column != "" && (len(idx.Columns) == 0 || !strings.EqualFold(idx.Columns[0], column)) {
			continue
		}
		if cand := IndexScan(t, idx, sel); cand.Cost < best.Cost {
			best = cand
		}
	}
	return best
}

// Join picks between a hash join and a tuple nested loop and sizes the output
// with the caller's join selectivity. The fixed build penalty is what makes the
// nested loop win on small inputs.
func Join(left, right Node, joinSelectivity float64) Node {
	sel := selectivity(joinSelectivity)
	buildSide := math.Min(left.Rows, right.Rows)
	hash := left.Cost + right.Cost + HashBuildPenalty + (left.Rows+right.Rows+buildSide)*CPUPerRow
	nested := left.Cost + right.Cost + left.Rows*right.Rows*CPUPerRow

	op, total := "HashJoin", hash
	if nested < hash {
		op, total = "NestedLoop", nested
	}
	return Node{
		Op:       op,
		Relation: left.Relation + " ⋈ " + right.Relation,
		Rows:     math.Max(left.Rows, right.Rows) * sel,
		Pages:    left.Pages + right.Pages,
		Cost:     total,
	}
}

// Compute folds the scans and joins left-deep: FROM first, then each join.
func Compute(cat catalog.Catalog, spec PlanSpec) (Plan, error) {
	tbl, ok := cat.Table(spec.Table)
	if !ok {
		return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, spec.Table)
	}
	root := BestScan(tbl, spec.FilterColumn, selectivity(spec.Selectivity))

	for _, join := range spec.Joins {
		jt, ok := cat.Table(join.Table)
		if !ok {
			return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, join.Table)
		}
		joinSel := selectivity(join.Selectivity)
		root = Join(root, BestScan(jt, join.Column, joinSel), joinSel)
	}
	return Plan{Root: root, Total: root.Cost}, nil
}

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
			Name:    "idx_" + tbl.Name + "_" + column,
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

// Project is the what-if entry point: recompute the plan with each candidate
// index alone and keep the cheapest result.
func Project(cat catalog.Catalog, spec PlanSpec, candidates []catalog.Index) (Result, error) {
	before, err := Compute(cat, spec)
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
		after, err := Compute(cat.WithTable(tbl.EnsureIndex(cand)), spec)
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
			res.ExportSQL += IndexDDL(tbl, idx) + "\n"
		}
	}
	return res, nil
}

// targetTable is the table an index belongs to: its own Table when set, else the
// queried table.
func targetTable(idx catalog.Index, spec PlanSpec) string {
	if idx.Table != "" {
		return idx.Table
	}
	return spec.Table
}

func IndexDDL(t catalog.Table, idx catalog.Index) string {
	return fmt.Sprintf("CREATE INDEX %s ON %s (%s);", idx.Name, t.Name, strings.Join(idx.Columns, ", "))
}
