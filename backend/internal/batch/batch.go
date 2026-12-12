// Package batch runs one stateful SQL batch inside the WeWasWasWasm module.
//
// A batch is a Database -> Schema -> Table session catalog plus an ordered list
// of statements. DDL mutates the session catalog, so a SELECT later in the same
// batch sees the index or table an earlier statement created. Nothing is
// returned to the caller unless it asks to commit: the analysis is ephemeral by
// design (AGENTS.md: no destructive catalog changes without a commit).
//
// Only the compact top-k PlanSummary leaves the module, never SQL text or the
// AST: the LLM boundary must stay far below its context limit.
package batch

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/planner"
)

// Hard limits (Worldwide Agentic Web MVP Profile 0.3, project contract). Every
// one is checked before the work it bounds, so an oversized batch is rejected
// before it allocates.
const (
	MaxSQLBytes     = 5 << 20 // 5 MiB, or roughly 50k tokens
	MaxStatements   = 500
	MaxNestingDepth = 16
	// Large enough for the opt-in heavy catalogs: 200 databases and a few
	// thousand tables, including the qualified aliases the browser sends.
	MaxDatabases         = 256
	MaxSchemasPerDB      = 32
	MaxTablesPerSchema   = 8192
	MaxJoinsPerBlock     = 32
	MaxAttachURIBytes    = 512 // ATTACH target, before any of it is stored
	TopKSummaries        = 5
	MaxSummaryBytes      = 800
	MaxLLMPayloadBytes   = 12 << 10
	CrossDatabasePenalty = 1.5 // per extra database in one query block
	// classifyScript bounds: at most 200 per-statement entries and 2 KiB of
	// JSON, so a large import cannot grow the response without limit.
	MaxScriptStatements   = 200
	MaxScriptSummaryBytes = 2 << 10
)

var ErrLimit = errors.New("batch: hard limit exceeded")

// ErrAttachURI rejects an unbounded ATTACH target. The secret-bearing URI is
// never stored: only its redacted form reaches a label (see redactURI).
var ErrAttachURI = errors.New("batch: ATTACH URI rejected")

// Database is one dialect-profile entry of the session catalog.
type Database struct {
	Name    string   `json:"name"`
	Dialect string   `json:"dialect,omitempty"`
	Schemas []Schema `json:"schemas"`
}

type Schema struct {
	Name   string          `json:"name"`
	Tables []catalog.Table `json:"tables"`
}

type Request struct {
	Databases       []Database  `json:"databases"`
	DefaultDatabase string      `json:"default_database,omitempty"`
	DefaultSchema   string      `json:"default_schema,omitempty"`
	SearchPath      []string    `json:"search_path,omitempty"`
	Statements      []Statement `json:"statements"`
	Commit          bool        `json:"commit"`
}

type Statement struct {
	SQL string `json:"sql"`
}

type Limits struct {
	SQLBytes        int `json:"sql_bytes"`
	Statements      int `json:"statements"`
	NestingDepth    int `json:"nesting_depth"`
	Databases       int `json:"databases"`
	SchemasPerDB    int `json:"schemas_per_db"`
	TablesPerSchema int `json:"tables_per_schema"`
	JoinsPerBlock   int `json:"joins_per_block"`
	TopSummaries    int `json:"top_summaries"`
	SummaryBytes    int `json:"summary_bytes_per_item"`
	LLMPayloadBytes int `json:"llm_payload_bytes"`
}

func DefaultLimits() Limits {
	return Limits{
		SQLBytes: MaxSQLBytes, Statements: MaxStatements, NestingDepth: MaxNestingDepth,
		Databases: MaxDatabases, SchemasPerDB: MaxSchemasPerDB, TablesPerSchema: MaxTablesPerSchema,
		JoinsPerBlock: MaxJoinsPerBlock, TopSummaries: TopKSummaries,
		SummaryBytes: MaxSummaryBytes, LLMPayloadBytes: MaxLLMPayloadBytes,
	}
}

