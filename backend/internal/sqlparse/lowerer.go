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

	spec := cost.PlanSpec{
		Table: from.Name, FilterColumn: column, Selectivity: sel,
		Predicates: lowerPredicates(sc, stmt.Where),
		OrderBy:    lowerOrderBy(sc, stmt, stmt.OrderBy),
		GroupBy:    lowerOrderBy(sc, stmt, stmt.GroupBy),
		Projection: lowerProjection(sc, stmt),
	}
	for _, join := range stmt.Joins {
		js, err := lowerJoin(sc, stmt, join)
		if err != nil {
			return cost.PlanSpec{}, err
		}
		spec.Joins = append(spec.Joins, js)
	}
	return spec, nil
}

// lowerPredicates keeps one typed row per resolvable WHERE conjunct. A join
// predicate (column = column) is left to JoinSpec: it does not filter one table.
func lowerPredicates(sc *scope, where Expr) []cost.PredicateSpec {
	var out []cost.PredicateSpec
	for _, conjunct := range splitAnd(where) {
		if spec, ok := lowerPredicate(sc, conjunct); ok {
			out = append(out, spec)
		}
	}
	return out
}

func lowerPredicate(sc *scope, expr Expr) (cost.PredicateSpec, bool) {
	resolve := func(ref ColumnRef) (catalog.Table, bool) {
		tbl, err := sc.resolve(ref)
		return tbl, err == nil
	}
	selectivity := func(tbl catalog.Table, node Expr) float64 {
		sel, ok, err := estimate(sc, tbl, node)
		if err != nil || !ok {
			return cost.DefaultSelectivity
		}
		return sel
	}

	switch node := expr.(type) {
	case *CompareExpr:
		if node.Other != nil || node.Subquery != nil {
			return cost.PredicateSpec{}, false
		}
		tbl, ok := resolve(node.Column)
		if !ok {
			return cost.PredicateSpec{}, false
		}
		sarg := cost.NonSargableFunc
		switch node.Op {
		case "=":
			sarg = cost.SargableEQ
		case "<", "<=", ">", ">=":
			sarg = cost.SargableRange
		}
		return cost.PredicateSpec{
			Table: tbl.Name, Column: node.Column.Name, Op: node.Op,
			Value: literalSQL(node.Literal), Selectivity: selectivity(tbl, node), Sargability: sarg,
		}, true
	case *InExpr:
		if node.Subquery != nil || node.Not {
			return cost.PredicateSpec{}, false
		}
		tbl, ok := resolve(node.Column)
		if !ok {
			return cost.PredicateSpec{}, false
		}
		return cost.PredicateSpec{
			Table: tbl.Name, Column: node.Column.Name, Op: "IN",
			Selectivity: selectivity(tbl, node), Sargability: cost.SargableIn,
		}, true
	case *BetweenExpr:
		tbl, ok := resolve(node.Column)
		if !ok {
			return cost.PredicateSpec{}, false
		}
		sarg := cost.SargableRange
		if node.Negated {
			sarg = cost.NonSargableFunc
		}
		return cost.PredicateSpec{
			Table: tbl.Name, Column: node.Column.Name, Op: betweenOp(node.Negated),
			Selectivity: selectivity(tbl, node), Sargability: sarg,
		}, true
	case *LikeExpr:
		tbl, ok := resolve(node.Column)
		if !ok {
			return cost.PredicateSpec{}, false
		}
		return cost.PredicateSpec{
			Table: tbl.Name, Column: node.Column.Name, Op: likeOp(node.Negated),
			Value: literalSQL(&node.Pattern), Selectivity: selectivity(tbl, node),
			Sargability: cost.NonSargableLike,
		}, true
	case *IsNullExpr:
		tbl, ok := resolve(node.Column)
		if !ok {
			return cost.PredicateSpec{}, false
		}
		op, sarg := "IS NULL", cost.SargableEQ
		if node.Negated {
			op, sarg = "IS NOT NULL", cost.SargableRange
		}
		return cost.PredicateSpec{
			Table: tbl.Name, Column: node.Column.Name, Op: op,
			Selectivity: selectivity(tbl, node), Sargability: sarg,
		}, true
	case *FuncCompareExpr:
		if node.Other != nil {
			return cost.PredicateSpec{}, false
		}
		tbl, ok := resolve(node.Column)
		if !ok {
			return cost.PredicateSpec{}, false
		}
		exprText := node.Expression
		if exprText == "" {
			exprText = node.Function + "(" + node.Column.Name + ")"
		}
		sel := selectivity(tbl, node)
		if node.Op == "=" {
			// An equality on a function is at most as selective as equality on
			// the bare column, so the column statistic is the better input for
			// an expression-index candidate.
			if col, ok := tbl.Column(node.Column.Name); ok {
				sel = equalitySelectivity(col)
			}
		}
		return cost.PredicateSpec{
			Table: tbl.Name, Column: node.Column.Name, Op: node.Op,
			Value: literalSQL(node.Literal), Expr: exprText,
			Selectivity: sel, Sargability: cost.NonSargableFunc,
		}, true
	case *ArithExpr:
		if tbl, ok := resolve(node.Column); ok {
			return cost.PredicateSpec{
				Table: tbl.Name, Column: node.Column.Name, Op: node.Op,
				Value: literalSQL(node.Literal), Selectivity: selectivity(tbl, node),
				Sargability: cost.NonSargableFunc,
			}, true
		}
	case *ChainExpr:
		if tbl, ok := resolve(node.Column); ok {
			return cost.PredicateSpec{
				Table: tbl.Name, Column: node.Column.Name, Op: node.Op,
				Value: literalSQL(node.Literal), Selectivity: selectivity(tbl, node),
				Sargability: cost.NonSargableFunc,
			}, true
		}
	}
	return cost.PredicateSpec{}, false
}

