package sqlparse

// SelectStmt is the scoped AST produced by Parse and ParseQuery. Select is
// empty for `SELECT *`.
//
// ParseQuery fills the query-level fields (CTEs, SetOps, operators); Parse
// leaves them zero so the single-block compileSql contract is unchanged.
type SelectStmt struct {
	Select []ColumnRef
	From   TableRef
	Joins  []JoinClause
	Where  Expr

	// Block-level clauses. Only ParseQuery sets them.
	Distinct   bool
	GroupBy    []ColumnRef
	Having     Expr
	Aggregates []FuncCall
	Windows    []WindowExpr
	Consts     []SelectConst
	Scalars    []SelectScalar
	// Exprs are SELECT-list items that are neither a column, aggregate, constant
	// nor scalar subquery (arithmetic, CASE, CAST, COALESCE, EXTRACT). The block
	// is not projectable when they exist.
	Exprs []ExprProjection

	// Clauses after HAVING. Cost records them as features and ignores them.
	DistinctOn []ColumnRef
	GroupByAll bool
	// GroupByOther records a non-column GROUP BY form (ordinal, ROLLUP, CUBE,
	// GROUPING SETS) that cost ignores.
	GroupByOther bool
	OrderBy      []ColumnRef
	OrderByAll   bool
	Qualify      Expr
	Top          int // T-SQL SELECT TOP n
	Limit        int // 0 when absent
	Offset       int

	// Query-level structure. Only ParseQuery sets them.
	CTEs      []CTE
	Recursive bool
	SetOps    []SetOp
}

// CTE is one `name [(cols)] AS (body)` definition in a WITH clause.
type CTE struct {
	Name    string
	Columns []string
	Body    *SelectStmt
	Pos     Position
}

// SetOp is one `UNION [ALL] | INTERSECT | EXCEPT` step. INTERSECT binds tighter
// than UNION/EXCEPT, so Right may itself carry SetOps: `A UNION B INTERSECT C`
// is stored as A with one UNION step whose Right is B with one INTERSECT step.
type SetOp struct {
	Kind  string
	All   bool
	Right *SelectStmt
	Pos   Position
}

// TableRef keeps the source position so lowering errors point at the table name.
// Name is the name written in SQL for a base table or CTE, or the alias for a
// derived table. Subquery is set for `FROM (SELECT ...) alias`.
type TableRef struct {
	Name     string
	Alias    string
	Pos      Position
	Subquery *SelectStmt
}

// Ref is the name predicates and joins use for this table: the alias if set.
func (t TableRef) Ref() string {
	if t.Alias != "" {
		return t.Alias
	}
	return t.Name
}

// JoinClause is one `[INNER|LEFT|RIGHT|FULL|CROSS] JOIN` step. Type is always
// uppercase; a CROSS join has no ON clause.
type JoinClause struct {
	Type  string
	Table TableRef
	On    Expr
	Pos   Position
}

// ColumnRef is `name` or `table.name`. Table holds the qualifier as written.
// Alias is only set on a SELECT-list item (`id AS order_id`). Desc is only set
// on an ORDER BY item.
type ColumnRef struct {
	Table string
	Name  string
	Alias string
	Desc  bool
	Pos   Position
}

// FuncCall is an aggregate in the SELECT list (`count(*)`, `sum(total)`).
// Columns lists every column the argument expression reads, so a join used only
// inside `SUM(a.x * b.y)` is not mistaken for an unused join.
type FuncCall struct {
	Name     string
	Column   ColumnRef
	Columns  []ColumnRef
	HasArg   bool
	Star     bool
	Distinct bool // COUNT(DISTINCT col)
	Alias    string
	Pos      Position
}

// ExprProjection is one arithmetic/CASE/CAST/COALESCE projection: the alias and
// the columns it references, nothing else. The block is non-projectable.
type ExprProjection struct {
	Alias   string
	Columns []ColumnRef
	Pos     Position
}

