package planner

import (
	"math"
	"sort"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

// BeamWidth is the beam search width for blocks above the DPsub cutoff.
const BeamWidth = 16

// relation is one scan candidate inside a block. whenFirst is the scan when the
// relation starts the join plan; whenJoined is the scan used when it is joined
// onto an existing subtree. Keeping both is what lets the ordered PlanSpec
// reproduce exactly the node the orderer chose.
type relation struct {
	ref        string
	catName    string // base catalog name, "" for a derived/CTE relation
	table      catalog.Table
	dialect    string
	keyCol     string
	keySel     float64
	filterCol  string
	filterSel  float64
	whenFirst  cost.Node
	whenJoined cost.Node
}

func (e *env) buildRelations(sources []*source, spec cost.PlanSpec, body *sqlparse.SelectStmt) ([]relation, error) {
	widths := make(map[*source]int, len(sources))
	for _, s := range sources {
		widths[s] = referencedColumns(body, sources, s)
	}

	from, ok := sourceNamed(sources, spec.Table)
	if !ok {
		return nil, errorUnknownRelation(spec.Table)
	}
	rel := relation{ref: from.ref, table: from.table, dialect: from.table.Dialect}
	if from.base {
		rel.catName = from.baseName
	}
	rel.filterCol = spec.FilterColumn
	rel.filterSel = spec.Selectivity
	if rel.filterSel <= 0 {
		rel.filterSel = 1
	}
	rel.keyCol, rel.keySel = rel.filterCol, rel.filterSel
	rel.whenFirst = e.partitionAwareScan(scanSource(from, rel.filterCol, rel.filterSel, widths[from]), body.Where, sources, from)
	rel.whenJoined = rel.whenFirst

	rels := []relation{rel}
	for _, join := range spec.Joins {
		src, ok := sourceNamed(sources, join.Table)
		if !ok {
			return nil, errorUnknownRelation(join.Table)
		}
		joined := relation{ref: src.ref, table: src.table, dialect: src.table.Dialect}
		if src.base {
			joined.catName = src.baseName
		}
		joined.filterCol, joined.filterSel, _ = ownFilter(body.Where, sources, src)
		if joined.filterSel <= 0 {
			joined.filterSel = 1
		}
		joined.keyCol = join.Column
		joined.keySel = join.Selectivity
		if joined.keySel <= 0 {
			joined.keySel = 1
		}
		joined.whenFirst = e.partitionAwareScan(scanSource(src, joined.filterCol, joined.filterSel, widths[src]), body.Where, sources, src)
		joined.whenJoined = e.partitionAwareScan(scanSource(src, joined.keyCol, joined.keySel, widths[src]), body.Where, sources, src)
		rels = append(rels, joined)
	}
	return rels, nil
}

// scanSource wraps a CTE/derived relation's own plan in a scan node so the
// memoised block's cost and operators stay visible in the parent plan. A
// columnar base table reads only the block's referenced columns.
func scanSource(s *source, column string, sel float64, referenced int) cost.Node {
	var scan cost.Node
	if s.table.Dialect == cost.DialectDuckDB {
		scan = cost.BestScanColumns(s.table, column, sel, referenced)
	} else {
		scan = cost.BestScan(s.table, column, sel)
	}
	if s.base || s.child == nil {
		return scan
	}
	scan.Op = "CTEScan"
	scan.Relation = s.ref
	scan.Cost += s.child.node.Cost
	scan.Children = []cost.Node{s.child.node}
	return scan
}

func errorUnknownRelation(name string) error {
	return &unknownRelationError{name: name}
}

type unknownRelationError struct{ name string }

func (e *unknownRelationError) Error() string {
	return "planner: relation " + e.name + " was not resolved"
}

// partitionAwareScan shrinks a sequential scan when a predicate restricts a
// declared partition key. The row estimate keeps the normal filter selectivity;
// only the pages read are pruned.
func (e *env) partitionAwareScan(scan cost.Node, where sqlparse.Expr, sources []*source, s *source) cost.Node {
	if len(s.table.Partitions) == 0 || where == nil || scan.Op != "SeqScan" {
		return scan
	}
	for _, conj := range splitAnd(where) {
		_, sel, ok := partitionPredicate(conj, sources, s)
		if !ok || sel >= 1 || sel <= 0 {
			continue
		}
		scan.Pages = math.Max(1, scan.Pages*sel)
		scan.Cost = scan.Pages + scan.Rows*cost.CPUPerRow
		e.pruned = true
		e.addFeature("partition_pruning:" + s.ref)
		break
	}
	return scan
}

func partitionPredicate(expr sqlparse.Expr, sources []*source, s *source) (string, float64, bool) {
	var ref sqlparse.ColumnRef
	var sel float64
	switch node := expr.(type) {
	case *sqlparse.CompareExpr:
		if node.Literal == nil || node.Other != nil || node.Subquery != nil {
			return "", 0, false
		}
		ref = node.Column
		col, ok := s.table.Column(ref.Name)
		if !ok {
			return "", 0, false
		}
		sel = sqlparse.PredicateSelectivity(col, node.Op)
	case *sqlparse.LikeExpr:
		ref = node.Column
		col, ok := s.table.Column(ref.Name)
		if !ok {
			return "", 0, false
		}
		sel = sqlparse.LikeSelectivity(col, node.Pattern.Text)
	case *sqlparse.BetweenExpr:
		ref = node.Column
		col, ok := s.table.Column(ref.Name)
		if !ok {
			return "", 0, false
		}
		sel = sqlparse.PredicateSelectivity(col, ">=")
	default:
		return "", 0, false
	}
	if !columnBelongsTo(ref, sources, s) || !isPartitionColumn(ref.Name, s.table) {
		return "", 0, false
	}
	return ref.Name, sel, true
}

func isPartitionColumn(name string, tbl catalog.Table) bool {
	for _, partition := range tbl.Partitions {
		if partition == name {
			return true
		}
	}
	return false
}

func columnBelongsTo(ref sqlparse.ColumnRef, sources []*source, s *source) bool {
	if ref.Table != "" {
		return ref.Table == s.ref
	}
	found, ok := findSource(sources, ref)
	return ok && found == s
}

// ownFilter finds a WHERE predicate that filters this relation directly, so a
// relation that becomes the first in the join order still gets a selective scan.
func ownFilter(where sqlparse.Expr, sources []*source, s *source) (string, float64, bool) {
	for _, conj := range splitAnd(where) {
		switch node := conj.(type) {
		case *sqlparse.CompareExpr:
			if node.Literal == nil || node.Other != nil || node.Subquery != nil {
				continue
			}
			if !columnBelongsTo(node.Column, sources, s) {
				continue
			}
			col, ok := s.table.Column(node.Column.Name)
			if !ok {
				continue
			}
			return node.Column.Name, sqlparse.PredicateSelectivity(col, node.Op), true
		case *sqlparse.LikeExpr:
			if !columnBelongsTo(node.Column, sources, s) {
				continue
			}
			col, ok := s.table.Column(node.Column.Name)
			if !ok {
				continue
			}
			sel := sqlparse.LikeSelectivity(col, node.Pattern.Text)
			if node.Negated {
				sel = 1 - sel
			}
			return node.Column.Name, sel, true
		case *sqlparse.InExpr:
			if node.Subquery != nil || !columnBelongsTo(node.Column, sources, s) {
				continue
			}
			col, ok := s.table.Column(node.Column.Name)
			if !ok {
				continue
			}
			sel := 0.0
			for range node.Values {
				eq := sqlparse.PredicateSelectivity(col, "=")
				sel = sel + eq - sel*eq
			}
			return node.Column.Name, sel, true
		case *sqlparse.FuncCompareExpr:
			if node.Other != nil {
				continue // join predicate, not a filter on this relation
			}
			if columnBelongsTo(node.Column, sources, s) {
				return "", cost.DefaultSelectivity, true
			}
		case *sqlparse.ArithExpr:
			if columnBelongsTo(node.Column, sources, s) {
				return "", cost.DefaultSelectivity, true
			}
		case *sqlparse.BetweenExpr:
			if !columnBelongsTo(node.Column, sources, s) {
				continue
			}
			col, ok := s.table.Column(node.Column.Name)
			if !ok {
				continue
			}
			sel := sqlparse.PredicateSelectivity(col, ">=")
			if node.Negated {
				sel = 1 - sel
			}
			return node.Column.Name, sel, true
		case *sqlparse.IsNullExpr:
			if columnBelongsTo(node.Column, sources, s) {
				return node.Column.Name, cost.DefaultSelectivity, true
			}
		case *sqlparse.ChainExpr:
			if columnBelongsTo(node.Column, sources, s) {
				return node.Column.Name, cost.DefaultSelectivity, true
			}
		}
	}
	return "", 1, false
}

func splitAnd(expr sqlparse.Expr) []sqlparse.Expr {
	if and, ok := expr.(*sqlparse.AndExpr); ok {
		return append(splitAnd(and.Left), splitAnd(and.Right)...)
	}
	if expr == nil {
		return nil
	}
	return []sqlparse.Expr{expr}
}

// referencedColumns counts the distinct columns a block projects, filters or
// joins on one source. DuckDB reads only those columns; a row store ignores it.
func referencedColumns(body *sqlparse.SelectStmt, sources []*source, s *source) int {
	seen := map[string]bool{}
	add := func(ref sqlparse.ColumnRef) {
		if ref.Table != "" {
			if ref.Table == s.ref {
				seen[ref.Name] = true
			}
			return
		}
		if found, ok := findSource(sources, ref); ok && found == s {
			seen[ref.Name] = true
		}
	}
	for _, ref := range body.Select {
		add(ref)
	}
	for _, ref := range body.GroupBy {
		add(ref)
	}
	for _, fn := range body.Aggregates {
		if fn.HasArg {
			add(fn.Column)
		}
	}
	for _, expr := range body.Exprs {
		for _, ref := range expr.Columns {
			add(ref)
		}
	}
	for _, win := range body.Windows {
		if win.HasArg {
			add(win.Column)
		}
		for _, ref := range win.PartitionBy {
			add(ref)
		}
		for _, ref := range win.OrderBy {
			add(ref)
		}
	}
	for _, expr := range []sqlparse.Expr{body.Where, body.Having} {
		collectExprColumns(expr, add)
	}
	for _, join := range body.Joins {
		collectExprColumns(join.On, add)
	}
	return len(seen)
}

func collectExprColumns(expr sqlparse.Expr, add func(sqlparse.ColumnRef)) {
	switch node := expr.(type) {
	case *sqlparse.AndExpr:
		collectExprColumns(node.Left, add)
		collectExprColumns(node.Right, add)
	case *sqlparse.OrExpr:
		collectExprColumns(node.Left, add)
		collectExprColumns(node.Right, add)
	case *sqlparse.CompareExpr:
		add(node.Column)
		if node.Other != nil {
			add(*node.Other)
		}
	case *sqlparse.LikeExpr:
		add(node.Column)
	case *sqlparse.InExpr:
		add(node.Column)
	case *sqlparse.FuncCompareExpr:
		add(node.Column)
		if node.Other != nil {
			add(*node.Other)
		}
	case *sqlparse.ArithExpr:
		add(node.Column)
	case *sqlparse.BetweenExpr:
		add(node.Column)
	case *sqlparse.IsNullExpr:
		add(node.Column)
	case *sqlparse.ChainExpr:
		add(node.Column)
		if node.Other != nil {
			add(*node.Other)
		}
	}
}

// blockDialect picks the vectorized join path for a block that touches DuckDB.
func blockDialect(rels []relation) string {
	for _, rel := range rels {
		if rel.dialect == cost.DialectDuckDB {
			return cost.DialectDuckDB
		}
	}
	return ""
}

// orderLeftDeep returns a deterministic left-deep join order: subset DP up to
// ten relations, beam search with width 16 above that. Ties compare the order
// slice lexicographically, so the same input always yields the same plan.
func orderLeftDeep(rels []relation) ([]int, cost.Node) {
	if len(rels) == 1 {
		return []int{0}, rels[0].whenFirst
	}
	dialect := blockDialect(rels)
	if len(rels) <= 10 {
		return orderDP(rels, dialect)
	}
	return orderBeam(rels, dialect)
}

type planState struct {
	mask  int
	node  cost.Node
	order []int
}

func orderDP(rels []relation, dialect string) ([]int, cost.Node) {
	n := len(rels)
	size := 1 << n
	best := make([]planState, size)
	ok := make([]bool, size)
	for i := 0; i < n; i++ {
		best[1<<i] = planState{mask: 1 << i, node: rels[i].whenFirst, order: []int{i}}
		ok[1<<i] = true
	}
	for mask := 1; mask < size; mask++ {
		if popcount(mask) < 2 {
			continue
		}
		for i := 0; i < n; i++ {
			bit := 1 << i
			if mask&bit == 0 {
				continue
			}
			sub := mask ^ bit
			if !ok[sub] {
				continue
			}
			node := cost.JoinDialect(best[sub].node, rels[i].whenJoined, rels[i].keySel, dialect)
			cand := planState{
				mask:  mask,
				node:  node,
				order: append(append([]int{}, best[sub].order...), i),
			}
			if !ok[mask] || betterPlan(cand, best[mask]) {
				best[mask] = cand
				ok[mask] = true
			}
		}
	}
	return best[size-1].order, best[size-1].node
}

func orderBeam(rels []relation, dialect string) ([]int, cost.Node) {
	n := len(rels)
	beam := make([]planState, 0, n)
	for i := 0; i < n; i++ {
		beam = append(beam, planState{mask: 1 << i, node: rels[i].whenFirst, order: []int{i}})
	}
	sortPlans(beam)
	if len(beam) > BeamWidth {
		beam = beam[:BeamWidth]
	}

	for step := 2; step <= n; step++ {
		byMask := map[int]planState{}
		for _, state := range beam {
			for i := 0; i < n; i++ {
				bit := 1 << i
				if state.mask&bit != 0 {
					continue
				}
				node := cost.JoinDialect(state.node, rels[i].whenJoined, rels[i].keySel, dialect)
				cand := planState{
					mask:  state.mask | bit,
					node:  node,
					order: append(append([]int{}, state.order...), i),
				}
				if prev, exists := byMask[cand.mask]; !exists || betterPlan(cand, prev) {
					byMask[cand.mask] = cand
				}
			}
		}
		next := make([]planState, 0, len(byMask))
		for _, state := range byMask {
			next = append(next, state)
		}
		sortPlans(next)
		if len(next) > BeamWidth {
			next = next[:BeamWidth]
		}
		beam = next
	}
	if len(beam) == 0 {
		return []int{0}, rels[0].whenFirst
	}
	return beam[0].order, beam[0].node
}

func popcount(v int) int {
	count := 0
	for v != 0 {
		v &= v - 1
		count++
	}
	return count
}

func betterPlan(a, b planState) bool {
	if a.node.Cost != b.node.Cost {
		return a.node.Cost < b.node.Cost
	}
	return lessOrder(a.order, b.order)
}

func lessOrder(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

func sortPlans(plans []planState) {
	sort.SliceStable(plans, func(i, j int) bool {
		if plans[i].node.Cost != plans[j].node.Cost {
			return plans[i].node.Cost < plans[j].node.Cost
		}
		return lessOrder(plans[i].order, plans[j].order)
	})
}

// projectSpec turns the chosen order back into the PlanSpec cost.Project
// understands. It stays valid only when every relation is a base table.
func projectSpec(rels []relation, order []int) (cost.PlanSpec, bool) {
	projectable := true
	for _, rel := range rels {
		if rel.catName == "" {
			projectable = false
			break
		}
	}
	first := rels[order[0]]
	spec := cost.PlanSpec{Table: first.catName, FilterColumn: first.filterCol, Selectivity: first.filterSel}
	if spec.Selectivity <= 0 {
		spec.Selectivity = 1
	}
	for _, idx := range order[1:] {
		rel := rels[idx]
		spec.Joins = append(spec.Joins, cost.JoinSpec{Table: rel.catName, Column: rel.keyCol, Selectivity: rel.keySel})
	}
	return spec, projectable
}
