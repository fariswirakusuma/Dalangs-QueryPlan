package planner

import (
	"math"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

func combineSet(left, right *block, op sqlparse.SetOp) *block {
	var rows float64
	opName := strings.ToUpper(op.Kind)
	switch op.Kind {
	case "UNION":
		rows = left.rows + right.rows
		if op.All {
			opName = "UnionAll"
		} else {
			rows = math.Max(rows*0.8, math.Max(left.rows, right.rows))
			opName = "UnionDistinct"
		}
	case "INTERSECT":
		rows = math.Min(left.rows, right.rows)
		opName = "IntersectDistinct"
	case "EXCEPT":
		rows = math.Max(left.rows-right.rows, left.rows*0.01)
		if rows < 1 {
			rows = 1
		}
		opName = "ExceptDistinct"
	}

	total := left.node.Cost + right.node.Cost + rows*cost.CPUPerRow
	if op.Kind != "UNION" || !op.All {
		total += sortCost(rows)
	}
	node := cost.Node{
		Op:       opName,
		Relation: left.node.Relation + " " + op.Kind + " " + right.node.Relation,
		Rows:     rows,
		Cost:     total,
		Children: []cost.Node{left.node, right.node},
	}
	return &block{
		node:        node,
		rows:        rows,
		output:      left.output,
		tables:      append(append([]string{}, left.tables...), right.tables...),
		correlated:  left.correlated || right.correlated,
		projectable: false,
	}
}

func sortCost(rows float64) float64 { return cost.SortCost(rows) }

// aggregateNode prices GROUP BY. when preordered, the input already arrives in
// group-key order, so a sort aggregate skips the sort entirely.
func aggregateNode(child cost.Node, groups float64, hash, preordered bool, keys []string) cost.Node {
	op := "HashAggregate"
	total := child.Cost + child.Rows*cost.CPUPerRow + groups*cost.CPUPerRow
	var order []string
	if preordered {
		op = "SortAggregate"
		order = append([]string{}, keys...)
	} else if !hash {
		op = "SortAggregate"
		total = child.Cost + sortCost(child.Rows) + child.Rows*cost.CPUPerRow
		order = append([]string{}, keys...)
	}
	return cost.Node{
		Op:            op,
		Relation:      child.Relation,
		Rows:          groups,
		EstimatedRows: groups,
		Pages:         child.Pages,
		Cost:          total,
		Children:      []cost.Node{child},
		Order:         order,
	}
}

// sortNode wraps a child that does not already produce the required order.
func sortNode(child cost.Node, keys []string) cost.Node {
	return cost.Node{
		Op:            "Sort",
		Relation:      child.Relation,
		Rows:          child.Rows,
		EstimatedRows: child.Rows,
		Pages:         child.Pages,
		Cost:          child.Cost + sortCost(child.Rows),
		Children:      []cost.Node{child},
		Order:         append([]string{}, keys...),
	}
}

func filterNode(child cost.Node, op string, sel float64) cost.Node {
	rows := child.Rows * sel
	return cost.Node{
		Op:            op,
		Relation:      child.Relation,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         child.Pages,
		Cost:          child.Cost + child.Rows*cost.CPUPerRow,
		Children:      []cost.Node{child},
		Order:         child.Order, // filtering does not reorder
	}
}

func windowNode(child cost.Node, rows float64) cost.Node {
	return cost.Node{
		Op:            "WindowAgg",
		Relation:      child.Relation,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         child.Pages,
		Cost:          child.Cost + rows*cost.CPUPerRow,
		Children:      []cost.Node{child},
	}
}

func distinctNode(child cost.Node, rows float64, hash bool) cost.Node {
	op := "HashDistinct"
	total := child.Cost + child.Rows*cost.CPUPerRow + rows*cost.CPUPerRow
	if !hash {
		op = "SortDistinct"
		total = child.Cost + sortCost(child.Rows) + child.Rows*cost.CPUPerRow
	}
	return cost.Node{
		Op:            op,
		Relation:      child.Relation,
		Rows:          rows,
		EstimatedRows: rows,
		Pages:         child.Pages,
		Cost:          total,
		Children:      []cost.Node{child},
	}
}

// detectPredicates records the operator/predicate features the PlanSummary
// carries. It never changes the plan: the cost of a predicate is already folded
// into the scan selectivity.
func (e *env) detectPredicates(expr sqlparse.Expr, sources []*source) {
	switch node := expr.(type) {
	case nil:
		return
	case *sqlparse.AndExpr:
		e.detectPredicates(node.Left, sources)
		e.detectPredicates(node.Right, sources)
	case *sqlparse.OrExpr:
		e.detectPredicates(node.Left, sources)
		e.detectPredicates(node.Right, sources)
	case *sqlparse.CompareExpr:
		if node.Literal != nil && node.Other == nil && node.Subquery == nil {
			e.detectImplicitCast(node.Column, *node.Literal, sources)
		}
	case *sqlparse.LikeExpr:
		if strings.HasPrefix(node.Pattern.Text, "%") {
			e.addFeature("non_sargable:like:" + node.Column.Name)
		}
	case *sqlparse.FuncCompareExpr:
		label := "non_sargable:" + strings.ToLower(node.Function) + "(" + node.Column.Name + ")"
		e.addFeature(label)
		if e.indexed(node.Column, sources) {
			e.addFeature(label + "[indexed]")
		}
	case *sqlparse.ArithExpr:
		e.addFeature("non_sargable:" + node.Column.Name + node.ArithOp + node.Amount.Text)
	case *sqlparse.ChainExpr:
		e.addFeature("non_sargable:" + strings.ToLower(node.Chain) + "(" + node.Column.Name + ")")
	case *sqlparse.InExpr:
		// The column is still indexable; no feature.
	}
}

func (e *env) detectImplicitCast(ref sqlparse.ColumnRef, lit sqlparse.Literal, sources []*source) {
	src, ok := findSource(sources, ref)
	if !ok {
		return
	}
	col, ok := src.table.Column(ref.Name)
	if !ok {
		return
	}
	cast := (lit.Kind == "string" && numericType(col.Type)) ||
		(lit.Kind == "number" && textType(col.Type))
	if cast {
		e.addFeature("implicit_cast:" + src.ref + "." + col.Name)
	}
}

func (e *env) indexed(ref sqlparse.ColumnRef, sources []*source) bool {
	src, ok := findSource(sources, ref)
	if !ok {
		return false
	}
	col, ok := src.table.Column(ref.Name)
	return ok && col.Indexed
}

func numericType(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	for _, prefix := range []string{"int", "bigint", "smallint", "tinyint", "numeric", "decimal", "real", "double", "float", "money", "serial", "number"} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

func textType(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	for _, part := range []string{"char", "text", "varchar", "string", "uuid", "clob"} {
		if strings.Contains(t, part) {
			return true
		}
	}
	return false
}