type StatementResult struct {
	Index      int      `json:"index"`
	Kind       string   `json:"kind"`
	Effect     string   `json:"effect_classification,omitempty"`
	CostBefore float64  `json:"cost_before,omitempty"`
	CostAfter  float64  `json:"cost_after,omitempty"`
	Affected   []string `json:"affected_objects,omitempty"`
	// RowDelta is the deterministic estimate of rows an INSERT/UPDATE/DELETE/
	// MERGE/REPLACE/UPSERT changes. SELECT and DDL leave it zero and omitted.
	RowDelta   float64  `json:"row_delta,omitempty"`
	Bottleneck string   `json:"bottleneck,omitempty"`
	Features   []string `json:"features,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// ScriptStatement is one classification row of an imported script. It carries
// only the kind and effect, never the SQL text. Classification mirrors
// Effect so the browser confirm gate can read one field name without the
// importer re-classifying SQL in TypeScript; Risk is set for destructive rows
// only. The extra names are additive: existing readers keep effect_classification.
type ScriptStatement struct {
	Index          int    `json:"statement_index"`
	Kind           string `json:"kind"`
	Effect         string `json:"effect_classification"`
	Classification string `json:"classification"`
	Risk           string `json:"risk,omitempty"`
}

// ScriptSummary is what the catalog importer reads instead of re-detecting
// statements in TypeScript. Counters cover the whole script; Statements may be
// trimmed to stay inside MaxScriptSummaryBytes.
type ScriptSummary struct {
	Statements  []ScriptStatement `json:"statements"`
	Read        int               `json:"read"`
	Write       int               `json:"write"`
	Destructive int               `json:"destructive"`
	Ignored     int               `json:"ignored"`
}

// PlanSummary is the only shape the orchestrator LLM is allowed to read.
type PlanSummary struct {
	Statement         int      `json:"statement"`
	Kind              string   `json:"kind"`
	Tables            []string `json:"tables"`
	Plan              string   `json:"plan"`
	Cost              float64  `json:"cost"`
	Rows              float64  `json:"rows"`
	Bottleneck        string   `json:"bottleneck,omitempty"`
	DetectedDialect   string   `json:"detected_dialect,omitempty"`
	DialectConfidence float64  `json:"dialect_confidence,omitempty"`
	DialectCues       []string `json:"dialect_cues,omitempty"`
	// BottleneckDetail is the physical explanation behind Bottleneck: one
	// engine-specific sentence, never a repeat of the cost figure.
	BottleneckDetail string   `json:"bottleneck_detail,omitempty"`
	CrossDatabase    bool     `json:"cross_database,omitempty"`
	RecommendedDDL   []string `json:"recommended_ddl,omitempty"`
	Note             string   `json:"note,omitempty"`
	Risk             string   `json:"risk,omitempty"`
	// RowDelta mirrors StatementResult.RowDelta on the DML summary; SELECT and
	// DDL summaries leave it zero and omitted.
	RowDelta float64 `json:"row_delta,omitempty"`
}

// DiscoveredDatabase is a database a DDL import declared beyond the 256-database
// mount limit. It is reported, not mounted, so the UI can offer a selective one.
type DiscoveredDatabase struct {
	Name    string `json:"name"`
	Dialect string `json:"dialect,omitempty"`
}

type Response struct {
	Statements          []StatementResult    `json:"statements"`
	TopSummaries        []PlanSummary        `json:"top_k_summaries"`
	SummaryBytes        int                  `json:"plan_summary_bytes"`
	CrossDatabaseJoins  int                  `json:"cross_database_joins"`
	DiscoveredDatabases []DiscoveredDatabase `json:"discovered_databases,omitempty"`
	Limits              Limits               `json:"limits"`
	Committed           bool                 `json:"committed"`
	Catalog             []Database           `json:"catalog,omitempty"`
}

// Trace carries the phase split the rpc.Meta contract reports.
type Trace struct {
	ParseMS      float64
	CostMS       float64
	Statements   int
	SummaryBytes int
}

type tableRef struct {
	db, schema string
	table      catalog.Table
	qualified  string
}

type session struct {
	databases   []Database
	defaultDB   string
	defaultSch  string
	searchPath  []string
	byName      map[string][]tableRef
	byQualified map[string]tableRef
	discovered  []DiscoveredDatabase
}

func norm(part string) string {
	part = strings.TrimSpace(part)
	if len(part) >= 2 {
		if (part[0] == '"' && part[len(part)-1] == '"') ||
			(part[0] == '`' && part[len(part)-1] == '`') ||
			(part[0] == '[' && part[len(part)-1] == ']') {
			part = part[1 : len(part)-1]
		}
	}
	return part
}

func splitName(name string) []string {
	raw := strings.Split(name, ".")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		if p := norm(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *session) reset() {
	s.byName = map[string][]tableRef{}
	s.byQualified = map[string]tableRef{}
	for _, db := range s.databases {
		for _, sc := range db.Schemas {
			for _, tbl := range sc.Tables {
				ref := tableRef{db: db.Name, schema: sc.Name, table: tbl, qualified: db.Name + "." + sc.Name + "." + tbl.Name}
				s.byQualified[ref.qualified] = ref
				for _, key := range []string{tbl.Name, sc.Name + "." + tbl.Name, ref.qualified} {
					s.byName[strings.ToLower(key)] = append(s.byName[strings.ToLower(key)], ref)
				}
			}
		}
	}
}

// resolve maps a 1/2/3-part name to exactly one table or fails closed.
func (s *session) resolve(name string) (tableRef, error) {
	parts := splitName(name)
	if len(parts) == 0 || len(parts) > 3 {
		return tableRef{}, fmt.Errorf("batch: invalid table name %q", name)
	}
	key := strings.ToLower(strings.Join(parts, "."))
	cands := s.byName[key]
	switch len(cands) {
	case 0:
		return tableRef{}, fmt.Errorf("batch: table %q is not in the session catalog", name)
	case 1:
		return cands[0], nil
	}
	// More than one candidate: the default database/schema and the search path
	// decide. Everything else stays ambiguous instead of guessing.
	var preferred []tableRef
	for _, cand := range cands {
		if cand.db != s.defaultDB {
			continue
		}
		if len(parts) == 1 {
			if cand.schema == s.defaultSch {
				preferred = append(preferred, cand)
			}
			continue
		}
		preferred = append(preferred, cand)
	}
	if len(preferred) == 1 {
		return preferred[0], nil
	}
	if len(parts) == 1 {
		for _, schema := range s.searchPath {
			for _, cand := range cands {
				if cand.db == s.defaultDB && cand.schema == schema {
					preferred = append(preferred, cand)
				}
			}
		}
		if len(preferred) == 1 {
			return preferred[0], nil
		}
	}
	return tableRef{}, fmt.Errorf("batch: table %q is ambiguous, qualify it with schema or database", name)
}

// flatCatalog registers every unambiguous spelling of a table so the existing
// single-catalog parser/cost model can resolve 1/2/3-part SQL unchanged.
func (s *session) flatCatalog() catalog.Catalog {
	cat := catalog.Catalog{}
	for _, db := range s.databases {
		for _, sc := range db.Schemas {
			for _, tbl := range sc.Tables {
				for _, key := range []string{tbl.Name, sc.Name + "." + tbl.Name, db.Name + "." + sc.Name + "." + tbl.Name} {
					if len(s.byName[strings.ToLower(key)]) != 1 {
						continue
					}
					entry := tbl
					entry.Name = key
					entry.Dialect = db.Dialect
					cat.Tables = append(cat.Tables, entry)
				}
			}
		}
	}
	return cat
}

func (s *session) dbOf(name string) string {
	if ref, ok := s.byName[strings.ToLower(name)]; ok && len(ref) == 1 {
		return ref[0].db
	}
	if ref, ok := s.byQualified[name]; ok {
		return ref.db
	}
	return ""
}

// Analyze runs the batch. A limit violation is an error (fail-closed); a bad
// individual statement is reported in its slot and the batch continues, which is
// what a real session would do.
func Analyze(req Request) (Response, Trace, error) {
	trace := Trace{}
	if err := checkLimits(req); err != nil {
		return Response{}, trace, err
	}
	s := &session{
		databases:  cloneDatabases(req.Databases),
		defaultDB:  req.DefaultDatabase,
		defaultSch: req.DefaultSchema,
		searchPath: req.SearchPath,
	}
	if s.defaultSch == "" {
		s.defaultSch = "public"
	}
	if s.defaultDB == "" && len(s.databases) > 0 {
		s.defaultDB = s.databases[0].Name
	}
	if len(s.searchPath) == 0 {
		s.searchPath = []string{s.defaultSch}
	}
	s.reset()

	resp := Response{Limits: DefaultLimits(), Statements: make([]StatementResult, 0, len(req.Statements))}
	var summaries []PlanSummary
	// Dialect cues come from the whole batch, not only statements seen so far:
	// a schema declared later is still the schema this session runs on.
	var ddl strings.Builder
	for _, stmt := range req.Statements {
		if ddl.Len() >= 4096 {
			break
		}
		if k, err := classify(stmt.SQL); err == nil && k == "ddl" {
			ddl.WriteString(stmt.SQL)
			ddl.WriteByte('\n')
		}
	}

	for i, stmt := range req.Statements {
		kind, err := classify(stmt.SQL)
		result := StatementResult{Index: i, Kind: kind}
		if err == nil {
			result.Effect = classifyEffect(kind, stmt.SQL)
		}
		if err != nil {
			result.Kind, result.Error = "unsupported", err.Error()
			resp.Statements = append(resp.Statements, result)
			continue
		}
		switch kind {
		case "select":
			summary, res, features, elapsed, err := s.planQuery(i, stmt.SQL, ddl.String())
			trace.ParseMS += elapsed.parse
			trace.CostMS += elapsed.cost
			if err != nil {
				result.Error = err.Error()
			} else {
				result.CostBefore, result.CostAfter, result.Bottleneck = res.CostBefore, res.CostAfter, summary.Bottleneck
				result.Features = features
				// The published PlanSummary schema requires at least one table:
				// a constant-only query still gets its StatementResult, but no
				// LLM-facing summary that would violate the contract.
				if len(summary.Tables) > 0 {
					summaries = append(summaries, summary)
				}
			}
		case "ddl":
			affected, err := s.applyDDL(stmt.SQL)
			if err != nil {
				result.Error = err.Error()
			} else {
				result.Affected = affected
				if result.Effect == "destructive" {
					if summary, ok := destructiveSummary(i, kind, stmt.SQL, affected); ok {
						summaries = append(summaries, summary)
					}
				}
			}
		case "utility":
			// PRAGMA/SET/BEGIN/COMMIT/ANALYZE are no-ops. USE still switches the
			// session default so the import flow keeps resolving bare names.
			if strings.EqualFold(firstWord(stmt.SQL), "use") {
				if _, err := s.applyDDL(stmt.SQL); err != nil {
					result.Error = err.Error()
				}
			}
		case "insert", "update", "delete", "merge", "replace", "upsert":
			affected, rowDelta, err := s.applyDML(stmt.SQL)
			if err != nil {
				result.Error = err.Error()
			} else {
				result.Affected = affected
				result.RowDelta = round(rowDelta)
				if summary, ok := dmlSummary(i, kind, stmt.SQL, affected, rowDelta, result.Effect == "destructive"); ok {
					if bkind, bdetail := planner.ClassifyWrite(stmt.SQL, kind, s.flatCatalog()); bkind != "" {
						summary.Bottleneck = bkind
						summary.BottleneckDetail = truncateText(bdetail, 300)
						result.Bottleneck = bkind
					}
					summaries = append(summaries, summary)
				}
			}
		}
		resp.Statements = append(resp.Statements, result)
	}

	resp.DiscoveredDatabases = s.discovered
	resp.TopSummaries, resp.SummaryBytes = packSummaries(summaries)
	for _, summary := range resp.TopSummaries {
		if summary.CrossDatabase {
			resp.CrossDatabaseJoins++
		}
	}
	if req.Commit {
		resp.Committed = true
		resp.Catalog = s.databases
	}
	trace.Statements = len(req.Statements)
	trace.SummaryBytes = resp.SummaryBytes
	return resp, trace, nil
}

// ClassifyScript classifies every statement of an imported script without
// running it. It is the single statement classifier: Kind and effect come from
// the same classify/classifyEffect pair the batch uses, so the importer, the
// confirm gate and the engine cannot disagree. Ignored counts statements the
// DDL-only importer will not mount.
func ClassifyScript(sql string) ScriptSummary {
	summary := ScriptSummary{Statements: make([]ScriptStatement, 0)}
	for i, stmt := range catalog.SplitStatements(sql) {
		kind, err := classify(stmt)
		entry := ScriptStatement{Index: i, Kind: kind}
		if err != nil {
			entry.Kind = "unsupported"
		} else {
			entry.Effect = classifyEffect(kind, stmt)
			entry.Classification = entry.Effect
			if entry.Effect == "destructive" {
				entry.Risk = destructiveRisk(destructiveOp(stmt))
			}
			switch entry.Effect {
			case "read":
				summary.Read++
			case "write":
				summary.Write++
			case "destructive":
				summary.Destructive++
			}
		}
		if entry.Kind != "ddl" {
			summary.Ignored++
		}
		if len(summary.Statements) < MaxScriptStatements {
			summary.Statements = append(summary.Statements, entry)
		}
	}
	fitScriptSummary(&summary)
	return summary
}

// fitScriptSummary drops trailing per-statement rows until the encoded summary
// fits. The counters stay whole-script, so trimming never hides risk.
func fitScriptSummary(summary *ScriptSummary) {
	for len(summary.Statements) > 0 {
		b, _ := json.Marshal(summary)
		if len(b) <= MaxScriptSummaryBytes {
			return
		}
		summary.Statements = summary.Statements[:len(summary.Statements)-1]
	}
}

func checkLimits(req Request) error {
	var bytes int
	for _, stmt := range req.Statements {
		bytes += len(stmt.SQL)
		if bytes > MaxSQLBytes {
			return fmt.Errorf("%w: E_LIMIT_SQL_BYTES (max %d)", ErrLimit, MaxSQLBytes)
		}
	}
	if len(req.Statements) > MaxStatements {
		return fmt.Errorf("%w: E_LIMIT_STATEMENTS (max %d)", ErrLimit, MaxStatements)
	}
	if len(req.Databases) > MaxDatabases {
		return fmt.Errorf("%w: E_LIMIT_DATABASES (max %d)", ErrLimit, MaxDatabases)
	}
	for _, db := range req.Databases {
		if len(db.Schemas) > MaxSchemasPerDB {
			return fmt.Errorf("%w: E_LIMIT_SCHEMAS (max %d per database)", ErrLimit, MaxSchemasPerDB)
		}
		for _, sc := range db.Schemas {
			if len(sc.Tables) > MaxTablesPerSchema {
				return fmt.Errorf("%w: E_LIMIT_TABLES (max %d per schema)", ErrLimit, MaxTablesPerSchema)
			}
		}
	}
	for _, stmt := range req.Statements {
		if depth := selectDepth(stmt.SQL); depth > MaxNestingDepth {
			return fmt.Errorf("%w: E_LIMIT_NESTING (max %d levels)", ErrLimit, MaxNestingDepth)
		}
	}
	return nil
}

func cloneDatabases(in []Database) []Database {
	out := make([]Database, len(in))
	for i, db := range in {
		out[i] = Database{Name: db.Name, Dialect: db.Dialect}
		out[i].Schemas = make([]Schema, len(db.Schemas))
		for j, sc := range db.Schemas {
			out[i].Schemas[j] = Schema{Name: sc.Name}
			out[i].Schemas[j].Tables = make([]catalog.Table, len(sc.Tables))
			for k, tbl := range sc.Tables {
				cp := tbl
				cp.Columns = append([]catalog.Column{}, tbl.Columns...)
				cp.Indexes = append([]catalog.Index{}, tbl.Indexes...)
				cp.Partitions = append([]string{}, tbl.Partitions...)
				out[i].Schemas[j].Tables[k] = cp
			}
		}
	}
	return out
}

type phaseTimes struct{ parse, cost float64 }

type queryCost struct{ CostBefore, CostAfter float64 }

func (s *session) planQuery(index int, sql, ddl string) (PlanSummary, queryCost, []string, phaseTimes, error) {
	var times phaseTimes
	flat := s.flatCatalog()

	result, err := planner.Analyze(sql, flat, planner.Options{
		MaxRelations: MaxJoinsPerBlock,
		MaxDepth:     MaxNestingDepth,
		DDL:          ddl,
	})
	times.parse = result.ParseMS
	times.cost = result.PlanMS
	if err != nil {
		// A name that exists in more than one schema is deliberately absent from
		// the flat catalog; turn the parser's generic miss into the real reason.
		if name, ok := missingTable(err.Error()); ok {
			if cands := s.byName[strings.ToLower(name)]; len(cands) > 1 {
				return PlanSummary{}, queryCost{}, nil, times,
					fmt.Errorf("batch: table %q is ambiguous, qualify it with schema or database", name)
			}
		}
		return PlanSummary{}, queryCost{}, nil, times, err
	}
	// HasRewrite reads the uncapped list so a rewrite feature beyond the cap
	// still triggers the projected run; the capped list stays published.
	rewrite := planner.HasRewrite(result.Features)
	result.Features = capFeatures(result.Features)

	dbs := map[string]bool{}
	for _, name := range result.Tables {
		if db := s.dbOf(name); db != "" {
			dbs[db] = true
		}
	}
	cross := len(dbs) > 1
	factor := 1.0
	attach := false
	if cross {
		factor = math.Pow(CrossDatabasePenalty, float64(len(dbs)-1))
		if s.usesDuckDB(dbs) || s.sessionDialect() == cost.DialectDuckDB {
			factor *= cost.DuckDBAttachPenalty
			attach = true
		}
	}

	root := result.Root
	if factor != 1 {
		scale(&root, factor)
	}
	beforeTotal := result.Total * factor
	afterTotal := beforeTotal
	exportSQL := ""
	var candidates []cost.Candidate
	if rewrite {
		projected, perr := planner.Analyze(sql, flat, planner.Options{
			MaxRelations: MaxJoinsPerBlock,
			MaxDepth:     MaxNestingDepth,
			DDL:          ddl,
			Rewrite:      true,
		})
		times.parse += projected.ParseMS
		times.cost += projected.PlanMS
		if perr == nil {
			// The normal Features/Root stay authoritative for the plan text and
			// the bottleneck; only the projected total moves.
			afterTotal = projected.Total * factor
		}
	} else if result.Projectable {
		started := time.Now()
		projected, perr := cost.ProjectProfile(flat, result.Spec, nil, result.Dialect.Name)
		times.cost += float64(time.Since(started).Nanoseconds()) / 1e6
		if perr == nil {
			afterTotal = projected.After.Total
			if factor != 1 {
				scale(&projected.After.Root, factor)
				afterTotal *= factor
			}
			exportSQL = projected.ExportSQL
			candidates = projected.Candidates
		}
	}

	rows, writes := primaryStats(flat, result.Spec.Table)
	accepted, bestReduction, bestWrite := cost.AcceptedCandidates(candidates)
	filterTable, filterColumn, filterSel, filterIndexed := planner.SelectivePredicate(result.Spec, flat)
	if filterColumn == "" {
		filterColumn = result.Spec.FilterColumn
	}
	if filterTable == "" {
		filterTable = result.Spec.Table
	}
	kind, detail := planner.ClassifyBottleneck(planner.Workload{
		Dialect:            result.Dialect.Name,
		Sql:                sql,
		Features:           result.Features,
		Table:              result.Spec.Table,
		FilterColumn:       filterColumn,
		RowCount:           rows,
		WriteRatePerSec:    writes,
		CandidateCount:     accepted,
		BestReductionPct:   bestReduction,
		BestWritePct:       bestWrite,
		Pages:              root.Pages,
		UsesIndex:          cost.UsesIndexScan(root),
		FilterTable:        filterTable,
		FilterSelectivity:  filterSel,
		HasSelectiveFilter: filterSel > 0,
		FilterIndexed:      filterIndexed,
	})

	summary := PlanSummary{
		Statement: index, Kind: "select",
		Tables:            truncateTables(result.Tables),
		Plan:              planText(root),
		Cost:              round(beforeTotal),
		Rows:              estimatedRows(root.Rows),
		Bottleneck:        kind,
		BottleneckDetail:  detail,
		DetectedDialect:   result.Dialect.Name,
		DialectConfidence: result.Dialect.Confidence,
		DialectCues:       result.Dialect.Cues,
		CrossDatabase:     cross,
	}
	if note := featureNote(result.Features); note != "" {
		summary.Note = note
	}
	summary.BottleneckDetail = truncateText(summary.BottleneckDetail, 300)
	summary.Plan = truncateText(summary.Plan, 512)
	if cross {
		crossNote := fmt.Sprintf("cross-database join (%s) penalised x%.2f per extra database", strings.Join(sortedKeys(dbs), ","), CrossDatabasePenalty)
		if attach {
			crossNote += fmt.Sprintf("; duckdb ATTACH pushdown failure x%.2f", cost.DuckDBAttachPenalty)
		}
		if summary.Note == "" {
			summary.Note = crossNote
		} else {
			summary.Note = crossNote + "; " + summary.Note
		}
	}
	summary.Note = truncateText(summary.Note, 512)
	for _, line := range strings.Split(strings.TrimSpace(exportSQL), "\n") {
		if line = strings.TrimSpace(line); line != "" && len(summary.RecommendedDDL) < 2 {
			summary.RecommendedDDL = append(summary.RecommendedDDL, line)
		}
	}
	return summary, queryCost{CostBefore: round(beforeTotal), CostAfter: round(afterTotal)}, result.Features, times, nil
}

func missingTable(message string) (string, bool) {
	const marker = `table "`
	i := strings.Index(message, marker)
	if i < 0 {
		return "", false
	}
	rest := message[i+len(marker):]
	j := strings.Index(rest, `" is not in the catalog`)
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}

