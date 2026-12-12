package cost

import (
	"errors"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// Cost constants follow the PostgreSQL planner defaults documented in
// src/include/optimizer/cost.h (cpu_tuple_cost = 0.01, random_page_cost = 4.0),
// so an estimate here reads like a PostgreSQL EXPLAIN number rather than an
// invented score.
const (
	CPUPerRow      = 0.01
	RandomPageCost = 4.0
)

// HashBuildPenalty is not from PostgreSQL: it is a fixed startup charge for
// building the hash table, so a tuple nested loop wins on genuinely tiny inputs.
const HashBuildPenalty = 4.0

const DefaultSelectivity = 0.01

// DialectDuckDB is the only profile whose columnar/vectorized behaviour the
// cost model models explicitly. Every other dialect keeps the row-oriented
// PostgreSQL defaults above; no existing postgres/mysql constant changes.
const DialectDuckDB = "duckdb"

// DuckDB profile. A columnar scan reads only the projected columns, a hash join
// keeps its build side in a vector budget, and a cross-database join has to go
// through ATTACH, whose pushdown can fail. These are deterministic constants,
// not estimates from data.
const (
	DuckDBVectorBudgetBytes = 64 << 20 // build-side bytes held in memory
	DuckDBBuildRowBytes     = 64       // approximate bytes per build-side row
	DuckDBSpillPenalty      = 1.25     // multiplier when the build side spills
	DuckDBAttachPenalty     = 1.25     // extra factor for an ATTACH cross-DB join
)

var ErrUnknownTable = errors.New("cost: table not in catalog")

type Node struct {
	Op            string  `json:"op"`
	Relation      string  `json:"relation"`
	Index         string  `json:"index,omitempty"`
	Rows          float64 `json:"rows"`
	Pages         float64 `json:"pages"`
	Cost          float64 `json:"cost"`
	Children      []Node  `json:"children,omitempty"`
	IsBottleneck  bool    `json:"isBottleneck,omitempty"`
	Table         string  `json:"table,omitempty"`
	IndexName     string  `json:"indexName,omitempty"`
	EstimatedRows float64 `json:"estimatedRows,omitempty"`
	// RowBytes is the table's full row width; ProjectedBytes is what a
	// column-pruning scan actually reads (equal when the whole row is used).
	RowBytes       int `json:"rowBytes,omitempty"`
	ProjectedBytes int `json:"projectedBytes,omitempty"`
	// Order is the leading sort order the node already produces: an index
	// scan's index columns, or a merge join's key. Nil means no guarantee.
	Order []string `json:"order,omitempty"`
}

type Plan struct {
	Root  Node    `json:"root"`
	Total float64 `json:"total"`
}

// JoinSpec is one lowered join: the table, the key column used to reach it, and
// the fraction of pairs that survive the ON clause. Kind is set only for the
// joins the cost model cannot express with a key column (CROSS, FULL).
type JoinSpec struct {
	Table       string  `json:"table"`
	Column      string  `json:"column,omitempty"`
	Selectivity float64 `json:"selectivity,omitempty"`
	Kind        string  `json:"kind,omitempty"`
}

// Sargability labels a predicate by whether a B-tree seek can start at it. The
// five values are the published set; the key-prefix builder uses only the
// SARGABLE ones, while a NON_SARGABLE_FUNC predicate can still drive an
// expression index.
const (
	SargableEQ      = "SARGABLE_EQ"
	SargableRange   = "SARGABLE_RANGE"
	SargableIn      = "SARGABLE_IN"
	NonSargableFunc = "NON_SARGABLE_FUNC"
	NonSargableLike = "NON_SARGABLE_LIKE_PREFIX"
)

// PredicateSpec is one resolved WHERE conjunct. Value is the literal rendered
// as SQL (quotes included) so a partial index can carry the same predicate;
// Expr is the function expression for a NON_SARGABLE_FUNC predicate.
type PredicateSpec struct {
	Table       string  `json:"table,omitempty"`
	Column      string  `json:"column,omitempty"`
	Op          string  `json:"op,omitempty"`
	Value       string  `json:"value,omitempty"`
	Expr        string  `json:"expr,omitempty"`
	Selectivity float64 `json:"selectivity,omitempty"`
	Sargability string  `json:"sargability,omitempty"`
}

// OrderSpec is one resolved ORDER BY / GROUP BY item.
type OrderSpec struct {
	Table  string `json:"table,omitempty"`
	Column string `json:"column,omitempty"`
	Desc   bool   `json:"desc,omitempty"`
}

// ProjectionSpec is the minimal column set one table must read. DuckDB uses it
// for columnar width; the ranker uses it for a covering index.
type ProjectionSpec struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
}

