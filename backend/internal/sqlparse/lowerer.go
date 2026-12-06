package sqlparse

import (
	"errors"
	"fmt"
	"math"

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

// Lower turns the AST into the numeric plan spec the cost model consumes. It
// only accepts a single simple block: WITH/UNION and derived tables need the
// batch planner, which resolves their columns across query blocks.
func Lower(stmt *SelectStmt, cat catalog.Catalog) (cost.PlanSpec, error) {
	if len(stmt.CTEs) > 0 || len(stmt.SetOps) > 0 {
		return cost.PlanSpec{}, errors.New("sqlparse: multi-block query (WITH/UNION) needs the batch planner")
	}
	if stmt.From.Subquery != nil {
		return cost.PlanSpec{}, errors.New("sqlparse: derived tables need the batch planner")
	}
	for _, join := range stmt.Joins {
		if join.Table.Subquery != nil {
			return cost.PlanSpec{}, errors.New("sqlparse: derived tables need the batch planner")
		}
	}
	if HasSubquery(stmt.Where) {
		return cost.PlanSpec{}, errors.New("sqlparse: subqueries need the batch planner")
	}
	return LowerBlock(stmt, cat)
}

// LowerBlock lowers one SELECT block whose sources are already present in cat,
// keyed by the name written in the FROM/JOIN clause. The batch planner
// synthesises that local catalog for CTEs and derived tables.
func LowerBlock(stmt *SelectStmt, cat catalog.Catalog) (cost.PlanSpec, error) {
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

	// CROSS has no join key by definition; FULL may fall back to a cross product
	// when the ON clause contains no equality between two tables.
	switch join.Type {
	case "CROSS":
		return cost.JoinSpec{Table: joined.Name, Kind: "CROSS", Selectivity: 1}, nil
	case "FULL":
		column, selectivity, ok, err := joinKey(sc, joined, join.On)
		if err != nil {
			return cost.JoinSpec{}, err
		}
		if !ok {
			return cost.JoinSpec{Table: joined.Name, Kind: "FULL", Selectivity: 1}, nil
		}
		return cost.JoinSpec{Table: joined.Name, Column: column, Kind: "FULL", Selectivity: selectivity}, nil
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
// distinct count, which is the standard equality-join estimate. A function on
// one side (`CAST(f.ts AS DATE) = d.day`) is non-sargable but still equates the
// two columns, so the join key is recoverable.
func joinKey(sc *scope, joined catalog.Table, on Expr) (string, float64, bool, error) {
	for _, conjunct := range splitAnd(on) {
		var left, right ColumnRef
		switch node := conjunct.(type) {
		case *CompareExpr:
			if node.Op != "=" || node.Other == nil || node.Subquery != nil {
				continue
			}
			left, right = node.Column, *node.Other
		case *FuncCompareExpr:
			if node.Op != "=" || node.Other == nil {
				continue
			}
			left, right = node.Column, *node.Other
		case *ChainExpr:
			if node.Op != "=" || node.Other == nil {
				continue
			}
			left, right = node.Column, *node.Other
		default:
			continue
		}
		leftTable, err := sc.resolve(left)
		if err != nil {
			return "", 0, false, err
		}
		rightTable, err := sc.resolve(right)
		if err != nil {
			return "", 0, false, err
		}
		if leftTable.Name == rightTable.Name {
			continue // not a predicate between two tables
		}

		var joinedColumn, otherColumn catalog.Column
		if leftTable.Name == joined.Name {
			joinedColumn, _ = joined.Column(left.Name)
			otherColumn, _ = rightTable.Column(right.Name)
		} else {
			joinedColumn, _ = joined.Column(right.Name)
			otherColumn, _ = leftTable.Column(left.Name)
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
