package planner

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

// renderRewriteOptions returns the two advisory drafts the UI shows under
// RECOMMENDATIONS: a SAFE change and an ADVANCED draft. The SQL stays in the
// local plan result; PlanSummary never carries it.
func renderRewriteOptions(
	sql string,
	stmt *sqlparse.SelectStmt,
	features []string,
	prunable map[string]bool,
	cat catalog.Catalog,
	dialect string,
	spec cost.PlanSpec,
) []cost.RewriteOption {
	switch {
	case featureHasPrefix(features, "non_sargable:"):
		return nonSargableRewriteOptions(sql, features, spec, dialect)
	case featureEquals(features, "correlated_subquery") || featureEquals(features, "correlated_exists"):
		if opts := correlatedRewriteOptions(sql, stmt); len(opts) > 0 {
			return opts
		}
		return inRewriteOptions(sql, stmt)
	case len(redundantRefs(features)) > 0:
		return redundantJoinRewriteOptions(sql, features, prunable)
	case featureEquals(features, "repeated_subquery_scan"):
		return repeatedRewriteOptions(sql, stmt)
	case featureEquals(features, "subquery:in"):
		return inRewriteOptions(sql, stmt)
	}
	return nil
}

func correlatedRewriteOptions(sql string, stmt *sqlparse.SelectStmt) []cost.RewriteOption {
	safeSQL := decorrelateScalar(sql, stmt)
	if safeSQL == "" {
		return nil
	}
	safe := cost.RewriteOption{
		Kind:  "safe",
		Title: "Pre-aggregate the correlated subquery",
		SQL:   safeSQL,
		Note:  "The grouped LEFT JOIN keeps one row per outer key; review the join key on a copy before running.",
	}
	advancedSQL := materializeDerived(safeSQL)
	advanced := cost.RewriteOption{
		Kind:  "advanced",
		Title: "Materialize the pre-aggregate",
		Note:  "Use AS MATERIALIZED when the same aggregate feeds several references; PostgreSQL 12+.",
	}
	if advancedSQL != "" {
		advanced.SQL = advancedSQL
	} else {
		advanced.Note = "Wrap the pre-aggregate in a MATERIALIZED CTE if several references share it."
	}
	return []cost.RewriteOption{safe, advanced}
}

func inRewriteOptions(sql string, stmt *sqlparse.SelectStmt) []cost.RewriteOption {
	safeSQL := semiJoinIN(sql, stmt)
	if safeSQL == "" {
		return nil
	}
	return []cost.RewriteOption{
		{
			Kind:  "safe",
			Title: "Rewrite IN as a DISTINCT semi-join",
			SQL:   safeSQL,
			Note:  "DISTINCT preserves set semantics for a non-null outer key. NOT IN has different NULL semantics, so it is left unchanged.",
		},
		{
			Kind:  "advanced",
			Title: "Use EXISTS when the outer key is NOT NULL",
			Note:  "EXISTS is semantically equivalent to IN for a non-null outer column and lets the engine use HashSemiJoin.",
		},
	}
}

func redundantJoinRewriteOptions(sql string, features []string, prunable map[string]bool) []cost.RewriteOption {
	refs := redundantRefs(features)
	if len(refs) == 0 {
		return nil
	}
	all := map[string]bool{}
	for _, ref := range refs {
		all[ref] = true
	}
	safeSQL := "-- SAFE: keep the join(s). Verify PK/UNIQUE on the joined key and FK on the source before pruning.\n" +
		strings.TrimSpace(sql)
	safe := cost.RewriteOption{
		Kind:  "safe",
		Title: "Keep the join and validate constraints",
		SQL:   safeSQL,
		Note: "No cardinality change. Verify PK/UNIQUE on the joined key and FK on the source before pruning; " +
			"unused: " + strings.Join(refs, ", ") + ".",
	}
	advancedSQL := pruneJoins(sql, all)
	verified := true
	for _, ref := range refs {
		if !prunable[ref] {
			verified = false
			break
		}
	}
	advanced := cost.RewriteOption{
		Kind:  "advanced",
		Title: "Prune the unused joins (draft)",
		SQL:   advancedSQL,
		Note:  "Draft only: verify PK/UNIQUE on the joined key and a FK on the source key. A transitive pass-through chain may need its ON predicates rewritten.",
	}
	if verified {
		advanced.Note = "Constraint metadata proves every unused join is safe to drop; review the rewritten tree before running."
	}
	if advancedSQL == "" {
		advanced.Note = "No join could be removed mechanically; simplify the pass-through chain manually after verifying its keys."
	}
	return []cost.RewriteOption{safe, advanced}
}

func repeatedRewriteOptions(sql string, stmt *sqlparse.SelectStmt) []cost.RewriteOption {
	safeSQL := materializeCTEs(sql, stmt)
	if safeSQL == "" {
		return nil
	}
	return []cost.RewriteOption{
		{
			Kind:  "safe",
			Title: "Materialize the shared CTE once",
			SQL:   safeSQL,
			Note:  "AS MATERIALIZED keeps the same rows and stops the outer query and the aggregate subquery from rescanning it.",
		},
		{
			Kind:  "advanced",
			Title: "Precompute the scalar aggregate in a CTE",
			Note:  "If the aggregate is reused, add a one-row CTE and CROSS JOIN it instead of evaluating the scalar subquery twice.",
		},
	}
}