// PlanSpec is what lowering produces and what the cost model consumes. It holds
// no SQL text and no predicate tree: only resolved names and selectivities, so
// the cost model stays a pure function of numbers.
type PlanSpec struct {
	Table        string           `json:"table"`
	FilterColumn string           `json:"filterColumn,omitempty"`
	Selectivity  float64          `json:"selectivity,omitempty"`
	Joins        []JoinSpec       `json:"joins,omitempty"`
	Predicates   []PredicateSpec  `json:"predicates,omitempty"`
	OrderBy      []OrderSpec      `json:"orderBy,omitempty"`
	GroupBy      []OrderSpec      `json:"groupBy,omitempty"`
	Projection   []ProjectionSpec `json:"projection,omitempty"`
}

// Candidate is a ranked index recommendation with projected impact. Kind names
// the synthesis shape (single, composite, covering, partial, expression) so the
// UI can distinguish an expression index from an ordinary one.
type Candidate struct {
	DDL              string        `json:"ddl"`
	Kind             string        `json:"kind,omitempty"`
	Note             string        `json:"note,omitempty"`
	ProjectedCost    float64       `json:"projectedCost"`
	CostReductionPct float64       `json:"costReductionPct"`
	EstimatedSizeKb  float64       `json:"estimatedSizeKb"`
	WriteOverheadPct float64       `json:"writeOverheadPct"`
	Index            catalog.Index `json:"index"`
}

// Warning is one deterministic catalog observation that is not a candidate:
// a redundant index or a selectivity at which a scan is the right answer.
type Warning struct {
	Kind    string `json:"kind"`
	Table   string `json:"table,omitempty"`
	Message string `json:"message,omitempty"`
	DDL     string `json:"ddl,omitempty"`
}

// RewriteOption is one deterministic advisory SQL draft. Kind is "safe" (no
// semantic/cardinality change) or "advanced" (requires verified constraints).
// It is part of the local plan result, never of the compact PlanSummary.
type RewriteOption struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	SQL   string `json:"sql,omitempty"`
	Note  string `json:"note,omitempty"`
}

// PlanTreeResult holds structured operator trees for baseline and projected plans.
type PlanTreeResult struct {
	Baseline  Node `json:"baseline"`
	Projected Node `json:"projected"`
}

// Result is the what-if answer returned to the runtime.
type Result struct {
	Before       Plan            `json:"before"`
	After        Plan            `json:"after"`
	DeltaPercent float64         `json:"deltaPercent"`
	Recommended  []catalog.Index `json:"recommended"`
	ExportSQL    string          `json:"exportSql"`
	Spec         PlanSpec        `json:"spec"`
	PlanTree     *PlanTreeResult `json:"planTree,omitempty"`
	Candidates   []Candidate     `json:"candidates,omitempty"`
	Warnings     []Warning       `json:"warnings,omitempty"`
	// Detection and classification travel with the answer so the UI never has
	// to re-derive them in TypeScript.
	DetectedDialect   string   `json:"detected_dialect,omitempty"`
	DialectConfidence float64  `json:"dialect_confidence,omitempty"`
	DialectCues       []string `json:"dialect_cues,omitempty"`
	Features          []string `json:"features,omitempty"`
	BottleneckKind    string   `json:"bottleneck_kind,omitempty"`
	BottleneckDetail  string   `json:"bottleneck_detail,omitempty"`
	WriteRatePerSec   int      `json:"write_rate_per_sec,omitempty"`
	// RewriteSQL is the deterministic antipattern rewrite shown beside the plan.
	RewriteSQL     string          `json:"rewrite_sql,omitempty"`
	RewriteOptions []RewriteOption `json:"rewrite_options,omitempty"`
}
