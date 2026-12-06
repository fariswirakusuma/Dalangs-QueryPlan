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
	}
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
	}
}

// SeqScanProfile is SeqScan with the dialect's page size when the table does
// not declare one. A columnar profile reads only the projected width.
func SeqScanProfile(t catalog.Table, sel float64, p Profile) Node {
	if t.PageSize <= 0 && p.PageSize > 0 {
		t.PageSize = p.PageSize
	}
	if p.Columnar {
		return SeqScanColumns(t, sel, columnarWidth(t))
	}
	return SeqScan(t, sel)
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
	p := ProfileFor(dialect)
	best := SeqScanProfile(t, sel, p)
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
	sel := selectivity(joinSelectivity)
	buildSide := math.Min(left.Rows, right.Rows)
	hash := left.Cost + right.Cost + HashBuildPenalty + (left.Rows+right.Rows+buildSide)*CPUPerRow
	nested := left.Cost + right.Cost + left.Rows*right.Rows*CPUPerRow

	op, total = "HashJoin", hash
	if nested < hash {
		op, total = "NestedLoop", nested
	}
	if dialect == DialectDuckDB && op == "HashJoin" {
		// DuckDB's vectorized hash join spills when the build side exceeds the
		// vector budget; a nested loop already streams its inner side.
		buildBytes := buildSide * DuckDBBuildRowBytes
		if buildBytes > DuckDBVectorBudgetBytes {
			self := total - left.Cost - right.Cost
			if self < 0 {
				self = 0
			}
			total = left.Cost + right.Cost + self*DuckDBSpillPenalty
		}
	}
	rows = math.Max(left.Rows, right.Rows) * sel
	return op, total, rows
}

// JoinDialect is Join under one dialect's physical model.
func JoinDialect(left, right Node, joinSelectivity float64, dialect string) Node {
	op, total, rows := JoinEstimate(left, right, joinSelectivity, dialect)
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
