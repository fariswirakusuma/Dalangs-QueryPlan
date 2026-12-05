package sqlparse

import (
	"math"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func splitAnd(expr Expr) []Expr {
	if and, ok := expr.(*AndExpr); ok {
		return append(splitAnd(and.Left), splitAnd(and.Right)...)
	}
	return []Expr{expr}
}

// singleColumn returns the one column an expression filters on, or "" when it
// spans several (an OR, or a predicate on a joined table).
func singleColumn(expr Expr) string {
	columns := map[string]bool{}
	collectColumns(expr, columns)
	if len(columns) != 1 {
		return ""
	}
	for name := range columns {
		return name
	}
	return ""
}

func firstColumn(expr Expr) string {
	columns := map[string]bool{}
	collectColumns(expr, columns)
	for _, name := range sortedKeys(columns) {
		return name
	}
	return ""
}

func collectColumns(expr Expr, out map[string]bool) {
	switch node := expr.(type) {
	case *AndExpr:
		collectColumns(node.Left, out)
		collectColumns(node.Right, out)
	case *OrExpr:
		collectColumns(node.Left, out)
		collectColumns(node.Right, out)
	case *CompareExpr:
		out[node.Column.Name] = true
		if node.Other != nil {
			out[node.Other.Name] = true
		}
	case *LikeExpr:
		out[node.Column.Name] = true
	case *InExpr:
		out[node.Column.Name] = true
	case *FuncCompareExpr:
		// Non-sargable: a function prevents any index on the column, so it must
		// not become the FilterColumn. A column on the right is still referenced
		// (a function-built join key).
		if node.Other != nil {
			out[node.Other.Name] = true
		}
	case *ArithExpr:
		// Same as above: `col + 1` is not indexable.
	case *BetweenExpr:
		out[node.Column.Name] = true
	case *IsNullExpr:
		out[node.Column.Name] = true
	case *ChainExpr:
		out[node.Column.Name] = true
		if node.Other != nil {
			out[node.Other.Name] = true
		}
	}
}

// HasSubquery reports whether an expression carries a subquery. The single-block
// Compile path cannot cost one, so it fails closed and the batch planner handles
// the statement instead.
func HasSubquery(expr Expr) bool {
	switch node := expr.(type) {
	case *AndExpr:
		return HasSubquery(node.Left) || HasSubquery(node.Right)
	case *OrExpr:
		return HasSubquery(node.Left) || HasSubquery(node.Right)
	case *CompareExpr:
		return node.Subquery != nil
	case *InExpr:
		return node.Subquery != nil
	case *ExistsExpr:
		return true
	case *FuncCompareExpr:
		return false
	case *ArithExpr:
		return false
	case *BetweenExpr, *IsNullExpr:
		return false
	case *ChainExpr:
		return node.Subquery != nil
	}
	return false
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func clampSelectivity(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return cost.DefaultSelectivity
	}
	if v > 1 {
		return 1
	}
	return v
}
