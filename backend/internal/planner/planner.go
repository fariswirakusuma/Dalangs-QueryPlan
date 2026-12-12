// Package planner evaluates a parsed SQL query as a DAG of query blocks.
//
// It is imported only by internal/batch. It owns CTE memoisation, derived-table
// and subquery evaluation, set operations, and per-block join ordering. The
// lexer, AST, catalog resolver and cost solver stay in their own packages: no
// SQL text or AST crosses the Wasm boundary.
package planner

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

// Options carries the batch limits so planner never duplicates a policy value.
type Options struct {
	MaxRelations int
	MaxDepth     int
	// Dialect is an explicit override ("auto"/"" detects). DDL is the session
	// DDL text used only for dialect cues; it never reaches the cost model.
	Dialect string
	DDL     string
	// Rewrite prices the projected plan: correlated/repeated subqueries lose
	// their per-row probe, redundant joins are pruned, and repeated subqueries
	// are priced as a materialised aggregate. The baseline (Rewrite=false) keeps
	// those costs so the delta is real.
	Rewrite bool
}

func DefaultOptions() Options { return Options{MaxRelations: 32, MaxDepth: 16} }

// Result is the planner's answer for one SQL statement.
type Result struct {
	Root        cost.Node
	Total       float64
	Rows        float64
	Spec        cost.PlanSpec
	Projectable bool
	Tables      []string
	Features    []string
	Dialect     DialectInfo
	ParseMS     float64
	PlanMS      float64
	// RewriteSQL is the deterministic antipattern rewrite shown next to the
	// plan. Empty when the shape cannot be rendered safely.
	RewriteSQL string
	// RewriteOptions are the SAFE / ADVANCED advisory drafts the UI renders.
	RewriteOptions []cost.RewriteOption
}

var (
	ErrDepth     = errors.New("planner: nesting depth exceeded")
	ErrRelations = errors.New("planner: too many relations in one block")
)

// Analyze parses and evaluates one statement against the flat catalog the
// session exposes to the parser.
func Analyze(sql string, cat catalog.Catalog, opts Options) (Result, error) {
	if opts.MaxRelations <= 0 {
		opts = DefaultOptions()
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = DefaultOptions().MaxDepth
	}

	parseStart := time.Now()
	tokens, err := sqlparse.Lex(sql)
	if err != nil {
		return Result{}, err
	}
	stmt, err := sqlparse.ParseQuery(tokens)
	if err != nil {
		return Result{}, err
	}
	parseMS := float64(time.Since(parseStart).Nanoseconds()) / 1e6

	planStart := time.Now()
	e := &env{
		cat: cat, opts: opts, rewrite: opts.Rewrite,
		ctes: map[string]*cteState{}, features: map[string]bool{},
		prunableRefs: map[string]bool{},
	}
	root, err := e.evalQuery(stmt, 0, nil)
	if err != nil {
		return Result{}, err
	}
	planMS := float64(time.Since(planStart).Nanoseconds()) / 1e6
	if root == nil {
		return Result{}, errors.New("planner: empty query")
	}
	cost.MarkBottleneck(&root.node)
	tables := dedupe(root.tables)
	dialect := DetectDialect(sql, opts.DDL, opts.Dialect)
	if dialect.Confidence == 0 {
		types := TypeText(cat, tables)
		if types != "" {
			dialect = DetectDialect(sql, opts.DDL+" "+types, "")
		}
	}
	if dialect.Confidence == 0 {
		if declared := catalogDialect(cat, tables); declared != "" {
			if info, ok := Declared(declared); ok {
				info.Confidence = 0.5
				info.Cues = []string{"catalog dialect: " + info.Name}
				dialect = info
			}
		}
	}
	features := e.featureList()
	rewriteSQL := renderRewrite(sql, stmt, features, e.prunableRefs)
	return Result{
		Root:           root.node,
		Total:          root.node.Cost,
		Rows:           root.rows,
		Spec:           root.spec,
		Projectable:    root.projectable,
		Tables:         tables,
		Features:       features,
		Dialect:        dialect,
		RewriteSQL:     rewriteSQL,
		RewriteOptions: renderRewriteOptions(sql, stmt, features, e.prunableRefs, e.cat, dialect.Name, root.spec),
		ParseMS:        parseMS,
		PlanMS:         planMS,
	}, nil
}

// catalogDialect returns a dialect every referenced base table agrees on, or ""
// when the block is mixed. It is the fallback when SQL text carries no cue.
func catalogDialect(cat catalog.Catalog, tables []string) string {
	found := ""
	for _, name := range tables {
		tbl, ok := cat.Table(name)
		if !ok {
			continue
		}
		d := NormalizeDialect(tbl.Dialect)
		if d == "" {
			continue
		}
		if found != "" && found != d {
			return ""
		}
		found = d
	}
	return found
}

type cteState struct {
	cte        sqlparse.CTE
	block      *block
	evaluating bool
	refs       int
}

type env struct {
	cat          catalog.Catalog
	opts         Options
	ctes         map[string]*cteState
	features     map[string]bool
	pruned       bool
	rewrite      bool
	prunableRefs map[string]bool
}

type block struct {
	node        cost.Node
	rows        float64
	spec        cost.PlanSpec
	projectable bool
	tables      []string
	output      []catalog.Column
	correlated  bool
}

type source struct {
	ref      string // unique local name (alias if set)
	name     string // catalog name written in SQL, used for cross-db detection
	table    catalog.Table
	base     bool
	baseName string
	child    *block
}

func (e *env) addFeature(name string) {
	if name != "" {
		e.features[name] = true
	}
}