func truncateTables(tables []string) []string {
	if len(tables) > MaxJoinsPerBlock+1 {
		return tables[:MaxJoinsPerBlock+1]
	}
	return tables
}

func truncateText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

// featureNote folds the advanced operator/predicate features into the one field
// the published PlanSummary schema allows extra text in.
func featureNote(features []string) string {
	if len(features) == 0 {
		return ""
	}
	return "features: " + strings.Join(features, ", ")
}

// capFeatures keeps the per-statement result bounded even for a pathological
// query with thousands of predicates: the features are diagnostic, not a plan.
func capFeatures(in []string) []string {
	const maxFeatures = 16
	// Logical-antipattern features decide the verdict, so they must survive the
	// cap even when a 12-table plan emits a dozen projection_pruned entries.
	priority := make([]string, 0, len(in))
	rest := make([]string, 0, len(in))
	for _, feature := range in {
		if isPriorityFeature(feature) {
			priority = append(priority, feature)
		} else {
			rest = append(rest, feature)
		}
	}
	out := append(priority, rest...)
	if len(out) > maxFeatures {
		out = out[:maxFeatures]
	}
	for i, feature := range out {
		out[i] = truncateText(feature, 96)
	}
	return out
}

func isPriorityFeature(feature string) bool {
	switch feature {
	case "correlated_subquery", "correlated_exists", "repeated_subquery_scan", "unguarded_upsert":
		return true
	}
	return strings.HasPrefix(feature, "non_sargable:") || strings.HasPrefix(feature, "redundant_join:")
}

