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
	Op            string  `json:"op"`
	Relation      string  `json:"relation"`
	Index         string  `json:"index,omitempty"`
	Rows          float64 `json:"rows"`
	Pages         float64 `json:"pages"`
	Cost          float64 `json:"cost"`
	Children      []Node  `json:"children,omitempty"`
	IsBottleneck  bool    `json:"isBottleneck,omitempty"`
	Table         string  `json:"table,omitempty"`
	IndexName     string  `json:"indexName,omitempty"`
	EstimatedRows float64 `json:"estimatedRows,omitempty"`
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

// Candidate is a ranked index recommendation with projected impact.
type Candidate struct {
	DDL              string  `json:"ddl"`
	ProjectedCost    float64 `json:"projectedCost"`
	CostReductionPct float64 `json:"costReductionPct"`
	EstimatedSizeKb  float64 `json:"estimatedSizeKb"`
	WriteOverheadPct float64 `json:"writeOverheadPct"`
	Index            catalog.Index `json:"index"`
}

// PlanTreeResult holds structured operator trees for baseline and projected plans.
type PlanTreeResult struct {
	Baseline  Node `json:"baseline"`
	Projected Node `json:"projected"`
}

// Result is the what-if answer returned to the runtime.
type Result struct {
	Before       Plan            `json:"before"`
	After        Plan            `json:"after"`
	DeltaPercent float64         `json:"deltaPercent"`
	Recommended  []catalog.Index `json:"recommended"`
	ExportSQL    string          `json:"exportSql"`
	Spec         PlanSpec        `json:"spec"`
	PlanTree     *PlanTreeResult `json:"planTree,omitempty"`
	Candidates   []Candidate     `json:"candidates,omitempty"`
}

func selectivity(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || v > 1 {
		return DefaultSelectivity
	}
	return v
}

func SeqScan(t catalog.Table, sel float64) Node {
	rows := float64(t.Rows) * sel
	return Node{
		Op:            "SeqScan",
		Relation:      t.Name,
		Table:         t.Name,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         t.Pages(),
		Cost:          t.Pages() + float64(t.Rows)*CPUPerRow,
	}
}

func IndexScan(t catalog.Table, idx catalog.Index, sel float64) Node {
	height := math.Log2(math.Max(t.Pages(), 2)) + 1
	rows := float64(t.Rows) * sel
	cost := height + float64(t.Rows)*sel*(RandomPageCost+CPUPerRow)
	return Node{
		Op:            "IndexScan",
		Relation:      t.Name,
		Table:         t.Name,
		Index:         idx.Name,
		IndexName:     idx.Name,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         height,
		Cost:          cost,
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
	rows := math.Max(left.Rows, right.Rows) * sel
	return Node{
		Op:            op,
		Relation:      left.Relation + " ⋈ " + right.Relation,
		Table:         left.Table,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         left.Pages + right.Pages,
		Cost:          total,
		Children:      []Node{left, right},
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

func cloneNode(n Node) Node {
	c := n
	if len(n.Children) > 0 {
		c.Children = make([]Node, len(n.Children))
		for i, ch := range n.Children {
			c.Children[i] = cloneNode(ch)
		}
	}
	return c
}

func selfCost(n Node) float64 {
	if len(n.Children) == 0 {
		return n.Cost
	}
	sum := n.Cost
	for _, ch := range n.Children {
		sum -= ch.Cost
	}
	if sum < 0 {
		return 0
	}
	return sum
}

func markBottleneck(n *Node) {
	// Mark the highest self-cost node; ties prefer scans over joins.
	var best *Node
	var bestCost float64
	var bestIsScan bool
	var walk func(*Node)
	walk = func(cur *Node) {
		sc := selfCost(*cur)
		isScan := cur.Op == "SeqScan" || cur.Op == "IndexScan" || cur.Op == "IndexOnlyScan"
		if best == nil || sc > bestCost || (sc == bestCost && isScan && !bestIsScan) {
			best = cur
			bestCost = sc
			bestIsScan = isScan
		}
		for i := range cur.Children {
			walk(&cur.Children[i])
		}
	}
	walk(n)
	if best != nil {
		best.IsBottleneck = true
	}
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
		add(&raw, cand{idx: catalog.Index{Name: "idx_" + spec.Table + "_" + spec.FilterColumn, Table: spec.Table, Columns: []string{spec.FilterColumn}}})
	}
	// 2) Composite join+filter index when join exists.
	if len(spec.Joins) > 0 && spec.FilterColumn != "" {
		j := spec.Joins[0]
		if j.Column != "" {
			add(&raw, cand{idx: catalog.Index{Name: "idx_" + spec.Table + "_" + spec.FilterColumn + "_" + j.Column, Table: spec.Table, Columns: []string{spec.FilterColumn, j.Column}}})
			add(&raw, cand{idx: catalog.Index{Name: "idx_" + j.Table + "_" + j.Column + "_" + spec.FilterColumn, Table: j.Table, Columns: []string{j.Column, spec.FilterColumn}}})
		}
		// Single-column join key on joined table.
		if j.Column != "" {
			add(&raw, cand{idx: catalog.Index{Name: "idx_" + j.Table + "_" + j.Column, Table: j.Table, Columns: []string{j.Column}}})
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
		name := "idx_" + spec.Table + "_" + strings.Join(cols, "_") + "_cover"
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
		scoredOut = append(scoredOut, scored{candidate: Candidate{
			DDL:              IndexDDL(tbl, c.idx),
			ProjectedCost:    math.Round(after.Total*100) / 100,
			CostReductionPct: math.Round(reduction*100) / 100,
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

	// Build structured plan trees with bottleneck markers.
	baseTree := cloneNode(before.Root)
	markBottleneck(&baseTree)
	projTree := cloneNode(best.Root)
	// Mark bottleneck on projected only when still expensive relative to before.
	if best.Total >= before.Total*0.95 {
		markBottleneck(&projTree)
	}
	res.PlanTree = &PlanTreeResult{Baseline: baseTree, Projected: projTree}
	res.Candidates = buildCandidates(cat, spec, before)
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