// lowerOrderBy resolves ORDER BY / GROUP BY items through SELECT aliases, which
// is the only way `ORDER BY total` names a real column.
func lowerOrderBy(sc *scope, stmt *SelectStmt, refs []ColumnRef) []cost.OrderSpec {
	var out []cost.OrderSpec
	for _, ref := range refs {
		column := ref
		if column.Table == "" {
			for _, sel := range stmt.Select {
				if sel.Alias != "" && strings.EqualFold(sel.Alias, column.Name) {
					column = sel
					break
				}
			}
		}
		tbl, err := sc.resolve(column)
		if err != nil {
			continue
		}
		out = append(out, cost.OrderSpec{Table: tbl.Name, Column: column.Name, Desc: ref.Desc})
	}
	return out
}

// lowerProjection is the minimal per-table column set the block reads. It is
// the covering-index input and the DuckDB projected width; duplicates and
// columns that do not resolve are dropped.
func lowerProjection(sc *scope, stmt *SelectStmt) []cost.ProjectionSpec {
	var tableOrder []string
	columns := map[string][]string{}
	seen := map[string]map[string]bool{}
	add := func(ref ColumnRef) {
		tbl, err := sc.resolve(ref)
		if err != nil {
			return
		}
		if seen[tbl.Name] == nil {
			seen[tbl.Name] = map[string]bool{}
			tableOrder = append(tableOrder, tbl.Name)
		}
		if seen[tbl.Name][ref.Name] {
			return
		}
		seen[tbl.Name][ref.Name] = true
		columns[tbl.Name] = append(columns[tbl.Name], ref.Name)
	}

	for _, ref := range stmt.Select {
		add(ref)
	}
	for _, ref := range stmt.DistinctOn {
		add(ref)
	}
	for _, ref := range stmt.GroupBy {
		add(ref)
	}
	for _, ref := range stmt.OrderBy {
		add(ref)
	}
	for _, fn := range stmt.Aggregates {
		if fn.HasArg {
			add(fn.Column)
		}
		for _, col := range fn.Columns {
			add(col)
		}
	}
	for _, win := range stmt.Windows {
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
	for _, expr := range stmt.Exprs {
		for _, ref := range expr.Columns {
			add(ref)
		}
	}
	for _, expr := range []Expr{stmt.Where, stmt.Having} {
		walkExprRefs(expr, add)
	}
	for _, join := range stmt.Joins {
		walkExprRefs(join.On, add)
	}

	out := make([]cost.ProjectionSpec, 0, len(tableOrder))
	for _, table := range tableOrder {
		if len(columns[table]) > 0 {
			out = append(out, cost.ProjectionSpec{Table: table, Columns: columns[table]})
		}
	}
	return out
}

func walkExprRefs(expr Expr, add func(ColumnRef)) {
	switch node := expr.(type) {
	case *AndExpr:
		walkExprRefs(node.Left, add)
		walkExprRefs(node.Right, add)
	case *OrExpr:
		walkExprRefs(node.Left, add)
		walkExprRefs(node.Right, add)
	case *CompareExpr:
		add(node.Column)
		if node.Other != nil {
			add(*node.Other)
		}
	case *LikeExpr:
		add(node.Column)
	case *InExpr:
		add(node.Column)
	case *FuncCompareExpr:
		add(node.Column)
		if node.Other != nil {
			add(*node.Other)
		}
	case *ArithExpr:
		add(node.Column)
	case *BetweenExpr:
		add(node.Column)
	case *IsNullExpr:
		add(node.Column)
	case *ChainExpr:
		add(node.Column)
		if node.Other != nil {
			add(*node.Other)
		}
	}
}

// literalSQL renders a literal the way DDL needs it: a partial-index predicate
// must be valid SQL, so strings are re-quoted and single quotes doubled.
func literalSQL(lit *Literal) string {
	if lit == nil {
		return ""
	}
	switch lit.Kind {
	case "string":
		return "'" + strings.ReplaceAll(lit.Text, "'", "''") + "'"
	case "null":
		return "NULL"
	default:
		return lit.Text
	}
}

func betweenOp(negated bool) string {
	if negated {
		return "NOT BETWEEN"
	}
	return "BETWEEN"
}

func likeOp(negated bool) string {
	if negated {
		return "NOT LIKE"
	}
	return "LIKE"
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