func scale(node *cost.Node, factor float64) {
	node.Cost *= factor
	for i := range node.Children {
		scale(&node.Children[i], factor)
	}
}

func planText(node cost.Node) string {
	if len(node.Children) == 0 {
		return fmt.Sprintf("%s(%s)", node.Op, node.Relation)
	}
	parts := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		parts = append(parts, planText(child))
	}
	text := fmt.Sprintf("%s(%s)", node.Op, strings.Join(parts, ", "))
	if len(text) > 240 {
		text = text[:240] + "…"
	}
	return text
}

// packSummaries keeps the top-k by cost and trims each item until the whole
// payload fits MaxLLMPayloadBytes. Nothing here is allowed to grow unbounded:
// this is the last gate before the model context.
func packSummaries(in []PlanSummary) ([]PlanSummary, int) {
	sort.SliceStable(in, func(i, j int) bool { return in[i].Cost > in[j].Cost })
	if len(in) > TopKSummaries {
		in = in[:TopKSummaries]
	}
	fitted := make([]PlanSummary, 0, len(in))
	total := 0
	for _, summary := range in {
		fit(&summary)
		b, _ := json.Marshal(summary)
		if total+len(b) > MaxLLMPayloadBytes {
			summary.RecommendedDDL = nil
			summary.Note = ""
			b, _ = json.Marshal(summary)
			if total+len(b) > MaxLLMPayloadBytes {
				continue
			}
		}
		total += len(b)
		fitted = append(fitted, summary)
	}
	return fitted, total
}

func fit(summary *PlanSummary) {
	trim := func() int {
		b, _ := json.Marshal(summary)
		return len(b)
	}
	for trim() > MaxSummaryBytes && summary.BottleneckDetail != "" {
		summary.BottleneckDetail = ""
	}
	for trim() > MaxSummaryBytes && len(summary.DialectCues) > 0 {
		summary.DialectCues = summary.DialectCues[:len(summary.DialectCues)-1]
	}
	for trim() > MaxSummaryBytes && summary.Note != "" {
		summary.Note = ""
	}
	for trim() > MaxSummaryBytes && len(summary.RecommendedDDL) > 0 {
		summary.RecommendedDDL = summary.RecommendedDDL[:len(summary.RecommendedDDL)-1]
	}
	for trim() > MaxSummaryBytes && summary.Risk != "" {
		summary.Risk = ""
	}
	for trim() > MaxSummaryBytes && len(summary.Tables) > 1 {
		summary.Tables = summary.Tables[:len(summary.Tables)-1]
	}
	// Halving the plan text, then the last table name, is deterministic and
	// always reaches zero: Statement, Kind and Cost are never touched.
	for trim() > MaxSummaryBytes && summary.Plan != "" {
		summary.Plan = summary.Plan[:len(summary.Plan)/2]
	}
	for trim() > MaxSummaryBytes && len(summary.Tables) > 0 {
		last := len(summary.Tables) - 1
		if summary.Tables[last] == "" {
			summary.Tables = summary.Tables[:last]
			continue
		}
		summary.Tables[last] = summary.Tables[last][:len(summary.Tables[last])/2]
	}
}

func round(v float64) float64 { return math.Round(v*100) / 100 }

func primaryStats(cat catalog.Catalog, name string) (rows, writeRate int) {
	if tbl, ok := cat.Table(name); ok {
		return tbl.Rows, tbl.WriteRatePerSec
	}
	return 0, 0
}

