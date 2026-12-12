package rpc

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/planner"
)

var (
	whereClause = regexp.MustCompile(`(?is)\bwhere\b`)
	whereColumn = regexp.MustCompile(`(?is)\bwhere\s+([a-z_][a-z0-9_$.]*)`)
)

// stripExplainPrefix returns the statement after EXPLAIN and its options. It
// accepts `EXPLAIN SELECT`, `EXPLAIN ANALYZE SELECT` and
// `EXPLAIN (ANALYZE, BUFFERS) SELECT`.
func stripExplainPrefix(sql string) (string, bool) {
	s := strings.TrimSpace(sql)
	fields := strings.Fields(s)
	if len(fields) == 0 || !strings.EqualFold(fields[0], "explain") {
		return sql, false
	}
	rest := strings.TrimSpace(s[len(fields[0]):])
	for {
		if strings.HasPrefix(rest, "(") {
			if end := matchingParen(rest); end > 0 {
				rest = strings.TrimSpace(rest[end+1:])
				continue
			}
		}
		word := firstToken(rest)
		switch strings.ToLower(word) {
		case "analyze", "analyse", "verbose":
			rest = strings.TrimSpace(rest[len(word):])
			continue
		}
		break
	}
	if rest == "" {
		return sql, false
	}
	return rest, true
}

func firstToken(s string) string {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '(' {
			return s[:i]
		}
	}
	return s
}

