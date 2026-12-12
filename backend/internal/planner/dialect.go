// Package planner: deterministic SQL dialect detection and bottleneck
// classification. Detection reads SQL text, DDL, and declared column types
// only; it never guesses from a model, so the same input always reports the
// same dialect and cues.
package planner

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

// DialectInfo is what PlanSummary carries: the winning profile, how much of the
// matched evidence agreed with it, and the cues that decided.
type DialectInfo struct {
	Name       string   `json:"dialect"`
	Confidence float64  `json:"confidence"`
	Cues       []string `json:"cues"`
}

// Bottleneck kinds the classifier reports. Uppercase because they cross the
// Wasm boundary as labels, not prose.
const (
	BottleneckMissingIndex         = "MISSING_INDEX"
	BottleneckFullScanOptimal      = "FULL_SCAN_OPTIMAL"
	BottleneckWriteAmplification   = "WRITE_AMPLIFICATION_REJECT"
	BottleneckNonSargable          = "NON_SARGABLE_PREDICATE"
	BottleneckCorrelatedSubquery   = "CORRELATED_SUBQUERY"
	BottleneckRedundantJoin        = "REDUNDANT_JOIN"
	BottleneckRepeatedSubqueryScan = "REPEATED_SUBQUERY_SCAN"
	BottleneckUnguardedUpsert      = "UNGUARDED_UPSERT"
	BottleneckNone                 = "NONE"
)

// HasRewrite reports whether the planner emitted a feature the rewrite (second)
// analysis can remove. rpc and batch re-run Analyze with Rewrite=true only then,
// so a query with no rewrite opportunity pays for one analysis.
func HasRewrite(features []string) bool {
	for _, f := range features {
		switch f {
		case "correlated_subquery", "correlated_exists", "repeated_subquery_scan", "subquery:in":
			return true
		}
		if strings.HasPrefix(f, "redundant_join:") {
			return true
		}
	}
	return false
}

type cue struct {
	pattern string
	label   string
	weight  float64
}

var bracketIdent = regexp.MustCompile(`\[[A-Za-z_][A-Za-z0-9_ ]*\]`)
var topN = regexp.MustCompile(`\btop\s+\d+\b`)
var cteAsSelect = regexp.MustCompile(`(?s)\bcreate\s+(?:or\s+replace\s+)?table\b[^;]*\bas\s+(?:with|select)\b`)
var yearPredicate = regexp.MustCompile(`(?i)\byear\s*\(\s*\[?([a-z_][a-z0-9_]*)\]?\s*\)`)