// estimatedRows floors a positive sub-row estimate at 1 so "fewer than one row"
// never renders as "no rows". A genuine zero (empty table, no result) stays 0.
func estimatedRows(rows float64) float64 {
	if rows > 0 && round(rows) < 1 {
		return 1
	}
	return round(rows)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// selectDepth counts parenthesis nesting before parsing. It is a cheap guard
// that rejects a pathological query before the parser allocates; the planner
// enforces the same structural depth on CTEs/derived tables/subqueries.
func selectDepth(sql string) int {
	depth, maxDepth := 0, 0
	lower := strings.ToLower(sql)
	inSingle, inDouble := false, false
	for i := 0; i < len(lower); i++ {
		switch lower[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '(':
			if !inSingle && !inDouble {
				depth++
			}
		case ')':
			if !inSingle && !inDouble && depth > 0 {
				depth--
			}
		}
		if !inSingle && !inDouble && depth > maxDepth {
			maxDepth = depth
		}
	}
	return maxDepth
}

var (
	reCreateTable  = regexp.MustCompile(`(?is)^create\s+(?:temporary\s+|temp\s+)?table\s+(?:if\s+not\s+exists\s+)?(.+?)\s*\(`)
	reDropTable    = regexp.MustCompile(`(?is)^drop\s+table\s+(?:if\s+exists\s+)?(.+?)\s*$`)
	reCreateIndex  = regexp.MustCompile(`(?is)^create\s+(unique\s+)?index\s+(?:if\s+not\s+exists\s+)?(.+?)\s+on\s+(.+?)\s*\(([^)]*)\)`)
	reDropIndex    = regexp.MustCompile(`(?is)^drop\s+index\s+(?:if\s+exists\s+)?(.+?)(?:\s+on\s+(.+?))?\s*$`)
	reCreateSchema = regexp.MustCompile(`(?is)^create\s+schema\s+(?:if\s+not\s+exists\s+)?(.+?)\s*$`)
	reDropSchema   = regexp.MustCompile(`(?is)^drop\s+schema\s+(?:if\s+exists\s+)?(.+?)\s*$`)
	reCreateDB     = regexp.MustCompile(`(?is)^create\s+database\s+(?:if\s+not\s+exists\s+)?([a-z_][a-z0-9_$]*)\s*$`)
	reAttachDB     = regexp.MustCompile(`(?is)^attach\s+(?:database\s+)?'([^']*)'\s+as\s+([a-z_][a-z0-9_$]*)\s*(?:\(([^)]*)\))?\s*$`)
	reAttachType   = regexp.MustCompile(`(?is)\btype\s+([a-z][a-z0-9_]*)\b`)
	reUseDB        = regexp.MustCompile(`(?is)^use\s+([a-z_][a-z0-9_$]*)\s*$`)
	reTruncate     = regexp.MustCompile(`(?is)^truncate\s+(?:table\s+)?(.+?)\s*$`)
	reAlterColumn  = regexp.MustCompile(`(?is)^alter\s+table\s+(.+?)\s+add\s+(?:column\s+)?(.+?)\s*$`)
	reDropColumn   = regexp.MustCompile(`(?is)^alter\s+table\s+(.+?)\s+drop\s+(?:column\s+)?([a-z_][a-z0-9_$]*)\s*$`)
	reCreateView   = regexp.MustCompile(`(?is)^create\s+(?:or\s+replace\s+)?(?:temporary\s+|temp\s+)?(?:materialized\s+)?view\s+(?:if\s+not\s+exists\s+)?([^\s(]+)`)
	reDropView     = regexp.MustCompile(`(?is)^drop\s+(?:materialized\s+)?view\s+(?:if\s+exists\s+)?(.+?)\s*$`)
	reRefreshView  = regexp.MustCompile(`(?is)^refresh\s+materialized\s+view\s+(?:concurrently\s+)?(.+?)\s*$`)
	reInsertRows   = regexp.MustCompile(`(?is)\bvalues\b(.*)$`)
	reWhere        = regexp.MustCompile(`(?i)\bwhere\b`)
	reWhereColumn  = regexp.MustCompile(`(?is)\bwhere\s+\(*\s*([a-z_][a-z0-9_$]*(?:\s*\.\s*[a-z_][a-z0-9_$]*)?)`)
)

func classify(sql string) (string, error) {
	keyword := strings.ToLower(firstWord(sql))
	switch keyword {
	case "select", "with":
		return "select", nil
	case "create", "drop", "alter", "truncate", "attach":
		return "ddl", nil
	case "insert", "update", "delete", "merge", "replace", "upsert":
		return keyword, nil
	case "pragma", "set", "begin", "commit", "rollback", "analyze", "use",
		"comment", "grant", "revoke", "vacuum", "refresh", "explain":
		// Session/utility statements: simulated away, never summarised.
		// EXPLAIN is deliberately a utility here: the batch does not execute the
		// inner statement, and Compute Plan strips the prefix itself.
		return "utility", nil
	default:
		return "", fmt.Errorf("batch: unsupported statement %q", keyword)
	}
}

// ClassifyStatement is the read-only classifier rpc.computePlan uses to decide
// whether a statement can be costed as a SELECT or must be simulated.
func ClassifyStatement(sql string) (kind, effect string, err error) {
	kind, err = classify(sql)
	if err != nil {
		return "", "", err
	}
	return kind, classifyEffect(kind, sql), nil
}

// firstWord skips leading -- and /* */ comments so a commented statement is
// still classified as the statement that follows.
func firstWord(sql string) string {
	trimmed := stripLeadingComments(sql)
	for i, r := range trimmed {
		if unicode.IsSpace(r) || r == '(' {
			return trimmed[:i]
		}
	}
	return trimmed
}

// stripLeadingComments removes any number of leading -- or /* */ comments.
func stripLeadingComments(sql string) string {
	trimmed := strings.TrimSpace(sql)
loop:
	for len(trimmed) > 0 {
		switch {
		case strings.HasPrefix(trimmed, "--"):
			i := strings.IndexByte(trimmed, '\n')
			if i < 0 {
				return ""
			}
			trimmed = strings.TrimSpace(trimmed[i+1:])
		case strings.HasPrefix(trimmed, "/*"):
			i := strings.Index(trimmed[2:], "*/")
			if i < 0 {
				return ""
			}
			trimmed = strings.TrimSpace(trimmed[i+4:])
		default:
			break loop
		}
	}
	return trimmed
}

// classifyEffect labels a statement statically. It never executes anything: the
// batch is a simulation on the ephemeral catalog either way.
func classifyEffect(kind, sql string) string {
	switch kind {
	case "select":
		return "read"
	case "insert", "merge", "replace", "upsert":
		return "write"
	case "update", "delete":
		if reWhere.MatchString(sql) {
			return "write"
		}
		return "destructive"
	case "ddl":
		if isDestructiveDDL(sql) {
			return "destructive"
		}
		return "write"
	}
	return ""
}

func isDestructiveDDL(sql string) bool {
	lower := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(stripLeadingComments(sql), ";")))
	switch {
	case strings.HasPrefix(lower, "drop "), strings.HasPrefix(lower, "truncate"):
		return true
	case strings.HasPrefix(lower, "alter ") && reDropColumn.MatchString(lower):
		return true
	}
	return false
}

// destructiveOp names the operation without leaking identifiers or raw SQL.
func destructiveOp(sql string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";"))))
	if len(fields) == 0 {
		return "destructive"
	}
	switch fields[0] {
	case "drop":
		if len(fields) > 1 {
			return "DROP " + strings.ToUpper(fields[1])
		}
		return "DROP"
	case "truncate":
		return "TRUNCATE"
	case "delete":
		return "DELETE (no WHERE)"
	case "update":
		return "UPDATE (no WHERE)"
	case "alter":
		return "ALTER TABLE ... DROP COLUMN"
	}
	return strings.ToUpper(fields[0])
}

func destructiveRisk(op string) string {
	switch op {
	case "DROP TABLE":
		return "destructive: full table lock + downstream dependency breakage"
	case "DROP SCHEMA":
		return "destructive: schema and every contained object are removed"
	case "DROP INDEX":
		return "destructive: index removal can force later sequential scans"
	case "TRUNCATE":
		return "destructive: full table lock + irreversible row deletion"
	case "DELETE (no WHERE)", "UPDATE (no WHERE)":
		return "destructive: full table lock + every row affected"
	case "ALTER TABLE ... DROP COLUMN":
		return "destructive: downstream dependency breakage + table rewrite"
	}
	return "destructive: irreversible catalog change"
}

