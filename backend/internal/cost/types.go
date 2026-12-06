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

// PlanSpec is what lowering produces and what the cost model consumes. It holds
// no SQL text and no predicate tree: only resolved names and selectivities, so
// the cost model stays a pure function of numbers.
type PlanSpec struct {
	Table        string     `json:"table"`
	FilterColumn string     `json:"filterColumn,omitempty"`
	Selectivity  float64    `json:"selectivity,omitempty"`
	Joins        []JoinSpec `json:"joins,omitempty"`
}

// Candidate is a ranked index recommendation with projected impact.
type Candidate struct {
	DDL              string        `json:"ddl"`
	ProjectedCost    float64       `json:"projectedCost"`
	CostReductionPct float64       `json:"costReductionPct"`
	EstimatedSizeKb  float64       `json:"estimatedSizeKb"`
	WriteOverheadPct float64       `json:"writeOverheadPct"`
	Index            catalog.Index `json:"index"`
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
	// Detection and classification travel with the answer so the UI never has
	// to re-derive them in TypeScript.
	DetectedDialect   string   `json:"detected_dialect,omitempty"`
	DialectConfidence float64  `json:"dialect_confidence,omitempty"`
	DialectCues       []string `json:"dialect_cues,omitempty"`
	Features          []string `json:"features,omitempty"`
	BottleneckKind    string   `json:"bottleneck_kind,omitempty"`
	BottleneckDetail  string   `json:"bottleneck_detail,omitempty"`
	WriteRatePerSec   int      `json:"write_rate_per_sec,omitempty"`
}
