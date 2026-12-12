package planner

import (
	"math"
	"math/bits"
	"sort"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

// BeamWidth is the beam search width for blocks above the DP cutoff.
const BeamWidth = 16

// dpCutoff is the largest relation count the bushy subset DP enumerates. The
// DP visits every bipartition of every subset, O(3^n); 3^12 = 531441 stays
// practical in the Wasm worker, 3^13 does not.
const dpCutoff = 12

// relation is one scan candidate inside a block. whenFirst is the scan when the
// relation starts the join plan; whenJoined is the scan used when it is joined
// onto an existing subtree. Keeping both is what lets the ordered PlanSpec
// reproduce exactly the node the orderer chose.
type relation struct {
	ref        string
	catName    string // base catalog name, "" for a derived/CTE relation
	table      catalog.Table
	dialect    string
	kind       string // "CROSS"/"FULL" for a join with no key column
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
	rel.whenFirst = e.partitionAwareScan(e.scanSource(from, rel.filterCol, rel.filterSel, widths[from]), body.Where, sources, from)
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
		joined.kind = join.Kind
		if joined.keySel <= 0 {
			joined.keySel = 1
		}
		joined.whenFirst = e.partitionAwareScan(e.scanSource(src, joined.filterCol, joined.filterSel, widths[src]), body.Where, sources, src)
		joined.whenJoined = e.partitionAwareScan(e.scanSource(src, joined.keyCol, joined.keySel, widths[src]), body.Where, sources, src)
		rels = append(rels, joined)
	}
	return rels, nil
}