// destructiveSummary gives the model the risk without a cost plan, keeping the
// published PlanSummary shape (at least one table, a non-empty plan).
func destructiveSummary(index int, kind, sql string, affected []string) (PlanSummary, bool) {
	tables := affectedTargets(affected)
	if len(tables) == 0 {
		return PlanSummary{}, false
	}
	op := destructiveOp(sql)
	return PlanSummary{
		Statement: index,
		Kind:      kind,
		Tables:    tables,
		Plan:      op + " (simulated on the ephemeral catalog)",
		Cost:      0,
		Rows:      0,
		Risk:      destructiveRisk(op),
	}, true
}

// dmlSummary gives every DML statement the same compact shape the model reads.
// A write carries its row-delta estimate; a destructive DML also names the risk,
// exactly as destructiveSummary does for DDL.
func dmlSummary(index int, kind, sql string, affected []string, rowDelta float64, destructive bool) (PlanSummary, bool) {
	tables := affectedTargets(affected)
	if len(tables) == 0 {
		return PlanSummary{}, false
	}
	summary := PlanSummary{
		Statement: index,
		Kind:      kind,
		Tables:    tables,
		Cost:      0,
		Rows:      0,
		RowDelta:  round(rowDelta),
	}
	if destructive {
		op := destructiveOp(sql)
		summary.Plan = op + " (simulated on the ephemeral catalog)"
		summary.Risk = destructiveRisk(op)
	} else {
		summary.Plan = strings.ToUpper(kind) + " (simulated on the ephemeral catalog)"
	}
	return summary, true
}

func affectedTargets(affected []string) []string {
	out := make([]string, 0, len(affected))
	seen := map[string]bool{}
	for _, entry := range affected {
		if i := strings.Index(entry, " on "); i >= 0 {
			entry = entry[i+4:]
		}
		fields := strings.Fields(entry)
		if len(fields) > 1 {
			entry = fields[len(fields)-1]
		}
		entry = strings.TrimSpace(entry)
		if entry == "" || seen[entry] {
			continue
		}
		seen[entry] = true
		out = append(out, entry)
	}
	if len(out) > MaxJoinsPerBlock+1 {
		out = out[:MaxJoinsPerBlock+1]
	}
	return out
}

func (s *session) usesDuckDB(dbs map[string]bool) bool {
	for _, db := range s.databases {
		if dbs[db.Name] && db.Dialect == cost.DialectDuckDB {
			return true
		}
	}
	return false
}

func (s *session) applyDDL(sql string) ([]string, error) {
	trimmed := strings.TrimSpace(strings.TrimSuffix(stripLeadingComments(sql), ";"))
	if m := reAttachDB.FindStringSubmatch(trimmed); m != nil {
		// The URI is redacted before it can be stored anywhere: userinfo and
		// credential query params never leave the parser boundary.
		uri, err := redactURI(m[1])
		if err != nil {
			return nil, err
		}
		name := norm(m[2])
		dialect := "duckdb"
		if m[3] != "" {
			if t := reAttachType.FindStringSubmatch(m[3]); t != nil {
				dialect = normalizeDialect(t[1])
			}
		}
		s.declareDatabase(name, dialect, "main")
		label := "database " + name
		if uri != "" {
			label += " (" + uri + ")"
		}
		return []string{label}, nil
	}
	if m := reUseDB.FindStringSubmatch(trimmed); m != nil {
		name := norm(m[1])
		if s.databaseIndex(name) < 0 {
			if s.isDiscovered(name) {
				return nil, fmt.Errorf("batch: database %q is declared but not mounted", name)
			}
			return nil, fmt.Errorf("batch: database %q is not in the session catalog", name)
		}
		s.defaultDB = name
		return []string{"database " + name}, nil
	}
	if m := reCreateDB.FindStringSubmatch(trimmed); m != nil {
		name := norm(m[1])
		s.declareDatabase(name, s.sessionDialect(), s.defaultSch)
		return []string{"database " + name}, nil
	}
	if m := reCreateView.FindStringSubmatch(trimmed); m != nil {
		name := norm(m[1])
		parsed, err := catalog.Parse("sql", "", []byte(trimmed))
		if err != nil {
			return nil, err
		}
		if len(parsed.Tables) == 0 {
			return nil, fmt.Errorf("batch: CREATE VIEW %s parsed no columns", name)
		}
		tbl := parsed.Tables[0]
		parts := splitName(name)
		if len(parts) > 0 {
			tbl.Name = parts[len(parts)-1]
		}
		db, sc, err := s.tableTarget(parts)
		if err != nil {
			return nil, err
		}
		if err := s.putTable(db, sc, tbl); err != nil {
			return nil, err
		}
		s.reset()
		return []string{"view " + s.databases[db].Name + "." + s.databases[db].Schemas[sc].Name + "." + tbl.Name}, nil
	}
	if m := reDropView.FindStringSubmatch(trimmed); m != nil {
		var labels []string
		for _, part := range strings.Split(m[1], ",") {
			ref, err := s.resolve(strings.TrimSpace(part))
			if err != nil {
				continue // a missing view is ignored, never an import failure
			}
			s.removeTable(ref)
			labels = append(labels, "view "+ref.qualified)
		}
		s.reset()
		if len(labels) == 0 {
			return nil, nil
		}
		return labels, nil
	}
	if m := reRefreshView.FindStringSubmatch(trimmed); m != nil {
		return []string{"view " + strings.TrimSpace(m[1])}, nil
	}
	if m := reCreateTable.FindStringSubmatch(trimmed); m != nil {
		name := strings.TrimSpace(m[1])
		if _, err := s.resolve(name); err == nil {
			return []string{"table " + name}, nil // IF NOT EXISTS semantics; safe to re-create
		} else if !strings.Contains(err.Error(), "is not in the session catalog") {
			return nil, err
		}
		parsed, err := catalog.Parse("sql", "", []byte(trimmed))
		if err != nil {
			return nil, err
		}
		if len(parsed.Tables) == 0 {
			return nil, fmt.Errorf("batch: CREATE TABLE %s parsed no columns", name)
		}
		tbl := parsed.Tables[0]
		parts := splitName(name)
		if len(parts) > 0 {
			tbl.Name = parts[len(parts)-1]
		}
		db, sc, err := s.tableTarget(parts)
		if err != nil {
			return nil, err
		}
		if len(s.databases[db].Schemas[sc].Tables) >= MaxTablesPerSchema {
			return nil, fmt.Errorf("%w: E_LIMIT_TABLES (max %d per schema)", ErrLimit, MaxTablesPerSchema)
		}
		s.databases[db].Schemas[sc].Tables = append(s.databases[db].Schemas[sc].Tables, tbl)
		s.reset()
		return []string{"table " + s.databases[db].Name + "." + s.databases[db].Schemas[sc].Name + "." + tbl.Name}, nil
	}
	if m := reDropTable.FindStringSubmatch(trimmed); m != nil {
		ref, err := s.resolve(m[1])
		if err != nil {
			return nil, err
		}
		s.removeTable(ref)
		s.reset()
		return []string{"table " + ref.qualified}, nil
	}
	if m := reCreateIndex.FindStringSubmatch(trimmed); m != nil {
		ref, err := s.resolve(m[3])
		if err != nil {
			return nil, err
		}
		idx := catalog.Index{Name: strings.TrimSpace(m[2]), Unique: strings.TrimSpace(m[1]) != ""}
		for _, col := range strings.Split(m[4], ",") {
			if name := norm(strings.Fields(strings.TrimSpace(col))[0]); name != "" {
				idx.Columns = append(idx.Columns, name)
			}
		}
		if len(idx.Columns) == 0 {
			return nil, fmt.Errorf("batch: CREATE INDEX %s has no columns", idx.Name)
		}
		s.setTable(ref, ref.table.EnsureIndex(idx))
		s.reset()
		return []string{"index " + idx.Name + " on " + ref.qualified}, nil
	}
	if m := reDropIndex.FindStringSubmatch(trimmed); m != nil {
		name := norm(m[1])
		target := ""
		if strings.TrimSpace(m[2]) != "" {
			ref, err := s.resolve(m[2])
			if err != nil {
				return nil, err
			}
			target = ref.qualified
			s.setTable(ref, dropIndex(ref.table, name))
		} else {
			for _, db := range s.databases {
				for _, sc := range db.Schemas {
					for _, tbl := range sc.Tables {
						for _, idx := range tbl.Indexes {
							if idx.Name == name {
								ref := tableRef{db: db.Name, schema: sc.Name, table: tbl}
								s.setTable(ref, dropIndex(tbl, name))
								target = ref.qualified
							}
						}
					}
				}
			}
		}
		s.reset()
		if target != "" {
			return []string{"index " + name + " on " + target}, nil
		}
		return []string{"index " + name}, nil
	}
	if m := reCreateSchema.FindStringSubmatch(trimmed); m != nil {
		parts := splitName(m[1])
		db, err := s.schemaTarget(parts)
		if err != nil {
			return nil, err
		}
		if len(s.databases[db].Schemas) >= MaxSchemasPerDB {
			return nil, fmt.Errorf("%w: E_LIMIT_SCHEMAS (max %d per database)", ErrLimit, MaxSchemasPerDB)
		}
		s.databases[db].Schemas = append(s.databases[db].Schemas, Schema{Name: parts[len(parts)-1]})
		s.reset()
		return []string{"schema " + s.databases[db].Name + "." + parts[len(parts)-1]}, nil
	}
	if m := reDropSchema.FindStringSubmatch(trimmed); m != nil {
		parts := splitName(m[1])
		name := parts[len(parts)-1]
		for i, db := range s.databases {
			if len(parts) > 1 && db.Name != parts[len(parts)-2] {
				continue
			}
			for j, sc := range db.Schemas {
				if sc.Name == name {
					s.databases[i].Schemas = append(s.databases[i].Schemas[:j], s.databases[i].Schemas[j+1:]...)
					s.reset()
					return []string{"schema " + db.Name + "." + name}, nil
				}
			}
		}
		return nil, fmt.Errorf("batch: schema %q is not in the session catalog", name)
	}
	if m := reTruncate.FindStringSubmatch(trimmed); m != nil {
		ref, err := s.resolve(m[1])
		if err != nil {
			return nil, err
		}
		tbl := ref.table
		tbl.Rows = 0
		s.setTable(ref, tbl)
		s.reset()
		return []string{"table " + ref.qualified}, nil
	}
	if m := reDropColumn.FindStringSubmatch(trimmed); m != nil {
		ref, err := s.resolve(m[1])
		if err != nil {
			return nil, err
		}
		col := norm(m[2])
		s.setTable(ref, dropColumn(ref.table, col))
		s.reset()
		return []string{"column " + ref.qualified + "." + col}, nil
	}
	if m := reAlterColumn.FindStringSubmatch(trimmed); m != nil {
		ref, err := s.resolve(m[1])
		if err != nil {
			return nil, err
		}
		words := strings.Fields(strings.TrimSpace(m[2]))
		if len(words) == 0 {
			return nil, fmt.Errorf("batch: ALTER TABLE %s ADD COLUMN needs a name", m[1])
		}
		col := catalog.Column{Name: norm(words[0]), Distinct: catalog.DefaultRows / 10}
		tbl := ref.table
		tbl.Columns = append(append([]catalog.Column{}, tbl.Columns...), col)
		s.setTable(ref, tbl)
		s.reset()
		return []string{"column " + ref.qualified + "." + col.Name}, nil
	}
	return nil, fmt.Errorf("batch: unsupported DDL %q", firstWord(sql))
}

