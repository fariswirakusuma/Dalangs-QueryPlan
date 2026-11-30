package sqlparse

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

var ErrUnknownTable = errors.New("sqlparse: table not in catalog")

// Selectivity heuristics that cannot be derived from column statistics alone.
// They are constants, not estimates: the same query always yields the same plan.
const (
	rangeSelectivity      = 1.0 / 3.0 // <, <=, >, >= over an unknown value range
	prefixLikeSelectivity = 0.1       // LIKE '%suffix' cannot use a prefix index
)

// Compile runs the whole translator: Lex -> Parse -> Lower.
func Compile(sql string, cat catalog.Catalog) (cost.PlanSpec, error) {
	tokens, err := Lex(sql)
	if err != nil {
		return cost.PlanSpec{}, err
	}
	stmt, err := Parse(tokens)
	if err != nil {
		return cost.PlanSpec{}, err
	}
	return Lower(stmt, cat)
}

// scope resolves the FROM table and every joined table, by name and by alias.
type scope struct {
	cat    catalog.Catalog
	tables map[string]catalog.Table
	order  []string
}

func newScope(stmt *SelectStmt, cat catalog.Catalog) (*scope, error) {
	sc := &scope{cat: cat, tables: map[string]catalog.Table{}}
	add := func(ref TableRef) error {
		tbl, ok := cat.Table(ref.Name)
		if !ok {
			return fmt.Errorf("%s: table %q is not in the catalog", ref.Pos, ref.Name)
		}
		sc.tables[ref.Ref()] = tbl
		sc.tables[ref.Name] = tbl
		sc.order = append(sc.order, ref.Ref())
		return nil
	}
	if err := add(stmt.From); err != nil {
		return nil, err
	}
	for _, join := range stmt.Joins {
		if err := add(join.Table); err != nil {
			return nil, err
		}
	}
	return sc, nil
}

// resolve maps a column reference to its table, rejecting unknown and ambiguous
// names instead of silently guessing.
func (sc *scope) resolve(col ColumnRef) (catalog.Table, error) {
	if col.Table != "" {
		tbl, ok := sc.tables[col.Table]
		if !ok {
			return catalog.Table{}, fmt.Errorf("%s: unknown table qualifier %q", col.Pos, col.Table)
		}
		if _, ok := tbl.Column(col.Name); !ok {
			return catalog.Table{}, fmt.Errorf("%s: column %q does not exist in table %q", col.Pos, col.Name, tbl.Name)
		}
		return tbl, nil
	}

	var found catalog.Table
	matches := 0
	for _, name := range sc.order {
		tbl := sc.tables[name]
		if _, ok := tbl.Column(col.Name); ok {
			found = tbl
			matches++
		}
	}
	switch matches {
	case 0:
		return catalog.Table{}, fmt.Errorf("%s: column %q does not exist in any table of the FROM clause", col.Pos, col.Name)
	case 1:
		return found, nil
	}
	return catalog.Table{}, fmt.Errorf("%s: column %q is ambiguous, qualify it with a table or alias", col.Pos, col.Name)
}

// Lower turns the AST into the numeric plan spec the cost model consumes.
func Lower(stmt *SelectStmt, cat catalog.Catalog) (cost.PlanSpec, error) {
	sc, err := newScope(stmt, cat)
	if err != nil {
		return cost.PlanSpec{}, err
	}

	from, _ := cat.Table(stmt.From.Name)
	sel, column, err := lowerWhere(sc, from, stmt.Where)
	if err != nil {
		return cost.PlanSpec{}, err
	}

	spec := cost.PlanSpec{Table: from.Name, FilterColumn: column, Selectivity: sel}
	for _, join := range stmt.Joins {
		js, err := lowerJoin(sc, stmt, join)
		if err != nil {
			return cost.PlanSpec{}, err
		}
		spec.Joins = append(spec.Joins, js)
	}
	return spec, nil
}

func lowerWhere(sc *scope, from catalog.Table, where Expr) (float64, string, error) {
	if where == nil {
		return 1, "", nil
	}

	conjuncts := splitAnd(where)
	sel := 1.0
	best := 0.0
	bestColumn := ""
	for _, conjunct := range conjuncts {
		value, ok, err := estimate(sc, from, conjunct)
		if err != nil {
			return 0, "", err
		}
		if !ok {
			continue
		}
		sel *= value
		if column := singleColumn(conjunct); column != "" {
			if bestColumn == "" || value < best {
				best, bestColumn = value, column
			}
		}
	}
	sel = clampSelectivity(sel)
	if bestColumn == "" {
		// No single column drives the predicate (an OR over several columns):
		// pick the first one so an index on an unrelated column is not invented.
		bestColumn = firstColumn(where)
	}
	return sel, bestColumn, nil
}

func lowerJoin(sc *scope, stmt *SelectStmt, join JoinClause) (cost.JoinSpec, error) {
	joined, ok := sc.tables[join.Table.Ref()]
	if !ok {
		return cost.JoinSpec{}, fmt.Errorf("%s: table %q is not in the catalog", join.Table.Pos, join.Table.Name)
	}

	column, selectivity, ok, err := joinKey(sc, joined, join.On)
	if err != nil {
		return cost.JoinSpec{}, err
	}
	if !ok {
		return cost.JoinSpec{}, fmt.Errorf("%s: join on %q needs an equality between it and a previously joined table", join.Pos, join.Table.Name)
	}
	return cost.JoinSpec{Table: joined.Name, Column: column, Selectivity: selectivity}, nil
}

// joinKey finds `joined.col = other.col` and derives selectivity from the larger
// distinct count, which is the standard equality-join estimate.
func joinKey(sc *scope, joined catalog.Table, on Expr) (string, float64, bool, error) {
	for _, conjunct := range splitAnd(on) {
		cmp, ok := conjunct.(*CompareExpr)
		if !ok || cmp.Op != "=" || cmp.Other == nil {
			continue
		}
		leftTable, err := sc.resolve(cmp.Column)
		if err != nil {
			return "", 0, false, err
		}
		rightTable, err := sc.resolve(*cmp.Other)
		if err != nil {
			return "", 0, false, err
		}
		if leftTable.Name == rightTable.Name {
			continue // not a predicate between two tables
		}

		var joinedColumn, otherColumn catalog.Column
		if leftTable.Name == joined.Name {
			joinedColumn, _ = joined.Column(cmp.Column.Name)
			otherColumn, _ = rightTable.Column(cmp.Other.Name)
		} else {
			joinedColumn, _ = joined.Column(cmp.Other.Name)
			otherColumn, _ = leftTable.Column(cmp.Column.Name)
		}

		distinct := math.Max(float64(joinedColumn.Distinct), float64(otherColumn.Distinct))
		sel := cost.DefaultSelectivity
		if distinct > 0 {
			sel = clampSelectivity(1 / distinct)
		}
		return joinedColumn.Name, sel, true, nil
	}
	return "", 0, false, nil
}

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
	case *LikeExpr:
		out[node.Column.Name] = true
	}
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
