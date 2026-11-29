package cost

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// Deterministic cost constants. No randomness, no wall clock: the same catalog
// and query always produce the same plan.
const (
	CPUPerRow          = 0.01
	RandomPageCost     = 4.0
	HashBuildPenalty   = 4.0
	JoinFanout         = 0.1
	DefaultSelectivity = 0.01
)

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

type Query struct {
	Table           string  `json:"table"`
	FilterColumn    string  `json:"filterColumn,omitempty"`
	Selectivity     float64 `json:"selectivity,omitempty"`
	JoinTable       string  `json:"joinTable,omitempty"`
	JoinSelectivity float64 `json:"joinSelectivity,omitempty"`
}

type Result struct {
	Before       Plan            `json:"before"`
	After        Plan            `json:"after"`
	DeltaPercent float64         `json:"deltaPercent"`
	Recommended  []catalog.Index `json:"recommended"`
	ExportSQL    string          `json:"exportSql"`
}

func selectivity(v float64) float64 {
	if v <= 0 || v > 1 {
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

// Join picks between a hash join and a tuple nested loop. The fixed build
// penalty is what makes the nested loop win on small inputs.
func Join(left, right Node) Node {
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
		Rows:     math.Max(left.Rows, right.Rows) * JoinFanout,
		Pages:    left.Pages + right.Pages,
		Cost:     total,
	}
}

func Compute(cat catalog.Catalog, q Query) (Plan, error) {
	tbl, ok := cat.Table(q.Table)
	if !ok {
		return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, q.Table)
	}
	root := BestScan(tbl, q.FilterColumn, selectivity(q.Selectivity))

	if q.JoinTable != "" {
		jt, ok := cat.Table(q.JoinTable)
		if !ok {
			return Plan{}, fmt.Errorf("%w: %s", ErrUnknownTable, q.JoinTable)
		}
		root = Join(root, BestScan(jt, "", selectivity(q.JoinSelectivity)))
	}
	return Plan{Root: root, Total: root.Cost}, nil
}

// SuggestIndexes proposes at most one index: on the filtered column, when the
// current plan has to read the whole table.
func SuggestIndexes(cat catalog.Catalog, q Query) []catalog.Index {
	tbl, ok := cat.Table(q.Table)
	if !ok || q.FilterColumn == "" {
		return nil
	}
	if _, exists := tbl.Column(q.FilterColumn); !exists {
		return nil
	}
	for _, idx := range tbl.Indexes {
		if len(idx.Columns) > 0 && strings.EqualFold(idx.Columns[0], q.FilterColumn) {
			return nil
		}
	}
	return []catalog.Index{{
		Name:    "idx_" + tbl.Name + "_" + q.FilterColumn,
		Columns: []string{q.FilterColumn},
	}}
}

// Project is the what-if entry point: recompute the plan with each candidate
// index and keep the cheapest result.
func Project(cat catalog.Catalog, q Query, candidates []catalog.Index) (Result, error) {
	before, err := Compute(cat, q)
	if err != nil {
		return Result{}, err
	}
	if candidates == nil {
		candidates = SuggestIndexes(cat, q)
	}
	best, bestPlan := before, Plan{}
	var applied []catalog.Index
	for _, cand := range candidates {
		tbl, ok := cat.Table(q.Table)
		if !ok {
			break
		}
		after, err := Compute(cat.WithTable(tbl.EnsureIndex(cand)), q)
		if err != nil {
			return Result{}, err
		}
		if after.Total < best.Total {
			best, bestPlan, applied = after, after, append(applied, cand)
		}
	}
	res := Result{Before: before, After: best, Recommended: applied}
	if bestPlan.Total == 0 {
		res.After = before
	}
	if before.Total > 0 {
		res.DeltaPercent = (before.Total - best.Total) / before.Total * 100
	}
	for _, idx := range applied {
		tbl, _ := cat.Table(q.Table)
		res.ExportSQL += IndexDDL(tbl, idx) + "\n"
	}
	return res, nil
}

func IndexDDL(t catalog.Table, idx catalog.Index) string {
	return fmt.Sprintf("CREATE INDEX %s ON %s (%s);", idx.Name, t.Name, strings.Join(idx.Columns, ", "))
}