// WindowExpr is a window function in the SELECT list. The frame clause is
// accepted but not costed: only PARTITION BY and ORDER BY affect the estimate.
type WindowExpr struct {
	Name        string
	Column      ColumnRef
	Columns     []ColumnRef
	HasArg      bool
	Star        bool
	PartitionBy []ColumnRef
	OrderBy     []ColumnRef
	Alias       string
	Pos         Position
}

// SelectConst is a literal in the SELECT list (`SELECT 1`).
type SelectConst struct {
	Alias string
	Pos   Position
}

// SelectScalar is a scalar subquery in the SELECT list.
type SelectScalar struct {
	Subquery *SelectStmt
	Alias    string
	Pos      Position
}

// Literal is a string, number, or NULL.
type Literal struct {
	Kind string
	Text string
	Pos  Position
}

// Expr is a boolean expression node in a WHERE or ON clause.
type Expr interface{ isExpr() }

type AndExpr struct{ Left, Right Expr }

type OrExpr struct{ Left, Right Expr }

// CompareExpr is `column <op> value`, `column <op> column` (a join predicate),
// or `column <op> (SELECT ...)` (a scalar subquery).
type CompareExpr struct {
	Column   ColumnRef
	Op       string
	Literal  *Literal
	Other    *ColumnRef
	Subquery *SelectStmt
}

type LikeExpr struct {
	Column  ColumnRef
	Negated bool
	Pattern Literal
}

// InExpr is `column [NOT] IN (values...)` or `column [NOT] IN (SELECT ...)`.
type InExpr struct {
	Column   ColumnRef
	Not      bool
	Values   []Literal
	Subquery *SelectStmt
	Pos      Position
}

// ExistsExpr is `[NOT] EXISTS (SELECT ...)`.
type ExistsExpr struct {
	Not      bool
	Subquery *SelectStmt
	Pos      Position
}

// FuncCompareExpr is a non-sargable predicate such as `LOWER(status) = 'x'`.
// Other is set when the right side is a column (`CAST(ts AS DATE) = d.day`),
// mutually exclusive with Literal. Expression is the function call rendered for
// an expression index (`LOWER(email)`, `EXTRACT(YEAR FROM order_date)`).
type FuncCompareExpr struct {
	Function   string
	Expression string
	Column     ColumnRef
	Op         string
	Literal    *Literal
	Other      *ColumnRef
	Pos        Position
}

// ArithExpr is a non-sargable predicate such as `qty + 1 = 10`.
type ArithExpr struct {
	Column  ColumnRef
	ArithOp string
	Amount  Literal
	Op      string
	Literal *Literal
	Pos     Position
}

// BetweenExpr is `column BETWEEN low AND high` (or NOT BETWEEN).
type BetweenExpr struct {
	Column  ColumnRef
	Low     Literal
	High    Literal
	Negated bool
	Pos     Position
}

// IsNullExpr is `column IS [NOT] NULL`.
type IsNullExpr struct {
	Column  ColumnRef
	Negated bool
	Pos     Position
}

// ChainExpr is a base column with postfix operators (JSON access, cast,
// arithmetic) and an optional final comparison. The chain is non-sargable, but
// the leftmost column is still the filter column for costing.
type ChainExpr struct {
	Column   ColumnRef
	Chain    string
	Op       string
	Literal  *Literal
	Other    *ColumnRef
	Subquery *SelectStmt
	Pos      Position
}

func (*AndExpr) isExpr()         {}
func (*OrExpr) isExpr()          {}
func (*CompareExpr) isExpr()     {}
func (*LikeExpr) isExpr()        {}
func (*InExpr) isExpr()          {}
func (*ExistsExpr) isExpr()      {}
func (*FuncCompareExpr) isExpr() {}
func (*ArithExpr) isExpr()       {}
func (*BetweenExpr) isExpr()     {}
func (*IsNullExpr) isExpr()      {}
func (*ChainExpr) isExpr()       {}