func nonSargableRewriteOptions(sql string, features []string, spec cost.PlanSpec, dialect string) []cost.RewriteOption {
	fn := firstNonSargableFunction(features)
	col := firstNonSargableColumn(features)
	if col == "" {
		col = spec.FilterColumn
	}
	table := spec.Table
	if table == "" || col == "" || fn == "" {
		return nil
	}
	idx := "idx_" + sanitizeIdent(shortName(table)) + "_" + sanitizeIdent(fn) + "_" + sanitizeIdent(col)
	expr := strings.ToUpper(fn) + "(" + col + ")"
	safe := cost.RewriteOption{
		Kind:  "safe",
		Title: "Add an expression index",
		SQL:   fmt.Sprintf("CREATE INDEX %s ON %s ((%s));", idx, table, expr),
		Note:  "No query semantic change. Verify " + strings.ToUpper(fn) + " is immutable in " + displayDialect(dialect) + ".",
	}
	advanced := cost.RewriteOption{
		Kind:  "advanced",
		Title: "Rewrite the predicate to a sargable range",
		Note:  "Only apply this when the stored values and the literal use the same normalization.",
	}
	if strings.EqualFold(fn, "year") {
		re := regexp.MustCompile(`(?is)year\s*\(\s*` + regexp.QuoteMeta(col) + `\s*\)\s*=\s*(\d{4})`)
		if m := re.FindStringSubmatch(sql); m != nil {
			year, _ := strconv.Atoi(m[1])
			advanced.SQL = fmt.Sprintf("%s >= '%04d-01-01' AND %s < '%04d-01-01'", col, year, col, year+1)
			advanced.Note = "The range is equivalent for a DATE/TIMESTAMP column and keeps a B-tree seek."
		}
	} else if strings.EqualFold(fn, "lower") {
		advanced.SQL = col + " = <normalized value>"
		advanced.Note = "Use only if the column is stored lowercase or the app normalizes writes; otherwise keep the expression index."
	}
	return []cost.RewriteOption{safe, advanced}
}

// RewriteWriteOptions returns the safe guard and an optional audit draft for an
// unguarded ON CONFLICT DO UPDATE. It never runs the statement.
func RewriteWriteOptions(sql, dialect string) []cost.RewriteOption {
	safeSQL := RewriteWriteSQL(sql)
	if safeSQL == "" {
		return nil
	}
	opts := []cost.RewriteOption{{
		Kind:  "safe",
		Title: "Guard the upsert against no-op updates",
		SQL:   safeSQL,
		Note:  "The WHERE ... IS DISTINCT FROM EXCLUDED... guard skips rows whose value did not change; final rows are the same.",
	}}
	advanced := cost.RewriteOption{
		Kind:  "advanced",
		Title: "Return or audit the changed rows",
		Note:  "Use an audit CTE or MERGE when you need the affected row identities.",
	}
	if d := NormalizeDialect(dialect); d == cost.DialectPostgres || d == cost.DialectSQLite {
		advanced.SQL = appendReturning(safeSQL)
		advanced.Note = "RETURNING is supported by " + displayDialect(d) + "; review the audit columns before using it."
	}
	return append(opts, advanced)
}

func appendReturning(sql string) string {
	trimmed := strings.TrimSpace(sql)
	if strings.HasSuffix(trimmed, ";") {
		return strings.TrimSuffix(trimmed, ";") + " RETURNING *;"
	}
	return trimmed + " RETURNING *"
}

func displayDialect(dialect string) string {
	switch NormalizeDialect(dialect) {
	case cost.DialectPostgres:
		return "PostgreSQL"
	case cost.DialectMySQL:
		return "MySQL"
	case cost.DialectSQLite:
		return "SQLite"
	case cost.DialectTSQL:
		return "T-SQL"
	case cost.DialectDuckDB:
		return "DuckDB"
	}
	return "the target engine"
}

// materializeDerived lifts the first pre-aggregated LEFT JOIN into a
// MATERIALIZED CTE. It returns "" for a shape it cannot splice safely.
func materializeDerived(sql string) string {
	loc := regexp.MustCompile(`(?is)\bleft\s+join\s*\(`).FindStringIndex(sql)
	if loc == nil {
		return ""
	}
	open := loc[0] + strings.Index(sql[loc[0]:loc[1]], "(")
	close := matchingParen(sql, open)
	if close < 0 {
		return ""
	}
	restStart := close + 1
	aliasRe := regexp.MustCompile(`(?is)^\s*(?:as\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	m := aliasRe.FindStringSubmatchIndex(sql[restStart:])
	if m == nil {
		return ""
	}
	alias := sql[restStart+m[2] : restStart+m[3]]
	inner := sql[open+1 : close]
	body := sql[:loc[0]] + "LEFT JOIN " + alias + sql[restStart+m[1]:]
	selectAt := topLevelKeywordOffset(body, "select")
	if selectAt < 0 {
		return ""
	}
	if topLevelKeywordOffset(body, "with") >= 0 && topLevelKeywordOffset(body, "with") < selectAt {
		return ""
	}
	return strings.TrimSpace(body[:selectAt] + "WITH " + alias + " AS MATERIALIZED (" + inner + ")\n" + body[selectAt:])
}