func (e *env) featureList() []string {
	out := make([]string, 0, len(e.features))
	for name := range e.features {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// evalQuery scopes CTEs to this query so an inner WITH cannot shadow an outer
// definition after it returns.
func (e *env) evalQuery(stmt *sqlparse.SelectStmt, depth int, outer func(sqlparse.ColumnRef) bool) (*block, error) {
	if stmt == nil {
		return nil, errors.New("planner: nil query")
	}
	if depth > e.opts.MaxDepth {
		return nil, fmt.Errorf("%w: E_LIMIT_NESTING (max %d levels)", ErrDepth, e.opts.MaxDepth)
	}
	saved := e.ctes
	e.ctes = make(map[string]*cteState, len(saved)+len(stmt.CTEs))
	for name, state := range saved {
		e.ctes[name] = state
	}
	defer func() { e.ctes = saved }()

	for _, cte := range stmt.CTEs {
		key := strings.ToLower(cte.Name)
		if _, exists := e.ctes[key]; exists {
			return nil, fmt.Errorf("%s: duplicate CTE %q", cte.Pos, cte.Name)
		}
		e.ctes[key] = &cteState{cte: cte}
	}
	return e.evalBody(stmt, depth, outer)
}

func (e *env) evalCTE(key string, depth int) (*block, error) {
	state, ok := e.ctes[key]
	if !ok {
		return nil, fmt.Errorf("planner: CTE %q is not defined", key)
	}
	if state.block != nil || state.evaluating {
		return state.block, nil
	}
	state.evaluating = true
	b, err := e.evalQuery(state.cte.Body, depth+1, nil)
	state.evaluating = false
	if err != nil {
		return nil, err
	}
	state.block = b
	return b, nil
}

// ctePlaceholder gives a recursive self-reference a cost and its column shape.
// The anchor branch supplies the names; the row count is the catalog default.
// shortcut: an anchor that selects * with no explicit CTE column list cannot be
// resolved before evaluation, so a self-reference needs explicit columns there.
func (e *env) ctePlaceholder(cte sqlparse.CTE) *block {
	rows := float64(catalog.DefaultRows)
	b := &block{node: cost.Node{Op: "Result", Rows: rows}, rows: rows}
	add := func(name string) {
		if name != "" {
			b.output = append(b.output, catalog.Column{Name: name, Distinct: catalog.DefaultRows})
		}
	}
	if len(cte.Columns) > 0 {
		for _, name := range cte.Columns {
			add(name)
		}
		return b
	}
	body := cte.Body
	if body == nil {
		return b
	}
	for _, ref := range body.Select {
		if ref.Alias != "" {
			add(ref.Alias)
			continue
		}
		add(ref.Name)
	}
	for _, c := range body.Consts {
		if c.Alias != "" {
			add(c.Alias)
		} else {
			add("?column?")
		}
	}
	for _, fn := range body.Aggregates {
		if fn.Alias != "" {
			add(fn.Alias)
		} else {
			add(fn.Name)
		}
	}
	for _, win := range body.Windows {
		if win.Alias != "" {
			add(win.Alias)
		} else {
			add(win.Name)
		}
	}
	for _, scalar := range body.Scalars {
		if scalar.Alias != "" {
			add(scalar.Alias)
		} else {
			add("?column?")
		}
	}
	for _, expr := range body.Exprs {
		if expr.Alias != "" {
			add(expr.Alias)
		} else {
			add("?column?")
		}
	}
	return b
}

// lookupCTE resolves a table name against WITH before the catalog, which is the
// SQL scoping rule. A CTE is evaluated on first reference, so an unused one does
// not pollute the cost, the base-table list or the cross-database flag.
func (e *env) lookupCTE(name string, depth int) (*cteState, error) {
	key := strings.ToLower(name)
	state, ok := e.ctes[key]
	if !ok {
		return nil, nil
	}
	state.refs++
	if state.evaluating {
		e.addFeature("recursive_cte")
		if state.block != nil {
			return state, nil
		}
		// A self-reference has no anchor yet: cost it from the anchor's output
		// shape instead of recursing forever. One fixed point, deterministic.
		state.block = e.ctePlaceholder(state.cte)
		return state, nil
	}
	if state.block == nil {
		if _, err := e.evalCTE(key, depth); err != nil {
			return nil, err
		}
	}
	if state.refs > 1 {
		e.addFeature("cte_reused")
	}
	return state, nil
}

func (e *env) evalBody(stmt *sqlparse.SelectStmt, depth int, outer func(sqlparse.ColumnRef) bool) (*block, error) {
	left, err := e.evalBlock(stmt, depth, outer)
	if err != nil {
		return nil, err
	}
	for _, op := range stmt.SetOps {
		right, err := e.evalQuery(op.Right, depth, outer)
		if err != nil {
			return nil, err
		}
		left = combineSet(left, right, op)
		e.addFeature("setop:" + strings.ToLower(op.Kind))
	}
	return left, nil
}

func (e *env) evalBlock(stmt *sqlparse.SelectStmt, depth int, outer func(sqlparse.ColumnRef) bool) (*block, error) {
	if depth > e.opts.MaxDepth {
		return nil, fmt.Errorf("%w: E_LIMIT_NESTING (max %d levels)", ErrDepth, e.opts.MaxDepth)
	}

	// A constant query (`SELECT 1`) has no FROM and costs one row.
	if stmt.From.Name == "" && stmt.From.Subquery == nil && len(stmt.Joins) == 0 {
		if len(stmt.Select) > 0 {
			return nil, fmt.Errorf("%s: column %q has no FROM clause", stmt.Select[0].Pos, stmt.Select[0].Name)
		}
		if stmt.Where != nil {
			return nil, errors.New("planner: WHERE needs a FROM clause")
		}
		b := &block{node: cost.Node{Op: "Result", Rows: 1, Cost: 0}, rows: 1}
		if err := e.applySelectSubqueries(b, stmt, nil, depth, outer); err != nil {
			return nil, err
		}
		b.output = e.outputColumns(stmt, nil, b.rows)
		e.applyOperators(b, stmt, nil)
		if len(stmt.Consts) > 0 {
			e.addFeature("constant_select")
		}
		return b, nil
	}

	sources := make([]*source, 0, len(stmt.Joins)+1)
	local := catalog.Catalog{}
	body := *stmt
	body.CTEs = nil
	body.SetOps = nil
	body.Joins = nil

	// A row-preserving LEFT JOIN with an unreferenced right relation is dropped
	// before any source, scan or join order is built. Among the joins that
	// survive, an unreferenced INNER/non-unique LEFT join is only recorded as a
	// feature in normal mode; the rewrite pass prunes it so the projected cost
	// drops.
	joins := e.eliminateLeftJoins(stmt)
	kept := make(map[string]bool, len(joins))
	for _, join := range joins {
		kept[join.Table.Ref()] = true
	}
	_, prunable := e.detectRedundantJoins(stmt, kept)
	if e.rewrite && len(prunable) > 0 {
		reduced := make([]sqlparse.JoinClause, 0, len(joins))
		for _, join := range joins {
			if !prunable[join.Table.Ref()] {
				reduced = append(reduced, join)
			}
		}
		joins = reduced
	}

	from, src, err := e.evalSource(stmt.From, depth)
	if err != nil {
		return nil, err
	}
	sources = append(sources, src)
	local.Tables = append(local.Tables, from)
	body.From = relabel(stmt.From)

	for _, join := range joins {
		table, src, err := e.evalSource(join.Table, depth)
		if err != nil {
			return nil, err
		}
		sources = append(sources, src)
		local.Tables = append(local.Tables, table)
		body.Joins = append(body.Joins, sqlparse.JoinClause{
			Type: join.Type, Table: relabel(join.Table), On: join.On, Pos: join.Pos,
		})
	}

	seen := map[string]bool{}
	for _, s := range sources {
		if seen[s.ref] {
			return nil, fmt.Errorf("duplicate relation name %q, add an alias", s.ref)
		}
		seen[s.ref] = true
	}

	localRef := func(ref sqlparse.ColumnRef) bool { return columnExists(sources, ref) }
	var correlated bool
	body.Where, correlated, err = stripOuter(stmt.Where, localRef, outer)
	if err != nil {
		return nil, err
	}
	for i := range body.Joins {
		stripped, isCorrelated, err := stripOuter(body.Joins[i].On, localRef, outer)
		if err != nil {
			return nil, err
		}
		if isCorrelated {
			return nil, fmt.Errorf("%s: correlated subquery joins are not supported", body.Joins[i].Pos)
		}
		body.Joins[i].On = stripped
	}

	spec, err := sqlparse.LowerBlock(&body, local)
	if err != nil {
		return nil, err
	}
	// Lowering already resolved each WHERE conjunct to the table it filters;
	// mark that the scan consumes it and carry its SARGability label.
	for _, pred := range spec.Predicates {
		if pred.Table == "" {
			continue
		}
		e.addFeature("predicate_pushdown:" + pred.Table)
		if pred.Sargability != "" {
			e.addFeature("sargability:" + pred.Sargability)
		}
	}

	rels, err := e.buildRelations(sources, spec, &body)
	if err != nil {
		return nil, err
	}
	if len(rels) > e.opts.MaxRelations {
		return nil, fmt.Errorf("%w: E_LIMIT_JOINS (max %d relations per query block)", ErrRelations, e.opts.MaxRelations)
	}
	order, node, bushy := orderLeftDeep(rels)
	outSpec, projectable := projectSpec(rels, order, spec)
	if bushy {
		// projectSpec replays left-deep; a bushy tree cannot be reproduced by it.
		projectable = false
	}
	if e.pruned {
		// cost.Compute does not model partition pruning, so the what-if replay
		// would not reproduce this total; keep the plan authoritative.
		projectable = false
	}
	for _, s := range sources {
		if s.table.Dialect == cost.DialectDuckDB {
			// Projection width and vectorized spill are not in cost.Compute's
			// replay, so do not let the what-if path overwrite this plan.
			projectable = false
			e.addFeature("dialect:duckdb")
		}
	}

	b := &block{
		node: node, rows: node.Rows, spec: outSpec,
		projectable: projectable, correlated: correlated,
	}
	b.tables = collectTables(sources)
	e.detectPredicates(stmt.Where, sources)
	e.detectBlock(stmt)

	if err := e.applySubqueries(b, stmt, sources, depth, outer); err != nil {
		return nil, err
	}
	if err := e.applySelectSubqueries(b, stmt, sources, depth, outer); err != nil {
		return nil, err
	}
	if len(stmt.GroupBy) > 0 || len(stmt.Aggregates) > 0 || stmt.Distinct ||
		stmt.Having != nil || len(stmt.Windows) > 0 || len(stmt.Consts) > 0 || len(stmt.Scalars) > 0 ||
		len(stmt.Exprs) > 0 || stmt.Qualify != nil || stmt.GroupByAll || stmt.GroupByOther {
		b.projectable = false
	}
	e.applyOperators(b, stmt, sources)
	b.output = e.outputColumns(stmt, sources, b.rows)
	return b, nil
}

func relabel(ref sqlparse.TableRef) sqlparse.TableRef {
	out := ref
	out.Name = ref.Ref()
	out.Alias = out.Name
	return out
}

func (e *env) evalSource(ref sqlparse.TableRef, depth int) (catalog.Table, *source, error) {
	if ref.Subquery != nil {
		child, err := e.evalQuery(ref.Subquery, depth+1, nil)
		if err != nil {
			return catalog.Table{}, nil, err
		}
		table := synthTable(ref.Ref(), child, nil)
		return table, &source{ref: ref.Ref(), name: ref.Ref(), table: table, child: child}, nil
	}
	if state, err := e.lookupCTE(ref.Name, depth); err != nil {
		return catalog.Table{}, nil, err
	} else if state != nil {
		child := state.block
		if child == nil {
			return catalog.Table{}, nil, fmt.Errorf("%s: CTE %q is not defined yet", ref.Pos, ref.Name)
		}
		table := synthTable(ref.Ref(), child, state.cte.Columns)
		return table, &source{ref: ref.Ref(), name: ref.Name, table: table, child: child}, nil
	}
	tbl, ok := e.cat.Table(ref.Name)
	if !ok {
		return catalog.Table{}, nil, fmt.Errorf("%s: table %q is not in the catalog", ref.Pos, ref.Name)
	}
	tbl.Name = ref.Ref()
	return tbl, &source{ref: ref.Ref(), name: ref.Name, table: tbl, base: true, baseName: ref.Name}, nil
}

func synthTable(name string, b *block, columns []string) catalog.Table {
	tbl := catalog.Table{Name: name, PageSize: 8192, Rows: int(math.Ceil(b.rows))}
	if tbl.Rows < 1 {
		tbl.Rows = 1
	}
	if len(columns) == 0 {
		tbl.Columns = append([]catalog.Column{}, b.output...)
		return tbl
	}
	for _, column := range columns {
		col := catalog.Column{Name: column, Distinct: tbl.Rows}
		for _, out := range b.output {
			if strings.EqualFold(out.Name, column) {
				col = out
				col.Name = column
				break
			}
		}
		tbl.Columns = append(tbl.Columns, col)
	}
	return tbl
}

func collectTables(sources []*source) []string {
	var out []string
	for _, s := range sources {
		if s.base {
			out = append(out, s.baseName)
			continue
		}
		if s.child != nil {
			out = append(out, s.child.tables...)
		}
	}
	return out
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, name := range in {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func (e *env) outputColumns(stmt *sqlparse.SelectStmt, sources []*source, rows float64) []catalog.Column {
	var out []catalog.Column
	distinct := int(math.Ceil(rows))
	if distinct < 1 {
		distinct = 1
	}
	add := func(name string, col catalog.Column) {
		col.Name = name
		if col.Distinct <= 0 {
			col.Distinct = distinct
		}
		out = append(out, col)
	}

	switch {
	case len(stmt.Select) > 0 || len(stmt.Consts) > 0 || len(stmt.Aggregates) > 0 || len(stmt.Windows) > 0 || len(stmt.Scalars) > 0 || len(stmt.Exprs) > 0:
		for _, ref := range stmt.Select {
			name := ref.Name
			if ref.Alias != "" {
				name = ref.Alias
			}
			col := catalog.Column{Name: name}
			if s, ok := findSource(sources, ref); ok {
				if found, ok := s.table.Column(ref.Name); ok {
					col = found
				}
			}
			add(name, col)
		}
		for _, c := range stmt.Consts {
			name := c.Alias
			if name == "" {
				name = "?column?"
			}
			add(name, catalog.Column{Name: name, Distinct: 1})
		}
		for _, fn := range stmt.Aggregates {
			name := fn.Alias
			if name == "" {
				name = fn.Name
			}
			add(name, catalog.Column{Name: name, Distinct: distinct})
		}
		for _, win := range stmt.Windows {
			name := win.Alias
			if name == "" {
				name = win.Name
			}
			add(name, catalog.Column{Name: name, Distinct: distinct})
		}
		for _, scalar := range stmt.Scalars {
			name := scalar.Alias
			if name == "" {
				name = "?column?"
			}
			add(name, catalog.Column{Name: name, Distinct: 1})
		}
		for _, expr := range stmt.Exprs {
			name := expr.Alias
			if name == "" {
				name = "?column?"
			}
			add(name, catalog.Column{Name: name, Distinct: distinct})
		}
	default:
		for _, s := range sources {
			out = append(out, s.table.Columns...)
		}
	}
	return out
}

func (e *env) applySubqueries(b *block, stmt *sqlparse.SelectStmt, sources []*source, depth int, outer func(sqlparse.ColumnRef) bool) error {
	local := func(ref sqlparse.ColumnRef) bool { return columnExists(sources, ref) }
	outerForSub := func(ref sqlparse.ColumnRef) bool {
		return local(ref) || (outer != nil && outer(ref))
	}
	var walk func(expr sqlparse.Expr) error
	walk = func(expr sqlparse.Expr) error {
		switch node := expr.(type) {
		case nil:
			return nil
		case *sqlparse.AndExpr:
			if err := walk(node.Left); err != nil {
				return err
			}
			return walk(node.Right)
		case *sqlparse.OrExpr:
			if err := walk(node.Left); err != nil {
				return err
			}
			return walk(node.Right)
		case *sqlparse.CompareExpr:
			if node.Subquery == nil {
				return nil
			}
			sub, err := e.evalQuery(node.Subquery, depth+1, outerForSub)
			if err != nil {
				return err
			}
			repeated := tableOverlap(sub.tables, b.tables)
			if repeated {
				e.addFeature("repeated_subquery_scan")
			}
			e.wrapSubquery(b, "SubqueryFilter", sub, subquerySelectivity, repeated)
			e.addFeature("subquery:scalar")
			if sub.correlated {
				b.correlated = true
				e.addFeature("correlated_subquery")
			}
			return nil
		case *sqlparse.InExpr:
			if node.Subquery == nil {
				return nil
			}
			sub, err := e.evalQuery(node.Subquery, depth+1, outerForSub)
			if err != nil {
				return err
			}
			op, feature, sel := "HashSemiJoin", "semi_join", inSubquerySelectivity
			if node.Not {
				op, feature, sel = "HashAntiJoin", "anti_join", 1-inSubquerySelectivity
			}
			repeated := tableOverlap(sub.tables, b.tables)
			if repeated {
				e.addFeature("repeated_subquery_scan")
			}
			e.wrapSubquery(b, op, sub, sel, repeated)
			e.addFeature(feature)
			e.addFeature("subquery:in")
			if sub.correlated {
				b.correlated = true
				e.addFeature("correlated_subquery")
			}
			return nil
		case *sqlparse.ExistsExpr:
			sub, err := e.evalQuery(node.Subquery, depth+1, outerForSub)
			if err != nil {
				return err
			}
			op, feature, sel := "HashSemiJoin", "semi_join", existsSelectivity
			if node.Not {
				op, feature, sel = "HashAntiJoin", "anti_join", 1-existsSelectivity
			}
			repeated := tableOverlap(sub.tables, b.tables)
			if repeated {
				e.addFeature("repeated_subquery_scan")
			}
			e.wrapSubquery(b, op, sub, sel, repeated)
			e.addFeature(feature)
			e.addFeature("subquery:exists")
			if sub.correlated {
				b.correlated = true
				e.addFeature("correlated_exists")
			}
			return nil
		}
		return nil
	}
	return walk(stmt.Where)
}

// wrapSubquery prices a semi/anti subquery. The baseline repeats the subplan
// once per outer row (the naive IN/EXISTS probe); the rewrite keeps one hash
// pass. A subquery over a relation the enclosing block already scans is priced
// as a materialised aggregate in rewrite mode instead of a second full scan.
func (e *env) wrapSubquery(b *block, op string, sub *block, sel float64, repeated bool) {
	rows := b.rows * sel
	subCost := sub.node.Cost
	if e.rewrite && repeated {
		subCost = sub.rows * cost.CPUPerRow
	}
	extra := 0.0
	if !e.rewrite {
		extra = b.rows * sub.node.Cost
	}
	b.node = cost.Node{
		Op: op, Relation: b.node.Relation, Rows: rows,
		Cost:     b.node.Cost + subCost + extra + b.rows*cost.CPUPerRow,
		Children: []cost.Node{b.node, sub.node},
	}
	b.rows = rows
	b.projectable = false
}

// tableOverlap reports whether two relation-name sets share a base table.
func tableOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	seen := make(map[string]bool, len(a))
	for _, name := range a {
		seen[name] = true
	}
	for _, name := range b {
		if seen[name] {
			return true
		}
	}
	return false
}

// applySelectSubqueries prices a scalar subquery in the SELECT list. It does
// not change the row count; a correlated subquery costs one probe per outer row
// in the baseline, one pre-aggregated join in rewrite mode.
func (e *env) applySelectSubqueries(b *block, stmt *sqlparse.SelectStmt, sources []*source, depth int, outer func(sqlparse.ColumnRef) bool) error {
	if len(stmt.Scalars) == 0 {
		return nil
	}
	local := func(ref sqlparse.ColumnRef) bool { return columnExists(sources, ref) }
	outerForSub := func(ref sqlparse.ColumnRef) bool {
		return local(ref) || (outer != nil && outer(ref))
	}
	for _, scalar := range stmt.Scalars {
		sub, err := e.evalQuery(scalar.Subquery, depth+1, outerForSub)
		if err != nil {
			return err
		}
		repeated := tableOverlap(sub.tables, b.tables)
		if repeated {
			e.addFeature("repeated_subquery_scan")
		}
		op := "Subquery"
		subCost := sub.node.Cost
		extra := 0.0
		if e.rewrite {
			op = "HashJoin"
			if repeated {
				subCost = sub.rows * cost.CPUPerRow
			}
		} else if sub.correlated {
			extra = b.rows * sub.node.Cost
		}
		b.node = cost.Node{
			Op: op, Relation: b.node.Relation, Rows: b.rows,
			Cost:     b.node.Cost + subCost + extra,
			Children: []cost.Node{b.node, sub.node},
		}
		b.projectable = false
		e.addFeature("subquery:scalar_select")
		if sub.correlated {
			b.correlated = true
			e.addFeature("correlated_subquery")
		}
	}
	return nil
}

// Subquery selectivity heuristics are deterministic constants, not estimates
// from data: the same SQL always produces the same plan.
const (
	existsSelectivity     = 0.5
	inSubquerySelectivity = 0.5
	subquerySelectivity   = cost.DefaultSelectivity
	distinctSelectivity   = 0.8
)

func (e *env) applyOperators(b *block, stmt *sqlparse.SelectStmt, sources []*source) {
	if len(stmt.GroupBy) > 0 || len(stmt.Aggregates) > 0 || stmt.GroupByAll || stmt.GroupByOther {
		groups := estimateGroups(stmt, sources, b.rows)
		keys := groupKeys(stmt)
		preordered := len(keys) > 0 && cost.OrderSatisfies(b.node.Order, keys)
		hash := chooseAggregate(b.rows, groups) && !preordered
		b.node = aggregateNode(b.node, groups, hash, preordered, keys)
		b.rows = groups
		switch {
		case hash:
			e.addFeature("group_by:hash")
		case preordered:
			e.addFeature("group_by:sort")
			e.addFeature("sort_eliminated")
		default:
			e.addFeature("group_by:sort")
			e.addFeature("sort")
		}
		if stmt.Having != nil {
			b.node = filterNode(b.node, "Having", cost.DefaultSelectivity)
			b.rows *= cost.DefaultSelectivity
			e.addFeature("having")
		}
	}
	if len(stmt.Windows) > 0 {
		b.node = windowNode(b.node, b.rows)
		e.addFeature("window:" + strings.ToLower(stmt.Windows[0].Name))
	}
	if stmt.Qualify != nil {
		b.node = filterNode(b.node, "Qualify", cost.DefaultSelectivity)
		b.rows *= cost.DefaultSelectivity
		e.addFeature("qualify")
	}
	if stmt.Distinct {
		hash := chooseAggregate(b.rows, b.rows*distinctSelectivity)
		b.node = distinctNode(b.node, b.rows*distinctSelectivity, hash)
		b.rows *= distinctSelectivity
		e.addFeature("distinct")
	}
	if len(stmt.OrderBy) > 0 || stmt.OrderByAll {
		keys := orderKeys(stmt)
		if len(keys) > 0 && cost.OrderSatisfies(b.node.Order, keys) {
			e.addFeature("sort_eliminated")
		} else {
			b.node = sortNode(b.node, keys)
			// cost.Compute replay does not model a Sort, so the plan is the
			// authoritative result from here on.
			b.projectable = false
			e.addFeature("sort")
		}
	}
}

// groupKeys returns the GROUP BY column names, or nil for a form that names no
// column (ordinal, ROLLUP, GROUP BY ALL): no prefix order can be proven there.
func groupKeys(stmt *sqlparse.SelectStmt) []string {
	if len(stmt.GroupBy) == 0 || stmt.GroupByAll || stmt.GroupByOther {
		return nil
	}
	keys := make([]string, 0, len(stmt.GroupBy))
	for _, ref := range stmt.GroupBy {
		keys = append(keys, ref.Name)
	}
	return keys
}

// orderKeys resolves ORDER BY names through SELECT-list aliases so an
// `ORDER BY alias` matches the column order an index scan already provides.
func orderKeys(stmt *sqlparse.SelectStmt) []string {
	keys := make([]string, 0, len(stmt.OrderBy))
	for _, ref := range stmt.OrderBy {
		name := ref.Name
		for _, sel := range stmt.Select {
			if sel.Alias != "" && strings.EqualFold(sel.Alias, ref.Name) {
				name = sel.Name
				break
			}
		}
		keys = append(keys, name)
	}
	return keys
}

func (e *env) detectBlock(stmt *sqlparse.SelectStmt) {
	if stmt.Distinct {
		e.addFeature("distinct")
	}
	if len(stmt.DistinctOn) > 0 {
		e.addFeature("distinct_on")
	}
	if stmt.Having != nil {
		e.addFeature("having")
	}
	if len(stmt.GroupBy) > 0 {
		e.addFeature("group_by")
	}
	if stmt.GroupByAll {
		e.addFeature("group_by_all")
	}
	if stmt.GroupByOther {
		e.addFeature("group_by:expr")
	}
	if len(stmt.Windows) > 0 {
		e.addFeature("window:" + strings.ToLower(stmt.Windows[0].Name))
	}
	if len(stmt.Exprs) > 0 {
		e.addFeature("expr_projection")
	}
	if len(stmt.OrderBy) > 0 || stmt.OrderByAll {
		e.addFeature("order_by")
	}
	if stmt.Limit > 0 || stmt.Top > 0 {
		e.addFeature("limit")
	}
	if stmt.Offset > 0 {
		e.addFeature("offset")
	}
}

func estimateGroups(stmt *sqlparse.SelectStmt, sources []*source, rows float64) float64 {
	if len(stmt.GroupBy) == 0 {
		// GROUP BY ALL groups by every projected column; one group is the
		// conservative deterministic floor when no column list is written.
		return 1
	}
	groups := 1.0
	for _, ref := range stmt.GroupBy {
		distinct := 0
		if s, ok := findSource(sources, ref); ok {
			if col, ok := s.table.Column(ref.Name); ok {
				distinct = col.Distinct
			}
		}
		if distinct <= 0 {
			distinct = int(rows)
		}
		if distinct < 1 {
			distinct = 1
		}
		groups *= float64(distinct)
	}
	if groups > rows {
		groups = rows
	}
	if groups < 1 {
		groups = 1
	}
	return groups
}

func chooseAggregate(rows, groups float64) bool {
	if rows < 2 {
		rows = 2
	}
	hash := rows*cost.CPUPerRow + groups*cost.CPUPerRow
	sorted := rows*math.Log2(rows)*cost.CPUPerRow + rows*cost.CPUPerRow
	return hash <= sorted
}

// --- expression and source helpers ---------------------------------------

func findSource(sources []*source, ref sqlparse.ColumnRef) (*source, bool) {
	if ref.Table != "" {
		for _, s := range sources {
			if s.ref == ref.Table {
				return s, true
			}
		}
		return nil, false
	}
	var found *source
	matches := 0
	for _, s := range sources {
		if _, ok := s.table.Column(ref.Name); ok {
			found = s
			matches++
		}
	}
	if matches == 1 {
		return found, true
	}
	return nil, false
}

func sourceNamed(sources []*source, name string) (*source, bool) {
	for _, s := range sources {
		if s.ref == name {
			return s, true
		}
	}
	return nil, false
}

// columnExists is deliberately true for a qualified source even when the column
// is missing: the lowerer then raises the positioned "column does not exist"
// error instead of the planner silently treating it as an outer reference.
func columnExists(sources []*source, ref sqlparse.ColumnRef) bool {
	if ref.Table != "" {
		_, ok := sourceNamed(sources, ref.Table)
		return ok
	}
	for _, s := range sources {
		if _, ok := s.table.Column(ref.Name); ok {
			return true
		}
	}
	return false
}

// stripOuter rewrites predicates that only the outer query can resolve into a
// local estimate. It reports correlation; the predicate itself is priced by the
// outer SemiJoin/SubqueryFilter wrapper.
func stripOuter(expr sqlparse.Expr, local, outer func(sqlparse.ColumnRef) bool) (sqlparse.Expr, bool, error) {
	if expr == nil {
		return nil, false, nil
	}
	switch node := expr.(type) {
	case *sqlparse.AndExpr:
		left, leftCorr, err := stripOuter(node.Left, local, outer)
		if err != nil {
			return nil, false, err
		}
		right, rightCorr, err := stripOuter(node.Right, local, outer)
		if err != nil {
			return nil, false, err
		}
		if left == nil {
			return right, leftCorr || rightCorr, nil
		}
		if right == nil {
			return left, leftCorr || rightCorr, nil
		}
		return &sqlparse.AndExpr{Left: left, Right: right}, leftCorr || rightCorr, nil
	case *sqlparse.OrExpr:
		left, leftCorr, err := stripOuter(node.Left, local, outer)
		if err != nil {
			return nil, false, err
		}
		right, rightCorr, err := stripOuter(node.Right, local, outer)
		if err != nil {
			return nil, false, err
		}
		if left == nil || right == nil {
			// Dropping one side of an OR changes meaning; price it as unknown.
			return nil, true, nil
		}
		return &sqlparse.OrExpr{Left: left, Right: right}, leftCorr || rightCorr, nil
	case *sqlparse.CompareExpr:
		if node.Other == nil || node.Subquery != nil {
			if !local(node.Column) {
				if outer != nil && outer(node.Column) {
					return nil, true, nil
				}
			}
			return node, false, nil
		}
		columnLocal := local(node.Column)
		otherLocal := local(*node.Other)
		if columnLocal && otherLocal {
			return node, false, nil
		}
		columnOuter := !columnLocal && outer != nil && outer(node.Column)
		otherOuter := !otherLocal && outer != nil && outer(*node.Other)
		switch {
		case columnLocal && otherOuter:
			return &sqlparse.CompareExpr{Column: node.Column, Op: node.Op, Literal: paramLiteral(node.Column.Pos)}, true, nil
		case columnOuter && otherLocal:
			return &sqlparse.CompareExpr{Column: *node.Other, Op: flipOp(node.Op), Literal: paramLiteral(node.Column.Pos)}, true, nil
		case columnLocal && !otherLocal:
			return nil, true, nil
		case !columnLocal && otherLocal:
			return nil, true, nil
		default:
			return node, false, nil
		}
	case *sqlparse.LikeExpr:
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	case *sqlparse.InExpr:
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	case *sqlparse.FuncCompareExpr:
		if node.Other != nil {
			// A function-built join key correlates like any other comparison.
			columnLocal := local(node.Column)
			otherLocal := local(*node.Other)
			if columnLocal && otherLocal {
				return node, false, nil
			}
			if (columnLocal || otherLocal) && outer != nil &&
				((!columnLocal && outer(node.Column)) || (!otherLocal && outer(*node.Other))) {
				return node, true, nil
			}
			return node, false, nil
		}
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	case *sqlparse.ArithExpr:
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	case *sqlparse.BetweenExpr:
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	case *sqlparse.IsNullExpr:
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	case *sqlparse.ChainExpr:
		if node.Other != nil {
			columnLocal := local(node.Column)
			otherLocal := local(*node.Other)
			if columnLocal && otherLocal {
				return node, false, nil
			}
			if (columnLocal || otherLocal) && outer != nil &&
				((!columnLocal && outer(node.Column)) || (!otherLocal && outer(*node.Other))) {
				return node, true, nil
			}
			return node, false, nil
		}
		if !local(node.Column) {
			if outer != nil && outer(node.Column) {
				return nil, true, nil
			}
		}
		return node, false, nil
	}
	return expr, false, nil
}

func paramLiteral(pos sqlparse.Position) *sqlparse.Literal {
	return &sqlparse.Literal{Kind: "param", Pos: pos}
}

func flipOp(op string) string {
	switch op {
	case "<":
		return ">"
	case "<=":
		return ">="
	case ">":
		return "<"
	case ">=":
		return "<="
	}
	return op
}

// --- conservative join elimination ---------------------------------------

// detectRedundantJoins records every INNER/LEFT joined base table that
// contributes no column to SELECT/WHERE/GROUP BY/HAVING/ORDER BY. A table used
// only by other joins' ON clauses is a pass-through in a transitive chain such
// as a -> b -> c; it is reported as redundant but cannot be pruned alone
// without rewriting the remaining ON conditions.
//
// flagged is what the classifier reports; prunable is the subset safe to drop in
// the rewrite pass (nothing else references it). It never changes the normal
// plan, so the row-multiplying cost stays in the baseline.
// shortcut: a non-unique LEFT join dropped by rewrite can fan out rows, so the
// projected plan assumes the relation is functionally one-to-one; upgrade with
// FK/nullability metadata when the catalog carries it.
func (e *env) detectRedundantJoins(stmt *sqlparse.SelectStmt, kept map[string]bool) (flagged, prunable map[string]bool) {
	flagged, prunable = map[string]bool{}, map[string]bool{}
	if len(stmt.Joins) == 0 {
		return flagged, prunable
	}
	// `SELECT *` projects every joined column, so no relation is unreferenced.
	if len(stmt.Select) == 0 && len(stmt.Consts) == 0 && len(stmt.Aggregates) == 0 &&
		len(stmt.Windows) == 0 && len(stmt.Scalars) == 0 && len(stmt.Exprs) == 0 {
		return flagged, prunable
	}
	refTable := map[string]catalog.Table{}
	if tbl, ok := e.cat.Table(stmt.From.Name); ok {
		refTable[stmt.From.Ref()] = tbl
	}
	for _, join := range stmt.Joins {
		if tbl, ok := e.cat.Table(join.Table.Name); ok {
			refTable[join.Table.Ref()] = tbl
		}
	}
	prior := map[string]bool{}
	if ref := stmt.From.Ref(); ref != "" {
		prior[ref] = true
	}
	for i, join := range stmt.Joins {
		if join.Type != "INNER" && join.Type != "LEFT" {
			continue
		}
		if !kept[join.Table.Ref()] {
			// Already eliminated as a row-preserving unique LEFT join.
			continue
		}
		if join.Table.Subquery != nil || e.isCTE(join.Table.Name) {
			continue
		}
		tbl, ok := e.cat.Table(join.Table.Name)
		if !ok {
			continue
		}
		ref := join.Table.Ref()
		if e.referencedInOutput(stmt, ref, tbl) {
			prior[ref] = true
			continue
		}
		flagged[ref] = true
		e.addFeature("redundant_join:" + ref)
		// Removing an INNER join changes the row set unless the joined key is
		// unique (no multiplication) and the source column has a FK to it (no
		// filtering). A LEFT join only needs the unique side.
		if !e.referencedInOtherJoins(stmt, i, ref, tbl) && e.safeUnusedJoin(join, ref, tbl, prior, refTable) {
			prunable[ref] = true
			e.prunableRefs[ref] = true
		}
		prior[ref] = true
	}
	return flagged, prunable
}

// safeUnusedJoin proves the unused join is safe to drop from the rewrite.
func (e *env) safeUnusedJoin(join sqlparse.JoinClause, ref string, tbl catalog.Table, prior map[string]bool, refTable map[string]catalog.Table) bool {
	joinedKey, priorRef, priorKey, ok := joinEquality(join.On, ref, prior)
	if !ok {
		return false
	}
	if join.Type == "LEFT" {
		return uniqueColumn(tbl, joinedKey)
	}
	if !uniqueColumn(tbl, joinedKey) {
		return false
	}
	priorTbl, ok := refTable[priorRef]
	if !ok {
		return false
	}
	return hasForeignKey(priorTbl, priorKey, tbl.Name, joinedKey)
}

func joinEquality(on sqlparse.Expr, ref string, prior map[string]bool) (joinedKey, priorRef, priorKey string, ok bool) {
	for _, conj := range splitAnd(on) {
		cmp, isCmp := conj.(*sqlparse.CompareExpr)
		if !isCmp || cmp.Op != "=" || cmp.Other == nil || cmp.Subquery != nil {
			continue
		}
		switch {
		case cmp.Column.Table == ref && prior[cmp.Other.Table]:
			return cmp.Column.Name, cmp.Other.Table, cmp.Other.Name, true
		case cmp.Other.Table == ref && prior[cmp.Column.Table]:
			return cmp.Other.Name, cmp.Column.Table, cmp.Column.Name, true
		}
	}
	return "", "", "", false
}

func hasForeignKey(tbl catalog.Table, column, refTable, refColumn string) bool {
	for _, fk := range tbl.ForeignKeys {
		if !containsFold(fk.Columns, column) {
			continue
		}
		if !strings.EqualFold(shortName(fk.RefTable), shortName(refTable)) {
			continue
		}
		if len(fk.RefColumns) == 0 || containsFold(fk.RefColumns, refColumn) {
			return true
		}
	}
	return false
}

func containsFold(list []string, want string) bool {
	for _, item := range list {
		if strings.EqualFold(item, want) {
			return true
		}
	}
	return false
}

// eliminateLeftJoins drops a LEFT JOIN whose right relation is not referenced
// outside that join's own ON clause, joins on an equality with an earlier
// relation, and whose join key is unique on the dropped table. The equality
// matches at most one row, so removing it preserves every left row even when no
// match exists.
//
// shortcut: INNER joins are not eliminated. Without FK/nullability metadata an
// inner join may multiply rows (one-to-many), so removing it would change the
// row count; only the row-preserving LEFT case is safe.
func (e *env) eliminateLeftJoins(stmt *sqlparse.SelectStmt) []sqlparse.JoinClause {
	if len(stmt.Joins) == 0 {
		return stmt.Joins
	}
	// `SELECT *` projects every joined column, so no relation is unreferenced.
	if len(stmt.Select) == 0 && len(stmt.Consts) == 0 && len(stmt.Aggregates) == 0 &&
		len(stmt.Windows) == 0 && len(stmt.Scalars) == 0 && len(stmt.Exprs) == 0 {
		return stmt.Joins
	}
	prior := map[string]bool{}
	if ref := stmt.From.Ref(); ref != "" {
		prior[ref] = true
	}
	kept := make([]sqlparse.JoinClause, 0, len(stmt.Joins))
	for i, join := range stmt.Joins {
		ref := join.Table.Ref()
		if join.Type == "LEFT" && join.Table.Subquery == nil && !e.isCTE(join.Table.Name) {
			if tbl, ok := e.cat.Table(join.Table.Name); ok {
				if key, ok := joinKeyToPrior(join.On, ref, prior); ok &&
					uniqueColumn(tbl, key) && !e.referencedOutsideJoin(stmt, i, ref, tbl) {
					e.addFeature("join_eliminated:" + ref)
					continue
				}
			}
		}
		kept = append(kept, join)
		prior[ref] = true
	}
	return kept
}

func (e *env) isCTE(name string) bool {
	_, ok := e.ctes[strings.ToLower(name)]
	return ok
}

// joinKeyToPrior finds `dropped.col = earlier.col` in the ON clause and returns
// the column on the dropped side. A qualifier that is not an earlier relation is
// not a join to this block.
func joinKeyToPrior(on sqlparse.Expr, ref string, prior map[string]bool) (string, bool) {
	for _, conj := range splitAnd(on) {
		cmp, ok := conj.(*sqlparse.CompareExpr)
		if !ok || cmp.Op != "=" || cmp.Other == nil || cmp.Subquery != nil {
			continue
		}
		switch {
		case cmp.Column.Table == ref && prior[cmp.Other.Table]:
			return cmp.Column.Name, true
		case cmp.Other.Table == ref && prior[cmp.Column.Table]:
			return cmp.Other.Name, true
		}
	}
	return "", false
}

// uniqueColumn requires a single-column unique index, which is the only shape
// that guarantees at most one match per left row. A composite unique key does
// not make its leading column unique on its own.
func uniqueColumn(tbl catalog.Table, column string) bool {
	for _, idx := range tbl.Indexes {
		if idx.Unique && len(idx.Columns) == 1 && strings.EqualFold(idx.Columns[0], column) {
			return true
		}
	}
	return false
}

// referencedOutsideJoin reports whether the relation is used anywhere except its
// own ON clause. An unqualified name that matches one of its columns counts as a
// reference: it could be that column, so keeping the join stays correct.
func (e *env) referencedOutsideJoin(stmt *sqlparse.SelectStmt, self int, ref string, tbl catalog.Table) bool {
	columns := make(map[string]bool, len(tbl.Columns))
	for _, col := range tbl.Columns {
		columns[strings.ToLower(col.Name)] = true
	}
	found := false
	check := func(col sqlparse.ColumnRef) {
		if col.Table == ref || (col.Table == "" && columns[strings.ToLower(col.Name)]) {
			found = true
		}
	}
	walkStmtRefs(stmt, check, self)
	return found
}

// referencedInOutput reports whether the relation feeds a projection, filter,
// group, having, order, qualify or aggregate expression. JOIN ON clauses are
// deliberately excluded: a pass-through chain table is only an equality bridge.
func (e *env) referencedInOutput(stmt *sqlparse.SelectStmt, ref string, tbl catalog.Table) bool {
	columns := make(map[string]bool, len(tbl.Columns))
	for _, col := range tbl.Columns {
		columns[strings.ToLower(col.Name)] = true
	}
	found := false
	check := func(col sqlparse.ColumnRef) {
		if col.Table == ref || (col.Table == "" && columns[strings.ToLower(col.Name)]) {
			found = true
		}
	}
	// -2 skips every JOIN ON clause in this block.
	walkStmtRefs(stmt, check, -2)
	return found
}

// referencedInOtherJoins reports whether another join's ON condition still
// needs this relation. Such a relation is reported but not pruned: dropping it
// would leave a dangling reference, and simplifying a transitive chain is a
// separate rewrite.
func (e *env) referencedInOtherJoins(stmt *sqlparse.SelectStmt, self int, ref string, tbl catalog.Table) bool {
	columns := make(map[string]bool, len(tbl.Columns))
	for _, col := range tbl.Columns {
		columns[strings.ToLower(col.Name)] = true
	}
	found := false
	check := func(col sqlparse.ColumnRef) {
		if col.Table == ref || (col.Table == "" && columns[strings.ToLower(col.Name)]) {
			found = true
		}
	}
	for i, join := range stmt.Joins {
		if i == self {
			continue
		}
		walkExprRefs(join.On, check)
	}
	return found
}

func walkStmtRefs(stmt *sqlparse.SelectStmt, add func(sqlparse.ColumnRef), skipJoin int) {
	if stmt == nil {
		return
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
		for _, col := range expr.Columns {
			add(col)
		}
	}
	walkExprRefs(stmt.Where, add)
	walkExprRefs(stmt.Having, add)
	walkExprRefs(stmt.Qualify, add)
	for i, join := range stmt.Joins {
		// -2 means "no join ON clause counts as a reference" (the redundant-join
		// output walk); -1 keeps every join.
		if skipJoin != -2 && i != skipJoin {
			walkExprRefs(join.On, add)
		}
	}
	for _, scalar := range stmt.Scalars {
		walkStmtRefs(scalar.Subquery, add, -1)
	}
}

func walkExprRefs(expr sqlparse.Expr, add func(sqlparse.ColumnRef)) {
	switch node := expr.(type) {
	case *sqlparse.AndExpr:
		walkExprRefs(node.Left, add)
		walkExprRefs(node.Right, add)
	case *sqlparse.OrExpr:
		walkExprRefs(node.Left, add)
		walkExprRefs(node.Right, add)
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