func dropIndex(tbl catalog.Table, name string) catalog.Table {
	out := tbl
	out.Indexes = make([]catalog.Index, 0, len(tbl.Indexes))
	for _, idx := range tbl.Indexes {
		if idx.Name != name {
			out.Indexes = append(out.Indexes, idx)
		}
	}
	return out
}

func dropColumn(tbl catalog.Table, name string) catalog.Table {
	out := tbl
	out.Columns = make([]catalog.Column, 0, len(tbl.Columns))
	for _, col := range tbl.Columns {
		if col.Name != name {
			out.Columns = append(out.Columns, col)
		}
	}
	out.Indexes = make([]catalog.Index, 0, len(tbl.Indexes))
	for _, idx := range tbl.Indexes {
		if len(idx.Columns) == 0 || idx.Columns[0] != name {
			out.Indexes = append(out.Indexes, idx)
		}
	}
	return out
}

// redactURI narrows an ATTACH target to a form that is safe to store and echo:
// the userinfo of a scheme URI (`user:secret@`) and every credential-looking
// query parameter are dropped. Anything else (host, port, path, non-secret
// params) is kept verbatim.
func redactURI(raw string) (string, error) {
	if len(raw) > MaxAttachURIBytes {
		return "", fmt.Errorf("%w: E_LIMIT_ATTACH_URI (max %d)", ErrAttachURI, MaxAttachURIBytes)
	}
	out := raw
	if i := strings.Index(out, "://"); i >= 0 {
		rest := out[i+3:]
		end := strings.IndexAny(rest, "/?#")
		authority, tail := rest, ""
		if end >= 0 {
			authority, tail = rest[:end], rest[end:]
		}
		// The last '@' delimits the userinfo (an '@' inside a password is
		// percent-encoded, so this cannot split the host).
		if at := strings.LastIndex(authority, "@"); at >= 0 {
			out = out[:i+3] + authority[at+1:] + tail
		}
	}
	if q := strings.Index(out, "?"); q >= 0 {
		head, query := out[:q], out[q+1:]
		fragment := ""
		if h := strings.Index(query, "#"); h >= 0 {
			query, fragment = query[:h], query[h:]
		}
		kept := make([]string, 0, 4)
		for _, pair := range strings.Split(query, "&") {
			if pair == "" {
				continue
			}
			key := pair
			if eq := strings.IndexByte(pair, '='); eq >= 0 {
				key = pair[:eq]
			}
			if isCredentialKey(key) {
				continue
			}
			kept = append(kept, pair)
		}
		out = head
		if len(kept) > 0 {
			out += "?" + strings.Join(kept, "&")
		}
		out += fragment
	}
	return out, nil
}

// isCredentialKey is the deny-by-default list of query keys that may carry a
// secret. It is applied case-insensitively and exactly, so a harmless `key`
// variant cannot slip through a prefix check.
func isCredentialKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "password", "passwd", "pwd", "token", "key", "secret",
		"access_key", "secret_key", "credential", "sig", "signature":
		return true
	}
	return false
}

// normalizeDialect maps an ATTACH TYPE option to a known profile. ATTACH is a
// DuckDB feature, so an unrecognised type stays duckdb instead of guessing.
func normalizeDialect(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "postgres", "postgresql":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite":
		return "sqlite"
	case "clickhouse":
		return "clickhouse"
	case "bigquery":
		return "bigquery"
	case "snowflake":
		return "snowflake"
	case "duckdb":
		return "duckdb"
	}
	return "duckdb"
}

func (s *session) databaseIndex(name string) int {
	for i, db := range s.databases {
		if db.Name == name {
			return i
		}
	}
	return -1
}

func (s *session) isDiscovered(name string) bool {
	name = truncateText(name, 128)
	for _, db := range s.discovered {
		if db.Name == name {
			return true
		}
	}
	return false
}

// declareDatabase mounts a database while there is room. Beyond the 256-database
// limit it is reported, never mounted: extra declarations must not fail the
// whole import.
func (s *session) declareDatabase(name, dialect, seedSchema string) bool {
	if s.databaseIndex(name) >= 0 {
		return true
	}
	if len(s.databases) >= MaxDatabases {
		if !s.isDiscovered(name) {
			s.discovered = append(s.discovered, DiscoveredDatabase{Name: truncateText(name, 128), Dialect: dialect})
		}
		return false
	}
	s.databases = append(s.databases, Database{Name: name, Dialect: dialect, Schemas: []Schema{{Name: seedSchema}}})
	s.reset()
	return true
}