// dialectCues is the evidence table. Each cue is a substring plus a weight, so
// a schema with several PostgreSQL markers outvotes a single borrowed token.
var dialectCues = map[string][]cue{
	cost.DialectPostgres: {
		{"bigserial", "BIGSERIAL", 2.5},
		{"serial", "SERIAL", 1.2},
		{"timestamptz", "TIMESTAMPTZ", 2.5},
		{"jsonb", "JSONB", 2.5},
		{"uuid", "UUID", 1.5},
		{"bytea", "BYTEA", 2},
		{"->>", "->> JSON", 1.5},
		{"@>", "@> JSONB", 1.5},
		{"distinct on", "DISTINCT ON", 1.5},
		{"concurrently", "CONCURRENTLY", 1.5},
		{"using gin", "USING GIN", 2},
		{"using gist", "USING GIST", 2},
		{"using brin", "USING BRIN", 2},
		{"include (", "INCLUDE", 1.5},
		{"::", ":: cast", 1.2},
		{"ilike", "ILIKE", 1.5},
		{"explain (analyze", "EXPLAIN (ANALYZE", 2},
	},
	cost.DialectMySQL: {
		{"`", "backtick identifiers", 2},
		{"auto_increment", "AUTO_INCREMENT", 2.5},
		{"engine=innodb", "ENGINE=InnoDB", 2.5},
		{"default charset", "DEFAULT CHARSET", 2},
		{"collate", "COLLATE", 0.8},
		{"enum(", "ENUM", 1.5},
		{" key (", "KEY (inline)", 1},
		{" index (", "INDEX (inline)", 1},
		{"unsigned", "UNSIGNED", 1.5},
		{"tinyint(1)", "TINYINT(1)", 2},
		{"datetime", "DATETIME", 1},
		{"use index", "USE INDEX", 1.5},
		{"force index", "FORCE INDEX", 1.5},
		{"fulltext", "FULLTEXT", 1.5},
	},
	cost.DialectDuckDB: {
		{"hugeint", "HUGEINT", 2.5},
		{"struct(", "STRUCT", 1.5},
		{"map(", "MAP", 1.2},
		{"list(", "LIST", 1.2},
		{"group by all", "GROUP BY ALL", 2},
		{"order by all", "ORDER BY ALL", 1.5},
		{"exclude (", "EXCLUDE", 1.5},
		{"qualify ", "QUALIFY", 2},
		{"columns(", "COLUMNS(...)", 1.8},
		{"copy ", "COPY", 1.2},
		{".parquet", "PARQUET", 2},
		{"read_parquet", "read_parquet", 2.5},
		{"create or replace table", "CREATE OR REPLACE TABLE", 2},
	},
	cost.DialectSQLite: {
		{"integer primary key autoincrement", "INTEGER PRIMARY KEY AUTOINCREMENT", 3},
		{"without rowid", "WITHOUT ROWID", 2.5},
		{"pragma ", "PRAGMA", 2},
		{" strict", "STRICT table", 1.5},
		{" blob", "BLOB affinity", 1},
		{" real", "REAL affinity", 0.8},
	},
	cost.DialectTSQL: {
		{"identity(1,1)", "IDENTITY(1,1)", 3},
		{"identity (1,1)", "IDENTITY(1,1)", 3},
		{"nvarchar", "NVARCHAR", 2.5},
		{"datetime2", "DATETIME2", 2.5},
		{"uniqueidentifier", "UNIQUEIDENTIFIER", 2.5},
		{" bit", "BIT", 1},
		{" top ", "TOP", 1.5},
		{"nolock", "NOLOCK", 1.5},
		{"clustered", "CLUSTERED", 1.2},
		{"nonclustered", "NONCLUSTERED", 1.2},
	},
}

// DetectDialect scores every profile over SQL + DDL text. An explicit override
// wins outright, which is what the UI selector sends.
func DetectDialect(sql, ddl, override string) DialectInfo {
	if d := NormalizeDialect(override); d != "" && d != "auto" {
		return DialectInfo{Name: d, Confidence: 1, Cues: []string{"explicit override: " + d}}
	}
	text := strings.ToLower(sql + "\n" + ddl)
	scores := map[string]float64{}
	cues := map[string][]string{}
	for dialect, list := range dialectCues {
		for _, c := range list {
			if strings.Contains(text, c.pattern) {
				scores[dialect] += c.weight
				cues[dialect] = append(cues[dialect], c.label)
			}
		}
	}
	if bracketIdent.MatchString(sql + ddl) {
		scores[cost.DialectTSQL] += 1
		cues[cost.DialectTSQL] = append(cues[cost.DialectTSQL], "bracket identifiers")
	}
	if topN.MatchString(text) {
		scores[cost.DialectTSQL] += 1
		cues[cost.DialectTSQL] = append(cues[cost.DialectTSQL], "TOP N")
	}
	if cteAsSelect.MatchString(text) {
		scores[cost.DialectDuckDB] += 1.5
		cues[cost.DialectDuckDB] = append(cues[cost.DialectDuckDB], "CREATE TABLE AS SELECT")
	}
	return bestDialect(scores, cues)
}