// scanSource wraps a CTE/derived relation's own plan in a scan node so the
// memoised block's cost and operators stay visible in the parent plan. A
// columnar base table reads only the block's referenced columns.
func (e *env) scanSource(s *source, column string, sel float64, referenced int) cost.Node {
	var scan cost.Node
	if s.table.Dialect == cost.DialectDuckDB {
		scan = cost.BestScanColumns(s.table, column, sel, referenced)
	} else {
		scan = cost.BestScan(s.table, column, sel)
	}
	scan.RowBytes = s.table.RowBytes()
	if cols := len(s.table.Columns); cols > 0 && referenced > 0 && referenced < cols {
		scan.ProjectedBytes = scan.RowBytes * referenced / cols
		if scan.ProjectedBytes < scan.RowBytes {
			e.addFeature("projection_pruned:" + s.ref)
		}
	} else if cols > 0 {
		scan.ProjectedBytes = scan.RowBytes
	}
	if s.base || s.child == nil {
		return scan
	}
	scan.Op = "CTEScan"
	scan.Relation = s.ref
	scan.Order = nil // a CTE materialises; its output order is not guaranteed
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
		for _, col := range fn.Columns {
			add(col)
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
		for _, col := range win.Columns {
			add(col)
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

// labeledJoin costs a join and renames the node for the join kinds the cost
// model cannot express with a key column. FULL keeps inner/cross cost: null
// handling is not modelled.
func labeledJoin(left cost.Node, rel relation, dialect string) cost.Node {
	node := cost.JoinNode(joinChoice(left, rel, dialect))
	switch rel.kind {
	case "CROSS":
		node.Op = "CrossJoin"
		node.Order = nil
	case "FULL":
		node.Op = "FullJoin"
		node.Order = nil
	}
	return node
}

// joinChoice feeds the physical chooser the inner relation's index metadata and
// join key. A CROSS/FULL or non-equi join has no key, so it keeps the generic
// cost and never claims an index loop or merge.
func joinChoice(left cost.Node, rel relation, dialect string) cost.JoinChoice {
	choice := cost.JoinChoice{
		Left: left, Right: rel.whenJoined,
		JoinSelectivity: rel.keySel, Dialect: dialect,
	}
	if rel.kind == "" && rel.keyCol != "" {
		choice.Key = rel.keyCol
		choice.InnerIndexes = rel.table.Indexes
		choice.InnerPages = rel.table.Pages()
	}
	return choice
}

// orderLeftDeep returns a deterministic join order: bushy subset DP up to
// dpCutoff relations, left-deep beam search with width 16 above that. The
// returned bool reports whether the chosen tree is bushy, which the caller must
// treat as unreplayable by the left-deep PlanSpec projector. Ties compare the
// order slice lexicographically, so the same input always yields the same plan.
func orderLeftDeep(rels []relation) ([]int, cost.Node, bool) {
	if len(rels) == 1 {
		return []int{0}, rels[0].whenFirst, false
	}
	dialect := blockDialect(rels)
	var order []int
	var node cost.Node
	var bushy bool
	if len(rels) <= dpCutoff {
		order, node, bushy = orderDP(rels, dialect)
	} else {
		order, node = orderBeam(rels, dialect)
	}
	// With two relations the single join is the CROSS/FULL join even when the
	// optimizer starts from the CROSS/FULL side and attaches the other relation.
	if len(order) == 2 && node.Op != "CrossJoin" && node.Op != "FullJoin" {
		switch rels[order[0]].kind {
		case "CROSS":
			node.Op = "CrossJoin"
		case "FULL":
			node.Op = "FullJoin"
		}
	}
	return order, node, bushy
}

type planState struct {
	mask  int
	node  cost.Node
	order []int
	bushy bool
}

// orderDP enumerates bipartitions on top of the exact left-deep candidates.
// Every subset still tries attaching one relation (so the old DP's plans and
// scan choices are preserved), then every split into two multi-relation halves
// is tried too. Bushy splits keep the lowest set bit in `sub`, so each partition
// is visited once; join cost is symmetric, so the mirrored split it drops has
// the same cost. Left-deep candidates run first, so an equal-cost tie keeps the
// replayable shape.
func orderDP(rels []relation, dialect string) ([]int, cost.Node, bool) {
	n := len(rels)
	size := 1 << n
	best := make([]planState, size)
	ok := make([]bool, size)
	for i := 0; i < n; i++ {
		mask := 1 << i
		best[mask] = planState{mask: mask, node: rels[i].whenFirst, order: []int{i}}
		ok[mask] = true
	}
	for mask := 1; mask < size; mask++ {
		k := bits.OnesCount(uint(mask))
		if k < 2 {
			continue
		}
		// Left-deep: attach one relation to an optimized subtree.
		for i := 0; i < n; i++ {
			bit := 1 << i
			if mask&bit == 0 {
				continue
			}
			sub := mask ^ bit
			if !ok[sub] {
				continue
			}
			left := best[sub]
			cand := planState{
				mask:  mask,
				node:  labeledJoin(left.node, rels[i], dialect),
				bushy: left.bushy,
			}
			if !ok[mask] || betterAppend(left.order, i, cand, best[mask]) {
				cand.order = appendOrder(left.order, i)
				best[mask] = cand
				ok[mask] = true
			}
		}
		// Bushy: join two already-multi-relation halves.
		if k < 4 {
			continue
		}
		// Split rest around the lowest set bit: each partition is visited once.
		low := mask & -mask
		rest := mask ^ low
		for subRest := rest; subRest > 0; subRest = (subRest - 1) & rest {
			sub := subRest | low
			other := rest ^ subRest
			if bits.OnesCount(uint(other)) < 2 || !ok[sub] || !ok[other] {
				continue
			}
			left, right := best[sub], best[other]
			if ok[mask] && left.node.Cost+right.node.Cost >= best[mask].node.Cost {
				continue // join adds positive cost, so this split cannot win
			}
			choice := cost.JoinChoice{
				Left: left.node, Right: right.node,
				JoinSelectivity: partitionSelectivity(rels, other),
				Dialect:         dialect,
				Key:             partitionKey(rels, other),
			}
			cand := planState{
				mask:  mask,
				node:  cost.JoinNode(choice),
				bushy: true, // two multi-relation halves cannot be replayed left-deep
			}
			if !ok[mask] || betterCandidate(left.order, right.order, cand, best[mask]) {
				cand.order = concatOrders(left.order, right.order)
				best[mask] = cand
				ok[mask] = true
			}
		}
	}
	final := best[size-1]
	return final.order, final.node, final.bushy
}

// partitionSelectivity estimates the join selectivity for a bushy split. The
// keySel of a relation is the predicate that joins it onto the growing left
// side; for two multi-relation halves no single predicate exists, so the minimum
// positive keySel in `other` is used as a deterministic representative. This is
// an estimate, clamped to (0,1] so a zero never divides or zeroes the join.
func partitionSelectivity(rels []relation, other int) float64 {
	sel := 0.0
	for m := other; m != 0; m &= m - 1 {
		k := rels[bits.TrailingZeros(uint(m))].keySel
		if k > 0 && (sel == 0 || k < sel) {
			sel = k
		}
	}
	if sel <= 0 || sel > 1 {
		return 1
	}
	return sel
}

// partitionKey picks the representative join key of a bushy split: the first
// non-empty key in the right half, the same relation partitionSelectivity uses.
// It is best effort: a split of two subtrees has no single declared predicate.
func partitionKey(rels []relation, other int) string {
	for m := other; m != 0; m &= m - 1 {
		rel := rels[bits.TrailingZeros(uint(m))]
		if rel.kind == "" && rel.keyCol != "" {
			return rel.keyCol
		}
	}
	return ""
}

func appendOrder(order []int, v int) []int {
	out := make([]int, 0, len(order)+1)
	out = append(out, order...)
	return append(out, v)
}

// betterAppend compares a candidate that appends v to order against cur without
// allocating the candidate order.
func betterAppend(order []int, v int, cand, cur planState) bool {
	if cand.node.Cost != cur.node.Cost {
		return cand.node.Cost < cur.node.Cost
	}
	for i, x := range order {
		if x != cur.order[i] {
			return x < cur.order[i]
		}
	}
	return v < cur.order[len(order)]
}

func concatOrders(a, b []int) []int {
	out := make([]int, 0, len(a)+len(b))
	out = append(out, a...)
	return append(out, b...)
}

// lessConcat compares the concatenation of left and right against cur without
// allocating: the candidate order is only materialized when it wins.
func lessConcat(left, right, cur []int) bool {
	i := 0
	for _, v := range left {
		if v != cur[i] {
			return v < cur[i]
		}
		i++
	}
	for _, v := range right {
		if v != cur[i] {
			return v < cur[i]
		}
		i++
	}
	return false
}

func betterCandidate(left, right []int, cand, cur planState) bool {
	if cand.node.Cost != cur.node.Cost {
		return cand.node.Cost < cur.node.Cost
	}
	return lessConcat(left, right, cur.order)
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
				node := labeledJoin(state.node, rels[i], dialect)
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
// understands. It stays valid only when every relation is a base table. The
// lowered spec's predicates/order/projection are expressed against local aliases
// and are remapped onto catalog names here.
func projectSpec(rels []relation, order []int, lowered cost.PlanSpec) (cost.PlanSpec, bool) {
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
		spec.Joins = append(spec.Joins, cost.JoinSpec{
			Table: rel.catName, Column: rel.keyCol, Selectivity: rel.keySel, Kind: rel.kind,
		})
	}
	spec.Predicates = remapPredicates(rels, lowered.Predicates)
	spec.OrderBy = remapOrders(rels, lowered.OrderBy)
	spec.GroupBy = remapOrders(rels, lowered.GroupBy)
	spec.Projection = remapProjection(rels, lowered.Projection)
	return spec, projectable
}

// catalogName maps an alias used by the lowered block back to the base table
// name the flat catalog exposes to cost.Project.
func catalogName(rels []relation, ref string) string {
	for _, rel := range rels {
		if rel.ref == ref && rel.catName != "" {
			return rel.catName
		}
	}
	return ref
}

func remapPredicates(rels []relation, in []cost.PredicateSpec) []cost.PredicateSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]cost.PredicateSpec, len(in))
	for i, pred := range in {
		out[i] = pred
		out[i].Table = catalogName(rels, pred.Table)
	}
	return out
}

func remapOrders(rels []relation, in []cost.OrderSpec) []cost.OrderSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]cost.OrderSpec, len(in))
	for i, item := range in {
		out[i] = item
		out[i].Table = catalogName(rels, item.Table)
	}
	return out
}

func remapProjection(rels []relation, in []cost.ProjectionSpec) []cost.ProjectionSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]cost.ProjectionSpec, 0, len(in))
	for _, item := range in {
		out = append(out, cost.ProjectionSpec{
			Table:   catalogName(rels, item.Table),
			Columns: append([]string{}, item.Columns...),
		})
	}
	return out
}