func (s *session) sessionDialect() string {
	if i := s.databaseIndex(s.defaultDB); i >= 0 {
		if s.databases[i].Dialect != "" {
			return s.databases[i].Dialect
		}
	}
	for _, db := range s.databases {
		if db.Dialect != "" {
			return db.Dialect
		}
	}
	return "postgres"
}

// tableTarget resolves where a CREATE TABLE goes: an unqualified name uses the
// session default schema, unlike CREATE SCHEMA whose single part is the schema.
func (s *session) tableTarget(parts []string) (int, int, error) {
	switch len(parts) {
	case 1:
		db, schema := s.defaultDB, s.defaultSch
		return s.locate(db, schema)
	case 2:
		return s.locate(s.defaultDB, parts[0])
	case 3:
		return s.locate(parts[0], parts[1])
	default:
		return 0, 0, fmt.Errorf("batch: invalid table name %q", strings.Join(parts, "."))
	}
}

// schemaTarget resolves only the database of a CREATE SCHEMA; the schema itself
// is the new object, so requiring it to exist would reject every CREATE SCHEMA.
func (s *session) schemaTarget(parts []string) (int, error) {
	db := s.defaultDB
	switch len(parts) {
	case 1:
	case 2:
		db = parts[0]
	default:
		return 0, fmt.Errorf("batch: invalid schema name %q", strings.Join(parts, "."))
	}
	if idx := s.databaseIndex(db); idx >= 0 {
		return idx, nil
	}
	return 0, fmt.Errorf("batch: database %q is not in the session catalog", db)
}

func (s *session) locate(db, schema string) (int, int, error) {
	dbIdx := s.databaseIndex(db)
	if dbIdx < 0 {
		return 0, 0, fmt.Errorf("batch: database %q is not in the session catalog", db)
	}
	for j, entry := range s.databases[dbIdx].Schemas {
		if entry.Name == schema {
			return dbIdx, j, nil
		}
	}
	return 0, 0, fmt.Errorf("batch: schema %q is not in database %q", schema, db)
}

// putTable replaces a same-named table/view or appends it, enforcing the
// per-schema cap before growth.
func (s *session) putTable(db, sc int, tbl catalog.Table) error {
	tables := s.databases[db].Schemas[sc].Tables
	for i := range tables {
		if tables[i].Name == tbl.Name {
			tables[i] = tbl
			return nil
		}
	}
	if len(tables) >= MaxTablesPerSchema {
		return fmt.Errorf("%w: E_LIMIT_TABLES (max %d per schema)", ErrLimit, MaxTablesPerSchema)
	}
	s.databases[db].Schemas[sc].Tables = append(tables, tbl)
	return nil
}

func (s *session) setTable(ref tableRef, tbl catalog.Table) {
	for i := range s.databases {
		if s.databases[i].Name != ref.db {
			continue
		}
		for j := range s.databases[i].Schemas {
			if s.databases[i].Schemas[j].Name != ref.schema {
				continue
			}
			for k := range s.databases[i].Schemas[j].Tables {
				if s.databases[i].Schemas[j].Tables[k].Name == tbl.Name {
					s.databases[i].Schemas[j].Tables[k] = tbl
					return
				}
			}
		}
	}
}

func (s *session) removeTable(ref tableRef) {
	for i := range s.databases {
		if s.databases[i].Name != ref.db {
			continue
		}
		for j := range s.databases[i].Schemas {
			if s.databases[i].Schemas[j].Name != ref.schema {
				continue
			}
			kept := s.databases[i].Schemas[j].Tables[:0]
			for _, tbl := range s.databases[i].Schemas[j].Tables {
				if tbl.Name != ref.table.Name {
					kept = append(kept, tbl)
				}
			}
			s.databases[i].Schemas[j].Tables = kept
		}
	}
}

func (s *session) applyDML(sql string) ([]string, float64, error) {
	trimmed := strings.TrimSpace(strings.TrimSuffix(stripLeadingComments(sql), ";"))
	kind := firstWord(trimmed)
	target, ok := dmlTarget(trimmed)
	if !ok {
		return nil, 0, fmt.Errorf("batch: %s needs a target table", kind)
	}
	ref, err := s.resolve(target)
	if err != nil {
		return nil, 0, err
	}
	tbl := ref.table
	var delta float64
	switch strings.ToLower(kind) {
	case "insert", "replace", "upsert":
		if m := reInsertRows.FindStringSubmatch(trimmed); m != nil {
			n := countTuples(m[1])
			delta = float64(n)
			tbl.Rows += n
		} else {
			// INSERT ... SELECT: the source estimate is not available without
			// planning it, so the target's current size is the conservative
			// full-source stand-in.
			delta = float64(tbl.Rows)
		}
	case "update", "delete":
		if reWhere.MatchString(trimmed) {
			delta = estimateFilteredRows(tbl, firstWhereColumn(trimmed))
		} else {
			delta = float64(tbl.Rows)
		}
	case "merge":
		// A MERGE can touch every target row, so its row count is the
		// conservative full-scan estimate.
		delta = float64(tbl.Rows)
	}
	s.setTable(ref, tbl)
	s.reset()
	return []string{"table " + ref.qualified}, delta, nil
}

// estimateFilteredRows uses the first filtered column's distinct count as the
// selectivity input: rows/distinct, floored at one row. Any missing or unusable
// statistic falls back to a third of the table, the same default the planner
// uses for an unknown predicate.
func estimateFilteredRows(tbl catalog.Table, column string) float64 {
	rows := float64(tbl.Rows)
	if rows <= 0 {
		return 0
	}
	for _, col := range tbl.Columns {
		if !strings.EqualFold(col.Name, column) {
			continue
		}
		if col.Distinct > 0 {
			if est := rows / float64(col.Distinct); est >= 1 {
				return est
			}
			return 1
		}
		break
	}
	if est := rows / 3; est >= 1 {
		return est
	}
	return 1
}

// firstWhereColumn is the first identifier after WHERE, reduced to its column
// part. A function call or other expression yields a name that matches no
// column, which the estimator treats as "no usable stat".
// shortcut: the first textual WHERE wins, so a predicate inside a SET subquery
// can be read instead; upgrade to the lowered AST if this must be exact.
func firstWhereColumn(sql string) string {
	m := reWhereColumn.FindStringSubmatch(sql)
	if m == nil {
		return ""
	}
	name := strings.TrimSpace(m[1])
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = strings.TrimSpace(name[i+1:])
	}
	return name
}

// dmlTarget finds the manipulated table in INSERT/UPDATE/DELETE/MERGE/REPLACE/
// UPSERT, including INSERT OR REPLACE and ... ON CONFLICT tails.
func dmlTarget(sql string) (string, bool) {
	fields := strings.Fields(sql)
	if len(fields) == 0 {
		return "", false
	}
	lower := make([]string, len(fields))
	for i := range fields {
		lower[i] = strings.ToLower(fields[i])
	}
	after := func(keyword string) (string, bool) {
		for i := 0; i+1 < len(fields); i++ {
			if lower[i] == keyword {
				return strings.TrimSuffix(fields[i+1], "("), true
			}
		}
		return "", false
	}
	switch lower[0] {
	case "update":
		i := 1
		if i < len(fields) && lower[i] == "only" {
			i++
		}
		if i < len(fields) {
			return strings.TrimSuffix(fields[i], "("), true
		}
	case "insert", "replace", "upsert", "merge":
		return after("into")
	case "delete":
		return after("from")
	}
	return "", false
}

// countTuples counts the top-level `(...)` groups after VALUES. A function call
// inside a value would overcount; that is acceptable for a row-growth estimate.
func countTuples(values string) int {
	depth, tuples := 0, 0
	for _, r := range values {
		switch r {
		case '(':
			if depth == 0 {
				tuples++
			}
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
	}
	return tuples
}
