package cost

import (
	"math"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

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

// ColumnarPages is the page count a columnar scan reads when the query projects
// only `referenced` of the table's columns. A row store ignores the width.
func ColumnarPages(t catalog.Table, referenced int) float64 {
	pages := t.Pages()
	cols := len(t.Columns)
	if cols == 0 || referenced <= 0 || referenced >= cols {
		return pages
	}
	return math.Max(1, math.Ceil(pages*float64(referenced)/float64(cols)))
}

// SeqScanColumns is SeqScan with DuckDB's columnar projection: only the
// referenced columns are read, so the pages (not the row estimate) shrink.
func SeqScanColumns(t catalog.Table, sel float64, referenced int) Node {
	rows := float64(t.Rows) * sel
	pages := ColumnarPages(t, referenced)
	return Node{
		Op:            "SeqScan",
		Relation:      t.Name,
		Table:         t.Name,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         pages,
		Cost:          pages + float64(t.Rows)*CPUPerRow,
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
		Order:         indexOrder(idx),
	}
}

// indexOrder is the guaranteed leading order of an index scan. It is a copy so
// a plan node never aliases catalog metadata.
func indexOrder(idx catalog.Index) []string {
	if len(idx.Columns) == 0 {
		return nil
	}
	return append([]string{}, idx.Columns...)
}

// OrderSatisfies reports whether `have` starts with every column in `want`.
// Matching is case-insensitive: SQL identifiers are not case-sensitive here.
func OrderSatisfies(have, want []string) bool {
	if len(want) == 0 {
		return true
	}
	if len(have) < len(want) {
		return false
	}
	for i := range want {
		if !strings.EqualFold(have[i], want[i]) {
			return false
		}
	}
	return true
}

// SortCost is the deterministic N log N charge for sorting `rows` tuples. The
// floor of two rows keeps the logarithm defined for an empty input.
func SortCost(rows float64) float64 {
	if rows < 2 {
		rows = 2
	}
	return rows * math.Log2(rows) * CPUPerRow
}

// IndexScanProfile is IndexScan with the dialect's physical lookup charge. A
// covering index (INCLUDE, or a composite SQLite index) skips the heap fetch;
// PostgreSQL still pays the MVCC visibility-map check on an index-only scan.
func IndexScanProfile(t catalog.Table, idx catalog.Index, sel float64, p Profile) Node {
	height := math.Log2(math.Max(t.Pages(), 2)) + 1
	rows := float64(t.Rows) * sel
	covering := idx.Covering || len(idx.Include) > 0
	cost := height + rows*(RandomPageCost+CPUPerRow)
	if covering {
		cost += rows * p.MVCCPenalty
	} else {
		cost += rows * p.HeapFetch
	}
	op := "IndexScan"
	if covering && p.SupportsInclude {
		op = "IndexOnlyScan"
	}
	return Node{
		Op:            op,
		Relation:      t.Name,
		Table:         t.Name,
		Index:         idx.Name,
		IndexName:     idx.Name,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         height,
		Cost:          cost,
		Order:         indexOrder(idx),
	}
}

// SeqScanProfile is SeqScan with the dialect's page size when the table does
// not declare one. A columnar profile reads only the projected width.
func SeqScanProfile(t catalog.Table, sel float64, p Profile) Node {
	return SeqScanProfileWidth(t, sel, p, 0)
}

// SeqScanProfileWidth is SeqScanProfile with an explicit projected width.
// referenced <= 0 keeps the conservative default.
func SeqScanProfileWidth(t catalog.Table, sel float64, p Profile, referenced int) Node {
	if t.PageSize <= 0 && p.PageSize > 0 {
		t.PageSize = p.PageSize
	}
	if p.Columnar {
		if referenced <= 0 {
			referenced = columnarWidth(t)
		}
		return SeqScanColumns(t, sel, referenced)
	}
	return SeqScan(t, sel)
}

// partialApplies reports whether a predicate matching the index's WHERE clause
// is present for this table. The comparison is textual because the index stores
// its predicate as DDL text; it is deliberately conservative.
func partialApplies(where string, spec PlanSpec, table string) bool {
	lowered := strings.ToLower(where)
	for _, pred := range spec.Predicates {
		if !strings.EqualFold(pred.Table, table) || pred.Column == "" {
			continue
		}
		switch pred.Op {
		case "IS NULL":
			if strings.Contains(lowered, strings.ToLower(pred.Column+" is null")) {
				return true
			}
		case "=":
			if pred.Value != "" && strings.Contains(lowered, strings.ToLower(pred.Column+" = "+pred.Value)) {
				return true
			}
		}
	}
	return false
}

// projectedWidth is how many columns PlanSpec says this table must read. Zero
// means the lowering did not record a projection and the caller falls back.
func projectedWidth(spec PlanSpec, table string) int {
	for _, p := range spec.Projection {
		if strings.EqualFold(p.Table, table) {
			return len(p.Columns)
		}
	}
	return 0
}

func columnarWidth(t catalog.Table) int {
	// A projection the caller did not name: assume three columns, which is a
	// conservative width for a columnar scan.
	if len(t.Columns) < 3 {
		return len(t.Columns)
	}
	return 3
}

// BestScanProfile is BestScan under one dialect's physical model. DuckDB never
// chooses an ART index: its row-group scan wins on analytical predicates.
func BestScanProfile(t catalog.Table, column string, sel float64, dialect string) Node {
	return BestScanProfileWidth(t, column, sel, dialect, 0)
}

// BestScanProfileWidth is BestScanProfile with an explicit projected width for
// the columnar scan fallback.
func BestScanProfileWidth(t catalog.Table, column string, sel float64, dialect string, referenced int) Node {
	p := ProfileFor(dialect)
	best := SeqScanProfileWidth(t, sel, p, referenced)
	if p.Columnar {
		return best
	}
	for _, idx := range t.Indexes {
		if column != "" && (len(idx.Columns) == 0 || !strings.EqualFold(idx.Columns[0], column)) {
			continue
		}
		if cand := IndexScanProfile(t, idx, sel, p); cand.Cost < best.Cost {
			best = cand
		}
	}
	return best
}

// bestScanForSpec chooses the cheapest path using every predicate recorded for
// the base table, not only FilterColumn. A partial or expression index is
// matched by its leading key text; the existing index-scan formula then scores
// it on that predicate's selectivity. That is an approximation: the model does
// not price the WHERE predicate's extra row reduction separately.
func bestScanForSpec(t catalog.Table, spec PlanSpec, p Profile, referenced int) Node {
	best := SeqScanProfileWidth(t, selectivity(spec.Selectivity), p, referenced)
	if p.Columnar {
		return best
	}
	tried := map[string]bool{}
	try := func(column string, sel float64) {
		column = strings.TrimSpace(column)
		if column == "" {
			return
		}
		key := strings.ToLower(column)
		if tried[key] {
			return
		}
		tried[key] = true
		for _, idx := range t.Indexes {
			if len(idx.Columns) == 0 || !strings.EqualFold(idx.Columns[0], column) {
				continue
			}
			if idx.Where != "" && !partialApplies(idx.Where, spec, t.Name) {
				continue // a partial index only answers its own predicate
			}
			if cand := IndexScanProfile(t, idx, selectivity(sel), p); cand.Cost < best.Cost {
				best = cand
			}
		}
	}
	for _, pred := range spec.Predicates {
		if pred.Table != "" && !strings.EqualFold(pred.Table, spec.Table) {
			continue
		}
		switch pred.Sargability {
		case SargableEQ, SargableIn, SargableRange:
			try(pred.Column, pred.Selectivity)
		case NonSargableFunc:
			// Only an expression index can serve a function-wrapped column.
			try(pred.Expr, pred.Selectivity)
		}
	}
	try(spec.FilterColumn, spec.Selectivity)
	if best.Op != "SeqScan" {
		// Cost is charged on the probing predicate, but the output row count is
		// the whole block's selectivity so joins are not under-sized.
		rows := float64(t.Rows) * selectivity(spec.Selectivity)
		best.Rows, best.EstimatedRows = rows, rows
	}
	return best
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

// BestScanColumns is BestScan for a columnar table: the fallback SeqScan reads
// only the projected columns, while an index scan is unchanged.
func BestScanColumns(t catalog.Table, column string, sel float64, referenced int) Node {
	best := SeqScanColumns(t, sel, referenced)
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

// JoinChoice is everything the physical join chooser needs. Left is the outer
// (streamed) input; Right is the inner one. Key and InnerIndexes are set only
// for an equi-join whose inner side is a base relation: a subtree cannot be
// probed by an index, so it leaves them empty.
type JoinChoice struct {
	Left            Node
	Right           Node
	JoinSelectivity float64
	Dialect         string
	Key             string          // equi-join key column, "" when none
	InnerIndexes    []catalog.Index // inner base table indexes
	InnerPages      float64         // inner table page count, for index height
}

// Join picks between a hash join and a tuple nested loop and sizes the output
// with the caller's join selectivity. The fixed build penalty is what makes the
// nested loop win on small inputs.
func Join(left, right Node, joinSelectivity float64) Node {
	return JoinDialect(left, right, joinSelectivity, "")
}

// JoinEstimate is the chosen join operator, total cost and output rows without
// materializing a Node. The planner's subset DP scores millions of candidates
// with it and only builds the winning tree.
func JoinEstimate(left, right Node, joinSelectivity float64, dialect string) (op string, total, rows float64) {
	return ChooseJoin(JoinChoice{
		Left: left, Right: right, JoinSelectivity: joinSelectivity, Dialect: dialect,
	})
}

// ChooseJoin picks the cheapest physical join: an index nested loop when the
// inner index leads with the join key, a merge join when an input already
// carries the join-key order, otherwise the hash/nested-loop choice. A merge
// that has to sort an input pays that sort in its cost.
func ChooseJoin(c JoinChoice) (op string, total, rows float64) {
	sel := selectivity(c.JoinSelectivity)
	buildSide := math.Min(c.Left.Rows, c.Right.Rows)
	hash := c.Left.Cost + c.Right.Cost + HashBuildPenalty + (c.Left.Rows+c.Right.Rows+buildSide)*CPUPerRow
	nested := c.Left.Cost + c.Right.Cost + c.Left.Rows*c.Right.Rows*CPUPerRow

	op, total = "HashJoin", hash
	if nested < hash {
		op, total = "NestedLoop", nested
	}
	if c.Dialect == DialectDuckDB && op == "HashJoin" {
		// DuckDB's vectorized hash join spills when the build side exceeds the
		// vector budget; a nested loop already streams its inner side.
		buildBytes := buildSide * DuckDBBuildRowBytes
		if buildBytes > DuckDBVectorBudgetBytes {
			self := total - c.Left.Cost - c.Right.Cost
			if self < 0 {
				self = 0
			}
			total = c.Left.Cost + c.Right.Cost + self*DuckDBSpillPenalty
		}
	}

	// DuckDB has no B-tree/index-loop or sort-merge physical operator in this
	// model; its columnar hash join is the only join profile.
	if c.Key != "" && !ProfileFor(c.Dialect).Columnar {
		merge := mergeCost(c)
		if merge < total {
			op, total = "MergeJoin", merge
		}
		if idx, ok := leadingIndex(c.InnerIndexes, c.Key); ok && c.Left.Rows <= c.Right.Rows {
			probe := RandomPageCost
			if idx.Covering || len(idx.Include) > 0 {
				probe = CPUPerRow // the index answers the join key: no heap fetch
			}
			height := math.Log2(math.Max(c.InnerPages, 2)) + 1
			inlj := c.Left.Cost + c.Left.Rows*(height+probe+CPUPerRow)
			if inlj < total {
				op, total = "IndexNestedLoopJoin", inlj
			}
		}
	}

	rows = math.Max(c.Left.Rows, c.Right.Rows) * sel
	return op, total, rows
}

// mergeCost prices both inputs plus merge CPU, charging a sort for any input
// that does not already produce the join-key order. A merge join needs at least
// one ordered input; two unordered sides are not a merge candidate.
func mergeCost(c JoinChoice) float64 {
	want := []string{c.Key}
	orderedLeft := OrderSatisfies(c.Left.Order, want)
	orderedRight := OrderSatisfies(c.Right.Order, want)
	if !orderedLeft && !orderedRight {
		return math.Inf(1)
	}
	total := c.Left.Cost + c.Right.Cost + (c.Left.Rows+c.Right.Rows)*CPUPerRow
	if !orderedLeft {
		total += SortCost(c.Left.Rows)
	}
	if !orderedRight {
		total += SortCost(c.Right.Rows)
	}
	return total
}

// leadingIndex finds the B-tree index whose leading column is the join key.
func leadingIndex(indexes []catalog.Index, key string) (catalog.Index, bool) {
	for _, idx := range indexes {
		if len(idx.Columns) > 0 && strings.EqualFold(idx.Columns[0], key) {
			return idx, true
		}
	}
	return catalog.Index{}, false
}

// JoinDialect is Join under one dialect's physical model.
func JoinDialect(left, right Node, joinSelectivity float64, dialect string) Node {
	return JoinNode(JoinChoice{
		Left: left, Right: right, JoinSelectivity: joinSelectivity, Dialect: dialect,
	})
}

// JoinNode materializes the physical join ChooseJoin selected. Only a merge
// join carries an order: it emits its key order, while a hash/nested/index-loop
// join does not preserve one.
func JoinNode(c JoinChoice) Node {
	op, total, rows := ChooseJoin(c)
	var order []string
	if op == "MergeJoin" && c.Key != "" {
		order = []string{c.Key}
	}
	return Node{
		Op:            op,
		Relation:      c.Left.Relation + " ⋈ " + c.Right.Relation,
		Table:         c.Left.Table,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         c.Left.Pages + c.Right.Pages,
		Cost:          total,
		Children:      []Node{c.Left, c.Right},
		Order:         order,
	}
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

// UsesIndexScan reports whether any node in the tree probes an index. A
// no-candidate outcome on an indexed plan is "already optimal", not a scan.
func UsesIndexScan(n Node) bool {
	if n.Op == "IndexScan" || n.Op == "IndexOnlyScan" {
		return true
	}
	for _, child := range n.Children {
		if UsesIndexScan(child) {
			return true
		}
	}
	return false
}

// MarkBottleneck marks the highest self-cost node so a planner outside this
// package can label the summary without duplicating the tie-break rule.
func MarkBottleneck(n *Node) { markBottleneck(n) }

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
