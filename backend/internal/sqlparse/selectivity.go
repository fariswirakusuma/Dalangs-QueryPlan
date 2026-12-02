package sqlparse

import (
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func estimate(sc *scope, table catalog.Table, expr Expr) (float64, bool, error) {
	switch node := expr.(type) {
	case *AndExpr:
		left, leftOK, err := estimate(sc, table, node.Left)
		if err != nil {
			return 0, false, err
		}
		right, rightOK, err := estimate(sc, table, node.Right)
		if err != nil {
			return 0, false, err
		}
		switch {
		case leftOK && rightOK:
			return clampSelectivity(left * right), true, nil
		case leftOK:
			return left, true, nil
		case rightOK:
			return right, true, nil
		}
		return 0, false, nil
	case *OrExpr:
		left, leftOK, err := estimate(sc, table, node.Left)
		if err != nil {
			return 0, false, err
		}
		right, rightOK, err := estimate(sc, table, node.Right)
		if err != nil {
			return 0, false, err
		}
		switch {
		case leftOK && rightOK:
			return clampSelectivity(left + right - left*right), true, nil
		case leftOK:
			return left, true, nil
		case rightOK:
			return right, true, nil
		}
		return 0, false, nil
	case *CompareExpr:
		if node.Other != nil {
			return 0, false, nil
		}
		tbl, err := sc.resolve(node.Column)
		if err != nil {
			return 0, false, err
		}
		if tbl.Name != table.Name {
			return 0, false, nil
		}
		column, ok := tbl.Column(node.Column.Name)
		if !ok {
			return 0, false, nil
		}
		return predicateSelectivity(column, node.Op), true, nil
	case *LikeExpr:
		tbl, err := sc.resolve(node.Column)
		if err != nil {
			return 0, false, err
		}
		if tbl.Name != table.Name {
			return 0, false, nil
		}
		column, ok := tbl.Column(node.Column.Name)
		if !ok {
			return 0, false, nil
		}
		sel := likeSelectivity(column, node.Pattern.Text)
		if node.Negated {
			sel = 1 - sel
		}
		return clampSelectivity(sel), true, nil
	}
	return 0, false, nil
}

// predicateSelectivity derives the fraction of rows a predicate keeps, using
// only the column's distinct estimate.
func predicateSelectivity(column catalog.Column, op string) float64 {
	equality := equalitySelectivity(column)
	switch op {
	case "=":
		return equality
	case "!=", "<>":
		return clampSelectivity(1 - equality)
	case "<", "<=", ">", ">=":
		return rangeSelectivity
	}
	return cost.DefaultSelectivity
}

func likeSelectivity(column catalog.Column, pattern string) float64 {
	if strings.HasPrefix(pattern, "%") {
		return prefixLikeSelectivity
	}
	return equalitySelectivity(column)
}

// equalitySelectivity is 1/distinct, or the fallback when statistics are missing.
func equalitySelectivity(column catalog.Column) float64 {
	if column.Distinct <= 0 {
		return cost.DefaultSelectivity
	}
	return clampSelectivity(1 / float64(column.Distinct))
}
