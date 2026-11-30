package sqlparse

// SelectStmt is the scoped AST produced by Parse. Select is empty for `SELECT *`.
type SelectStmt struct {
	Select []ColumnRef
	From   TableRef
	Joins  []JoinClause
	Where  Expr
}

// TableRef keeps the source position so lowering errors point at the table name.
type TableRef struct {
	Name  string
	Alias string
	Pos   Position
}

// Ref is the name predicates and joins use for this table: the alias if set.
func (t TableRef) Ref() string {
	if t.Alias != "" {
		return t.Alias
	}
	return t.Name
}

// JoinClause is one `[INNER|LEFT|RIGHT] JOIN ... ON <expr>`.
type JoinClause struct {
	Type  string
	Table TableRef
	On    Expr
	Pos   Position
}

// ColumnRef is `name` or `table.name`. Table holds the qualifier as written.
type ColumnRef struct {
	Table string
	Name  string
	Pos   Position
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

// CompareExpr is `column <op> value` or `column <op> column` (a join predicate).
type CompareExpr struct {
	Column  ColumnRef
	Op      string
	Literal *Literal
	Other   *ColumnRef
}

type LikeExpr struct {
	Column  ColumnRef
	Negated bool
	Pattern Literal
}

func (*AndExpr) isExpr()     {}
func (*OrExpr) isExpr()      {}
func (*CompareExpr) isExpr() {}
func (*LikeExpr) isExpr()    {}