// matchingParen returns the index of the ')' matching the '(' at 0, or -1.
func matchingParen(s string) int {
	depth, quote := 0, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// simulateNonSelect returns a cost.Result for a statement the SELECT planner
// cannot lower. Nothing is executed: Before and After are the same simulated
// plan and Candidates/ExportSQL stay empty.
func simulateNonSelect(sql, kind, effect string, cat catalog.Catalog, dialectOverride string) *cost.Result {
	name := statementTarget(sql, kind)
	tbl, found := lookupTable(cat, name)

	dml := kind == "update" || kind == "delete" || kind == "insert" ||
		kind == "merge" || kind == "replace" || kind == "upsert"

	op := "DDL"
	if dml {
		switch kind {
		case "update":
			op = "Update"
		case "delete":
			op = "Delete"
		case "merge":
			op = "Merge"
		default:
			op = "Insert"
		}
	}

	tableRows := float64(catalog.DefaultRows)
	if found {
		tableRows = float64(tbl.Rows)
	}
	rows, pages, total := 0.0, 0.0, 0.0
	if dml {
		pages = tablePages(tbl, found)
		if whereClause.MatchString(sql) {
			rows = tableRows / 3
		} else {
			rows = tableRows
		}
		total = pages + rows*cost.CPUPerRow
	}

	relation := name
	if relation == "" {
		relation = strings.ToUpper(kind)
	}
	root := cost.Node{Op: op, Relation: relation, Rows: rows, Pages: pages, Cost: total}
	if dml {
		root.Children = []cost.Node{{
			Op: "SeqScan", Relation: relation, Rows: rows, Pages: pages, Cost: total, Table: relation,
		}}
	}
	plan := cost.Plan{Root: root, Total: total}

	spec := cost.PlanSpec{Table: name}
	if dml {
		spec.Selectivity = 1
		if tableRows > 0 {
			spec.Selectivity = rows / tableRows
		}
		spec.FilterColumn = whereFilterColumn(sql)
	}

	result := &cost.Result{
		Before:   plan,
		After:    plan,
		Spec:     spec,
		PlanTree: &cost.PlanTreeResult{Baseline: root, Projected: root},
	}
	result.DetectedDialect, result.DialectConfidence, result.DialectCues = simulatedDialect(sql, cat, name, dialectOverride)
	if found {
		result.WriteRatePerSec = tbl.WriteRatePerSec
	}
	if bkind, bdetail := planner.ClassifyWrite(sql, kind, cat); bkind != "" {
		result.BottleneckKind, result.BottleneckDetail = bkind, bdetail
	} else {
		result.BottleneckKind, result.BottleneckDetail = simulatedBottleneck(sql, kind, effect, tbl, found, op, relation)
	}
	result.RewriteSQL = planner.RewriteWriteSQL(sql)
	result.RewriteOptions = planner.RewriteWriteOptions(sql, result.DetectedDialect)
	return result
}

// simulatedBottleneck classifies the write a simulated statement would perform
// from the catalog stats the module already holds. Nothing runs either way.
func simulatedBottleneck(sql, kind, effect string, tbl catalog.Table, found bool, op, relation string) (string, string) {
	if !found {
		return planner.BottleneckNone, simulatedDetail(kind, op, relation, effect)
	}
	switch kind {
	case "update", "delete":
		if !whereClause.MatchString(sql) {
			if tbl.Rows >= 1_000_000 || tbl.WriteRatePerSec >= 500 {
				return planner.BottleneckWriteAmplification, fmt.Sprintf(
					"simulated %s on %s rewrites every row (no WHERE clause); nothing executed", op, relation)
			}
			return planner.BottleneckNone, simulatedDetail(kind, op, relation, effect)
		}
		if col := whereFilterColumn(sql); col != "" && !hasIndexOn(tbl, col) {
			return planner.BottleneckMissingIndex, fmt.Sprintf(
				"simulated %s on %s filters on unindexed column %s; the write scans the whole table and nothing executed",
				op, relation, col)
		}
		return planner.BottleneckNone, simulatedDetail(kind, op, relation, effect)
	case "ddl":
		if isAlterDrop(sql) {
			return planner.BottleneckWriteAmplification, fmt.Sprintf(
				"simulated DDL on %s rewrites the table to drop a column and takes a full-table lock; destructive statement; nothing executed",
				relation)
		}
	}
	return planner.BottleneckNone, simulatedDetail(kind, op, relation, effect)
}

// hasIndexOn reports whether col leads any index or carries the indexed flag.
func hasIndexOn(tbl catalog.Table, col string) bool {
	if c, ok := tbl.Column(col); ok && c.Indexed {
		return true
	}
	for _, idx := range tbl.Indexes {
		if len(idx.Columns) > 0 && idx.Columns[0] == col {
			return true
		}
	}
	return false
}

// isAlterDrop reports an ALTER that rewrites the table to drop an object.
func isAlterDrop(sql string) bool {
	fields := strings.Fields(strings.ToLower(sql))
	if len(fields) == 0 || fields[0] != "alter" {
		return false
	}
	for _, f := range fields[1:] {
		if strings.TrimRight(f, "(,;") == "drop" {
			return true
		}
	}
	return false
}

func simulatedDialect(sql string, cat catalog.Catalog, name, override string) (string, float64, []string) {
	ddl := ""
	if name != "" {
		ddl = planner.TypeText(cat, []string{name})
	}
	info := planner.DetectDialect(sql, ddl, override)
	return info.Name, info.Confidence, info.Cues
}

func simulatedDetail(kind, op, relation, effect string) string {
	if op == "DDL" {
		return fmt.Sprintf("simulated DDL on %s; nothing executed", relation)
	}
	detail := fmt.Sprintf("simulated %s on %s; nothing executed", op, relation)
	if effect == "destructive" {
		detail += " (destructive statement)"
	}
	return detail
}

func tablePages(tbl catalog.Table, found bool) float64 {
	if found {
		return tbl.Pages()
	}
	return math.Max(math.Ceil(float64(catalog.DefaultRows)*32/8192), 1)
}

func whereFilterColumn(sql string) string {
	if m := whereColumn.FindStringSubmatch(sql); m != nil {
		return lastPart(cleanIdent(m[1]))
	}
	return ""
}

func lookupTable(cat catalog.Catalog, name string) (catalog.Table, bool) {
	if name == "" {
		return catalog.Table{}, false
	}
	if tbl, ok := cat.Table(name); ok {
		return tbl, true
	}
	short := lastPart(name)
	if tbl, ok := cat.Table(short); ok {
		return tbl, true
	}
	for _, tbl := range cat.Tables {
		if lastPart(tbl.Name) == short {
			return tbl, true
		}
	}
	return catalog.Table{}, false
}

// statementTarget extracts the table/view a DML or DDL statement touches.
func statementTarget(sql, kind string) string {
	fields := strings.Fields(sql)
	if len(fields) == 0 {
		return ""
	}
	lower := make([]string, len(fields))
	for i := range fields {
		lower[i] = strings.ToLower(fields[i])
	}
	after := func(keyword string) string {
		for i := 0; i+1 < len(fields); i++ {
			if lower[i] == keyword {
				return cleanIdent(fields[i+1])
			}
		}
		return ""
	}
	switch kind {
	case "update":
		i := 1
		if i < len(fields) && lower[i] == "only" {
			i++
		}
		if i < len(fields) {
			return cleanIdent(fields[i])
		}
	case "delete":
		return after("from")
	case "insert", "replace", "upsert", "merge":
		return after("into")
	case "ddl":
		if lower[0] == "truncate" {
			i := 1
			if i < len(fields) && lower[i] == "table" {
				i++
			}
			if i < len(fields) {
				return cleanIdent(fields[i])
			}
			return ""
		}
		for i := 1; i < len(fields); i++ {
			switch lower[i] {
			case "table", "view":
				return objectAfter(fields, lower, i+1)
			case "materialized":
				if i+1 < len(fields) && lower[i+1] == "view" {
					return objectAfter(fields, lower, i+2)
				}
			case "index":
				for j := i + 1; j+1 < len(fields); j++ {
					if lower[j] == "on" {
						return cleanIdent(fields[j+1])
					}
				}
			}
		}
	}
	return ""
}

func objectAfter(fields, lower []string, i int) string {
	for i < len(fields) && (lower[i] == "if" || lower[i] == "not" || lower[i] == "exists" || lower[i] == "only") {
		i++
	}
	if i < len(fields) {
		return cleanIdent(fields[i])
	}
	return ""
}

// cleanIdent removes quote/bracket wrapping and trailing punctuation from an
// identifier as written in SQL.
func cleanIdent(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "(,;")
	if len(s) >= 2 {
		switch {
		case s[0] == '"' && s[len(s)-1] == '"',
			s[0] == '`' && s[len(s)-1] == '`',
			s[0] == '[' && s[len(s)-1] == ']':
			s = s[1 : len(s)-1]
		}
	}
	return s
}

func lastPart(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}