// TypeText feeds declared column types into the same cue table, so a preset
// whose DDL is already JSON (no SQL text) still detects from `jsonb`,
// `nvarchar`, or `hugeint`.
func TypeText(cat catalog.Catalog, tables []string) string {
	wanted := map[string]bool{}
	for _, name := range tables {
		wanted[name] = true
	}
	var parts []string
	seen := map[string]bool{}
	for _, tbl := range cat.Tables {
		if len(wanted) > 0 && !wanted[tbl.Name] && !wanted[shortName(tbl.Name)] {
			continue
		}
		// The flat catalog registers every spelling of a table; count its
		// column types once so cues are not duplicated.
		key := shortName(tbl.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		for _, col := range tbl.Columns {
			if col.Type != "" {
				parts = append(parts, strings.ToLower(col.Type))
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

func shortName(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

func bestDialect(scores map[string]float64, cues map[string][]string) DialectInfo {
	best := ""
	total := 0.0
	for dialect, score := range scores {
		total += score
		if score > scores[best] || (score == scores[best] && dialect < best) {
			best = dialect
		}
	}
	if best == "" || scores[best] == 0 {
		return DialectInfo{Name: cost.DialectPostgres, Confidence: 0, Cues: []string{"default: no dialect cue"}}
	}
	confidence := 1.0
	if total > 0 {
		confidence = round2(scores[best] / total)
	}
	list := cues[best]
	if len(list) > 5 {
		list = list[:5]
	}
	return DialectInfo{Name: best, Confidence: confidence, Cues: list}
}

// NormalizeDialect maps the labels a UI or ATTACH option may send onto the cost
// profiles. Empty and "auto" return "" so detection runs.
func NormalizeDialect(name string) string {
	return cost.Normalize(name)
}

// Declared exposes a catalog/session dialect as an override with the cue that
// explains where it came from.
func Declared(name string) (DialectInfo, bool) {
	d := NormalizeDialect(name)
	if d == "" {
		return DialectInfo{}, false
	}
	return DialectInfo{Name: d, Confidence: 1, Cues: []string{"declared: " + d}}, true
}

// Workload is everything the classifier needs; the caller owns the cost run.
type Workload struct {
	Dialect          string
	Sql              string
	Features         []string
	Table            string
	FilterColumn     string
	RowCount         int
	WriteRatePerSec  int
	CandidateCount   int
	BestReductionPct float64
	BestWritePct     float64
	Pages            float64
	// UsesIndex reports that the current plan already probes an index; a
	// no-candidate outcome is then "leave it alone", not "scan is optimal".
	UsesIndex bool
	// FilterTable/FilterSelectivity describe the most selective sargable
	// predicate. On a columnar engine a selective point/tenant lookup must not
	// be reported as FULL_SCAN_OPTIMAL just because B-tree candidates are not
	// proposed; it still deserves zone-map/sorted-projection advice.
	FilterTable        string
	FilterSelectivity  float64
	HasSelectiveFilter bool
	FilterIndexed      bool
}

// ClassifyBottleneck maps a scored workload onto the published outcomes. It is
// deliberately a pure function of numbers and features. Antipattern features win
// over the "already optimal" fallbacks so a rewrite is never reported as NONE.
func ClassifyBottleneck(w Workload) (string, string) {
	if featureEquals(w.Features, "unguarded_upsert") {
		return BottleneckUnguardedUpsert, unguardedUpsertDetail(w)
	}
	if featureHasPrefix(w.Features, "non_sargable:") {
		return BottleneckNonSargable, nonSargableDetail(w)
	}
	if featureEquals(w.Features, "correlated_subquery") || featureEquals(w.Features, "correlated_exists") {
		return BottleneckCorrelatedSubquery, correlatedSubqueryDetail()
	}
	if refs := redundantRefs(w.Features); len(refs) > 0 {
		return BottleneckRedundantJoin, redundantJoinDetail(refs)
	}
	if featureEquals(w.Features, "repeated_subquery_scan") {
		return BottleneckRepeatedSubqueryScan, repeatedSubqueryScanDetail()
	}
	if featureEquals(w.Features, "subquery:in") {
		// An uncorrelated IN still deserves the decorrelation advice: it is a
		// semi-join, not an access-path question. Checked before the "optimal"
		// fallbacks so it can never be reported as NONE.
		return BottleneckCorrelatedSubquery, correlatedSubqueryDetail()
	}
	writeHeavy := w.WriteRatePerSec >= 500
	if writeHeavy && (w.CandidateCount == 0 || w.BestReductionPct < 20) {
		return BottleneckWriteAmplification, writeAmplificationDetail(w)
	}
	if cost.ProfileFor(w.Dialect).Columnar {
		// DuckDB never proposes a B-tree index, but a selective point/tenant
		// lookup is still not "optimal": sorted/zone-map projection can prune
		// row groups. Only an unfiltered aggregation is genuinely scan-optimal.
		if w.HasSelectiveFilter {
			return BottleneckMissingIndex, columnarSelectiveDetail(w)
		}
		// A join may use an index on one dimension, but the fact scan still
		// dominates an unfiltered aggregate; do not let UsesIndex hide it.
		return BottleneckFullScanOptimal, fullScanDetail(w)
	}
	if w.CandidateCount > 0 && w.BestReductionPct > 0 {
		return BottleneckMissingIndex, missingIndexDetail(w)
	}
	if w.UsesIndex {
		return BottleneckNone, "the current access path already probes an index; no further candidate beats it"
	}
	if w.CandidateCount == 0 && w.RowCount > 0 {
		return BottleneckFullScanOptimal, fullScanDetail(w)
	}
	return BottleneckNone, "the current access path is already the cheapest path scored"
}

func featureEquals(features []string, want string) bool {
	for _, f := range features {
		if f == want {
			return true
		}
	}
	return false
}

func redundantRefs(features []string) []string {
	var out []string
	for _, f := range features {
		if !strings.HasPrefix(f, "redundant_join:") {
			continue
		}
		if ref := strings.TrimPrefix(f, "redundant_join:"); ref != "" {
			out = append(out, ref)
		}
	}
	return out
}

func correlatedSubqueryDetail() string {
	return "the scalar/IN subquery re-probes the inner relation once per outer row; " +
		"decorrelate it into a pre-aggregated LEFT JOIN or HashSemiJoin"
}

func redundantJoinDetail(refs []string) string {
	return "join(s) " + strings.Join(refs, ", ") +
		" are joined but never referenced outside their ON clause; prune them from the FROM clause"
}

func repeatedSubqueryScanDetail() string {
	return "a relation is scanned by both the outer query and a scalar/aggregate subquery; " +
		"materialise it once and reuse the aggregate"
}

func unguardedUpsertDetail(w Workload) string {
	prefix := ""
	if w.Table != "" {
		prefix = w.Table + ": "
	}
	return prefix + "ON CONFLICT DO UPDATE rewrites unchanged rows; " +
		"add WHERE ... IS DISTINCT FROM EXCLUDED... to skip no-op updates"
}

func featureHasPrefix(features []string, prefix string) bool {
	for _, f := range features {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

func nonSargableDetail(w Workload) string {
	col := firstNonSargableColumn(w.Features)
	if col == "" {
		col = w.FilterColumn
	}
	fn := firstNonSargableFunction(w.Features)
	if strings.EqualFold(fn, "year") && yearPredicate.MatchString(w.Sql) && col != "" {
		return "a function wraps " + col + ", so no B-tree seek can start at the range; rewrite to " +
			col + " >= '2026-01-01' AND " + col + " < '2027-01-01' and keep a filtered index on " + col +
			", or add an expression index on YEAR(" + col + ")"
	}
	if fn != "" && col != "" {
		return "a function wraps " + col + ", blocking an index seek; rewrite the predicate against the bare column, " +
			"or add an expression index on " + strings.ToUpper(fn) + "(" + col + ")"
	}
	return "a function or cast wraps " + col + ", blocking an index seek; rewrite the predicate against the bare column"
}

func firstNonSargableFunction(features []string) string {
	for _, f := range features {
		if !strings.HasPrefix(f, "non_sargable:") {
			continue
		}
		rest := strings.TrimPrefix(f, "non_sargable:")
		if i := strings.Index(rest, "("); i > 0 {
			return rest[:i]
		}
	}
	return ""
}

func firstNonSargableColumn(features []string) string {
	for _, f := range features {
		if !strings.HasPrefix(f, "non_sargable:") {
			continue
		}
		rest := strings.TrimPrefix(f, "non_sargable:")
		rest = strings.TrimSuffix(rest, "[indexed]")
		if i := strings.Index(rest, "("); i >= 0 {
			rest = strings.TrimPrefix(rest[i+1:], "(")
			rest = strings.TrimSuffix(rest, ")")
		}
		if rest != "" {
			return rest
		}
	}
	return ""
}

func writeAmplificationDetail(w Workload) string {
	table := w.Table
	if table == "" {
		table = "the table"
	}
	col := w.FilterColumn
	if col == "" {
		col = "the predicate column"
	}
	read := "no measurable read gain"
	if w.BestReductionPct > 0 {
		read = ftoa(w.BestReductionPct) + "% read gain"
	}
	write := "a new maintenance path"
	if w.BestWritePct > 0 {
		write = "+" + ftoa(w.BestWritePct) + "% write maintenance"
	}
	return table + " takes " + itoa(w.WriteRatePerSec) + " row changes/s; a secondary index on " + col +
		" would add " + write + " for " + read + ", so it is rejected"
}

func fullScanDetail(w Workload) string {
	table := w.Table
	if table == "" {
		table = "the relation"
	}
	if cost.ProfileFor(w.Dialect).Columnar {
		return "DuckDB reads " + table + " as columnar row groups (" + ftoa(w.Pages) +
			" pages) and prunes with zone maps; an ART index would add ingestion and memory without beating the scan"
	}
	return "a sequential scan of " + itoa(w.RowCount) + " rows (" + ftoa(w.Pages) +
		" pages) is cheaper than every candidate index at this selectivity"
}

// selectivePredicateCutoff matches the index ranker's scanCutoff: above it a
// scan is the cheaper path, so it is not a missing-index finding.
const selectivePredicateCutoff = 0.15

// minSelectiveTableRows keeps a small dimension filter (dim_date.year = 2026)
// from being mistaken for a selective lookup on the fact scan. The federated
// fact tables are all in the millions.
const minSelectiveTableRows = 1_000_000

// SelectivePredicate returns the most selective sargable predicate, the table
// and column it filters, and whether that column already leads an index. It is
// shared by the batch and single-plan callers so both classify the same SQL.
func SelectivePredicate(spec cost.PlanSpec, cat catalog.Catalog) (table, column string, selectivity float64, indexed bool) {
	best := selectivePredicateCutoff
	for _, pred := range spec.Predicates {
		switch pred.Sargability {
		case cost.SargableEQ, cost.SargableIn, cost.SargableRange:
		default:
			continue
		}
		if pred.Table == "" || pred.Column == "" || pred.Selectivity <= 0 {
			continue
		}
		if tbl, ok := cat.Table(pred.Table); ok && tbl.Rows < minSelectiveTableRows {
			continue
		}
		if pred.Selectivity < best {
			best = pred.Selectivity
			table, column = pred.Table, pred.Column
		}
	}
	if table == "" {
		// A what-if PlanSpec or a simulated write may carry only the flat
		// filter fields. When resolved predicates exist, their combined
		// FilterColumn/Selectivity must not be re-read: two 33% conjuncts are
		// not a selective lookup.
		if len(spec.Predicates) > 0 {
			return "", "", 0, false
		}
		if spec.Table == "" || spec.FilterColumn == "" || spec.Selectivity <= 0 || spec.Selectivity > selectivePredicateCutoff {
			return "", "", 0, false
		}
		if tbl, ok := cat.Table(spec.Table); ok && tbl.Rows < minSelectiveTableRows {
			return "", "", 0, false
		}
		table, column, best = spec.Table, spec.FilterColumn, spec.Selectivity
	}
	if tbl, ok := cat.Table(table); ok {
		if col, ok := tbl.Column(column); ok && col.Indexed {
			indexed = true
		}
		for _, idx := range tbl.Indexes {
			if len(idx.Columns) > 0 && strings.EqualFold(idx.Columns[0], column) {
				indexed = true
				break
			}
		}
	}
	return table, column, best, indexed
}

func columnarSelectiveDetail(w Workload) string {
	table := w.FilterTable
	if table == "" {
		table = w.Table
	}
	if table == "" {
		table = "the relation"
	}
	col := w.FilterColumn
	if col == "" {
		col = "the predicate column"
	}
	if w.FilterIndexed {
		return table + "." + col + " is indexed, but DuckDB still reads every row group for this predicate; " +
			"sort the table by " + col + " to enable zone-map pruning, or project only the needed columns"
	}
	return "the selective predicate on " + table + "." + col + " scans every row group; " +
		"add a sorted/zone-map key on " + col + ", or project only the needed columns"
}

func missingIndexDetail(w Workload) string {
	col := w.FilterColumn
	if col == "" {
		col = "the predicate column"
	}
	base := "the predicate on " + col + " has no supporting index"
	switch NormalizeDialect(w.Dialect) {
	case cost.DialectMySQL:
		return base + "; an InnoDB secondary index implicitly carries the primary key, so each match pays one clustered lookup instead of a full scan"
	case cost.DialectSQLite:
		return base + "; a covering B-tree index removes the TABLE rowid lookup entirely"
	case cost.DialectTSQL:
		return base + "; a nonclustered seek plus a key/RID lookup is replaced by an INCLUDE covering seek"
	case cost.DialectPostgres:
		return base + "; the heap fetch avoids a sequential pass, and INCLUDE keeps it index-only with a visibility-map check"
	}
	return base
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func itoa(v int) string { return strconv.Itoa(v) }

func ftoa(v float64) string {
	return strconv.FormatFloat(round2(v), 'f', -1, 64)
}

// --- write-side classification -------------------------------------------

// ClassifyWrite reports the write-side antipattern a DML statement carries, or
// ("", "") when no rule matches. Sharing it between rpc and batch keeps a
// simulated plan and a batch summary from disagreeing about the same SQL.
func ClassifyWrite(sql, kind string, cat catalog.Catalog) (string, string) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "insert", "upsert":
		loc := reDoUpdate.FindStringIndex(sql)
		if loc != nil && reOnConflict.MatchString(sql) &&
			!reIsDistinctFrom.MatchString(sql[loc[0]:]) {
			target := writeTarget(sql)
			detail := "ON CONFLICT DO UPDATE"
			if target != "" {
				detail += " on " + target
			}
			return BottleneckUnguardedUpsert, detail +
				" rewrites unchanged rows; add WHERE ... IS DISTINCT FROM EXCLUDED... to skip no-op updates"
		}
	case "update", "delete":
		loc := reInSubquery.FindStringIndex(sql)
		if loc == nil {
			return "", ""
		}
		m := reSubFrom.FindStringSubmatch(sql[loc[1]:])
		if m == nil {
			return "", ""
		}
		inner := strings.Trim(strings.TrimSpace(m[1]), "\"'`[]")
		if inner == "" {
			return "", ""
		}
		tbl, ok := lookupWriteTable(cat, inner)
		if !ok || !tableIndexed(tbl) {
			return BottleneckMissingIndex, "the inner subquery scans " + inner +
				" without a supporting index; the write's inner access path is the problem: " +
				"index the join column or decorrelate it into a HashSemiJoin"
		}
		return BottleneckCorrelatedSubquery, "the inner subquery on " + inner +
			" is re-probed once per written row; the inner access path is the problem: " +
			"decorrelate it into a HashSemiJoin so " + inner + " is read once"
	}
	return "", ""
}

var (
	reOnConflict     = regexp.MustCompile(`(?is)\bon\s+conflict\b`)
	reDoUpdate       = regexp.MustCompile(`(?is)\bdo\s+update\b`)
	reIsDistinctFrom = regexp.MustCompile(`(?is)\bis\s+distinct\s+from\b`)
	reInsertInto     = regexp.MustCompile(`(?is)\binto\s+([^\s(;]+)`)
	reInSubquery     = regexp.MustCompile(`(?is)\bin\s*\(\s*select\b`)
	reSubFrom        = regexp.MustCompile(`(?is)\bfrom\s+([^\s(),;]+)`)
)

func writeTarget(sql string) string {
	if m := reInsertInto.FindStringSubmatch(sql); m != nil {
		return strings.Trim(strings.TrimSpace(m[1]), "\"'`[]")
	}
	return ""
}

// lookupWriteTable mirrors the resolver's leniency: an exact name first, then
// the same short name, so a schema-qualified target still finds its statistics.
func lookupWriteTable(cat catalog.Catalog, name string) (catalog.Table, bool) {
	if tbl, ok := cat.Table(name); ok {
		return tbl, true
	}
	short := shortName(name)
	for _, tbl := range cat.Tables {
		if shortName(tbl.Name) == short {
			return tbl, true
		}
	}
	return catalog.Table{}, false
}

func tableIndexed(tbl catalog.Table) bool {
	if len(tbl.Indexes) > 0 {
		return true
	}
	for _, col := range tbl.Columns {
		if col.Indexed {
			return true
		}
	}
	return false
}
