package cost

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// SuggestIndexes proposes the single-column indexes the what-if projector
// applies. Composite/covering/partial candidates live in Candidate synthesis;
// this list stays single-column so a replay stays predictable.
func SuggestIndexes(cat catalog.Catalog, spec PlanSpec) []catalog.Index {
	var out []catalog.Index

	propose := func(tableName, column string) {
		if tableName == "" || column == "" {
			return
		}
		tbl, ok := cat.Table(tableName)
		if !ok {
			return
		}
		if _, ok := tbl.Column(column); !ok {
			return
		}
		for _, idx := range tbl.Indexes {
			if len(idx.Columns) > 0 && strings.EqualFold(idx.Columns[0], column) {
				return
			}
		}
		out = append(out, catalog.Index{
			Name:    indexName(tbl.Name, column),
			Table:   tbl.Name,
			Columns: []string{column},
		})
	}

	propose(spec.Table, spec.FilterColumn)
	for _, join := range spec.Joins {
		propose(join.Table, join.Column)
	}
	return out
}

// Synthesis limits keep the UI list short and the estimate bounded.
const (
	scanCutoff      = 0.15 // above this a new index only adds writes
	partialCutoff   = 0.20 // low-cardinality equality eligible for a partial index
	maxCandidates   = 3
	maxCoverExtras  = 3
	maxKeyColumns   = 4
	maxCatalogWarns = 8
)

func estimateIndexSizeKb(t catalog.Table, cols int) float64 {
	// Rough B-tree size estimate: ~40 bytes/entry overhead + 8 bytes/column.
	bytesPerRow := 40.0 + float64(cols)*8.0
	kb := (float64(t.Rows) * bytesPerRow) / 1024.0
	if kb < 1 {
		kb = 1
	}
	return math.Round(kb*10) / 10
}

// indexName keeps a generated identifier valid when a part carries punctuation
// (a qualified table, an expression). Anything outside [A-Za-z0-9_] becomes _.
func indexName(parts ...string) string {
	raw := "idx_" + strings.Join(parts, "_")
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	return strings.Trim(out, "_")
}

func writeOverheadPct(cols int, covering bool) float64 {
	// Simple deterministic heuristic for UI comparison, not a storage model.
	// Key width is the dominant term; the fillfactor proxy adds a small charge
	// because a wider key packs fewer entries per page.
	pct := 5.0 + float64(cols)*2.5
	if cols > 1 {
		pct *= 1 + float64(cols-1)*0.02
	}
	if covering {
		pct += 4.0
	}
	if pct > 40 {
		pct = 40
	}
	return math.Round(pct*10) / 10
}

// candidatePlan is one synthesized index plus the metadata the ranker needs.
type candidatePlan struct {
	idx     catalog.Index
	kind    string
	note    string
	partial bool
	sel     float64 // predicate selectivity a partial index is scaled by
}

// orderedTables is the base table followed by each joined table, deduped. It is
// the deterministic order candidates and catalog warnings are emitted in.
func orderedTables(spec PlanSpec) []string {
	var out []string
	seen := map[string]bool{}
	add := func(name string) {
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		out = append(out, name)
	}
	add(spec.Table)
	for _, join := range spec.Joins {
		add(join.Table)
	}
	return out
}

func normSel(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || v > 1 {
		return DefaultSelectivity
	}
	return v
}

// predicatesForTable returns the WHERE conjuncts for one table. When lowering
// recorded none, FilterColumn and the join keys keep the old single-column
// behaviour alive.
func predicatesForTable(spec PlanSpec, table string) []PredicateSpec {
	var out []PredicateSpec
	has := func(column string) bool {
		for _, p := range out {
			if strings.EqualFold(p.Column, column) {
				return true
			}
		}
		return false
	}
	for _, p := range spec.Predicates {
		if strings.EqualFold(p.Table, table) && p.Column != "" {
			cp := p
			cp.Selectivity = normSel(p.Selectivity)
			out = append(out, cp)
		}
	}
	if strings.EqualFold(spec.Table, table) && spec.FilterColumn != "" && !has(spec.FilterColumn) {
		out = append(out, PredicateSpec{
			Table: table, Column: spec.FilterColumn, Op: "=",
			Selectivity: normSel(spec.Selectivity), Sargability: SargableEQ,
		})
	}
	for _, join := range spec.Joins {
		if !strings.EqualFold(join.Table, table) || join.Column == "" || has(join.Column) {
			continue
		}
		out = append(out, PredicateSpec{
			Table: table, Column: join.Column, Op: "=",
			Selectivity: normSel(join.Selectivity), Sargability: SargableEQ,
		})
	}
	return out
}

// joinKeysForTable returns the equality keys that reach this table from the
// already-joined side. They are candidates for the key prefix too.
func joinKeysForTable(spec PlanSpec, table string) []string {
	var out []string
	for _, join := range spec.Joins {
		if strings.EqualFold(join.Table, table) && join.Column != "" {
			out = append(out, join.Column)
		}
	}
	return out
}

func bestTableSelectivity(preds []PredicateSpec) float64 {
	best := 1.0
	found := false
	for _, p := range preds {
		sel := normSel(p.Selectivity)
		if !found || sel < best {
			best, found = sel, true
		}
	}
	return best
}

func projectedColumns(spec PlanSpec, table string) []string {
	for _, p := range spec.Projection {
		if strings.EqualFold(p.Table, table) {
			return p.Columns
		}
	}
	return nil
}

func appendUnique(cols []string, column string) []string {
	if column == "" {
		return cols
	}
	for _, existing := range cols {
		if strings.EqualFold(existing, column) {
			return cols
		}
	}
	return append(cols, column)
}

// keyPrefix is the canonical composite-key order: equality columns (lowest
// selectivity first), then join equality keys, then at most one range. ORDER BY
// / GROUP BY columns are appended only when no range interrupted the sort.
func keyPrefix(spec PlanSpec, table string, preds []PredicateSpec) []string {
	var eq, ranges []PredicateSpec
	for _, p := range preds {
		switch p.Sargability {
		case SargableEQ, SargableIn:
			eq = append(eq, p)
		case SargableRange:
			ranges = append(ranges, p)
		}
	}
	sort.SliceStable(eq, func(i, j int) bool {
		si, sj := normSel(eq[i].Selectivity), normSel(eq[j].Selectivity)
		if si != sj {
			return si < sj
		}
		return eq[i].Column < eq[j].Column
	})
	sort.SliceStable(ranges, func(i, j int) bool {
		si, sj := normSel(ranges[i].Selectivity), normSel(ranges[j].Selectivity)
		if si != sj {
			return si < sj
		}
		return ranges[i].Column < ranges[j].Column
	})

	var keys []string
	for _, p := range eq {
		keys = appendUnique(keys, p.Column)
	}
	for _, column := range joinKeysForTable(spec, table) {
		keys = appendUnique(keys, column)
	}
	if len(ranges) > 0 {
		keys = appendUnique(keys, ranges[0].Column)
	} else {
		for _, item := range spec.OrderBy {
			if strings.EqualFold(item.Table, table) {
				keys = appendUnique(keys, item.Column)
			}
		}
		for _, item := range spec.GroupBy {
			if strings.EqualFold(item.Table, table) {
				keys = appendUnique(keys, item.Column)
			}
		}
	}
	if len(keys) > maxKeyColumns {
		keys = keys[:maxKeyColumns]
	}
	return keys
}

func equalFoldList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

func hasPrefixColumns(a, b []string) bool {
	if len(a) >= len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

func supportsPartial(p Profile) bool {
	switch p.Name {
	case DialectPostgres, DialectSQLite, DialectTSQL:
		return true
	}
	return false
}

func supportsExpression(p Profile) bool {
	switch p.Name {
	case DialectPostgres, DialectMySQL, DialectSQLite:
		return true
	}
	return false
}

// candidateIndexesFor synthesizes every index shape for one dialect. It never
// scores: Project applies the indexes and buildCandidatesFor scores them, so a
// candidate is only shown when it actually lowers the plan cost.
func candidateIndexesFor(cat catalog.Catalog, spec PlanSpec, dialect string) []candidatePlan {
	profile := ProfileFor(dialect)
	if profile.Columnar {
		return nil
	}
	var out []candidatePlan
	seen := map[string]bool{}

	add := func(plan candidatePlan) {
		idx := plan.idx
		if idx.Table == "" || len(idx.Columns) == 0 {
			return
		}
		tbl, ok := cat.Table(idx.Table)
		if !ok {
			return
		}
		if !idx.Expression {
			for _, col := range append(append([]string{}, idx.Columns...), idx.Include...) {
				if _, ok := tbl.Column(col); !ok {
					return
				}
			}
		}
		key := strings.ToLower(idx.Table + ":" + strings.Join(idx.Columns, ",") +
			"|" + strings.Join(idx.Include, ",") + "|" + idx.Where + "|" + boolKey(idx.Expression))
		if seen[key] {
			return
		}
		for _, existing := range tbl.Indexes {
			// Key columns decide duplication: a plain index on the same key
			// already suppresses the covering variant, which keeps the list
			// from re-offering a widened copy of what the user just added.
			if existing.Expression == idx.Expression && strings.EqualFold(existing.Where, idx.Where) &&
				equalFoldList(existing.Columns, idx.Columns) {
				return
			}
		}
		seen[key] = true
		out = append(out, plan)
	}

	for _, table := range orderedTables(spec) {
		tbl, ok := cat.Table(table)
		if !ok {
			continue
		}
		preds := predicatesForTable(spec, table)
		if len(preds) == 0 {
			continue
		}
		if bestTableSelectivity(preds) > scanCutoff {
			continue
		}
		keys := keyPrefix(spec, table, preds)

		// Single-column candidates stay for comparison against the composites.
		for _, p := range preds {
			switch p.Sargability {
			case SargableEQ, SargableIn, SargableRange:
				add(candidatePlan{kind: "single", idx: catalog.Index{
					Name: indexName(table, p.Column), Table: table, Columns: []string{p.Column},
				}})
			}
		}
		if len(keys) >= 2 {
			add(candidatePlan{kind: "composite", idx: catalog.Index{
				Name: indexName(table, strings.Join(keys, "_")), Table: table,
				Columns: append([]string{}, keys...),
			}})
		}

		pkColumns := map[string]bool{}
		if profile.ClusteredPK {
			for _, idx := range tbl.Indexes {
				if idx.Unique && len(idx.Columns) > 0 {
					pkColumns[idx.Columns[0]] = true
				}
			}
		}
		projected := projectedColumns(spec, table)
		if len(projected) == 0 && strings.EqualFold(table, spec.Table) && len(keys) == 1 {
			// Preserve the old one-column covering suggestion when lowering did
			// not record a projection: the filter key plus the first other column.
			for _, col := range tbl.Columns {
				covered := false
				for _, key := range keys {
					if strings.EqualFold(key, col.Name) {
						covered = true
						break
					}
				}
				if !covered && !pkColumns[col.Name] {
					projected = []string{col.Name}
					break
				}
			}
		}
		addCovering(add, table, keys, projected, profile, pkColumns)
		addPartial(add, table, preds, keys, profile)
		if supportsExpression(profile) {
			for _, p := range preds {
				if p.Sargability != NonSargableFunc || p.Expr == "" {
					continue
				}
				add(candidatePlan{
					kind: "expression",
					note: "expression index on " + p.Expr + "; the scan estimate uses the leading column",
					idx: catalog.Index{
						Name: indexName(table, p.Expr), Table: table,
						Columns: []string{p.Expr}, Expression: true,
					},
				})
			}
		}
	}
	return out
}

// addCovering builds an index-only candidate from the projection. PostgreSQL
// and SQL Server carry the extra columns in INCLUDE; MySQL and SQLite append
// them to the key. A key that already covers the projection is marked covering
// without widening it.
func addCovering(add func(candidatePlan), table string, keys, projected []string, profile Profile, pkColumns map[string]bool) {
	if len(keys) == 0 || len(projected) == 0 {
		return
	}
	covered := map[string]bool{}
	for _, key := range keys {
		covered[strings.ToLower(key)] = true
	}
	var extras []string
	for _, col := range projected {
		lower := strings.ToLower(col)
		if covered[lower] || (profile.ClusteredPK && pkColumns[lower]) {
			continue
		}
		extras = append(extras, col)
	}
	if len(extras) > maxCoverExtras {
		return // not a covering index then; do not pretend it is one
	}
	idx := catalog.Index{Table: table, Columns: append([]string{}, keys...), Covering: true}
	if len(extras) > 0 {
		switch {
		case profile.SupportsInclude:
			idx.Include = extras
		default:
			idx.Columns = append(idx.Columns, extras...)
		}
	}
	idx.Name = indexName(table, strings.Join(keys, "_"), "cover", strings.Join(extras, "_"))
	add(candidatePlan{kind: "covering", idx: idx})
}

// addPartial narrows a low-cardinality equality predicate into a WHERE clause
// and indexes a different lookup/join column. Its size and write penalty scale
// by the predicate selectivity.
func addPartial(add func(candidatePlan), table string, preds []PredicateSpec, keys []string, profile Profile) {
	if !supportsPartial(profile) {
		return
	}
	var where []PredicateSpec
	for _, p := range preds {
		if p.Sargability != SargableEQ || p.Op == "" {
			continue
		}
		sel := normSel(p.Selectivity)
		if sel > partialCutoff {
			continue
		}
		if p.Op == "=" && p.Value == "" {
			continue
		}
		if p.Op != "=" && p.Op != "IS NULL" {
			continue
		}
		where = append(where, p)
	}
	if len(where) == 0 {
		return
	}
	sort.SliceStable(where, func(i, j int) bool {
		si, sj := normSel(where[i].Selectivity), normSel(where[j].Selectivity)
		if si != sj {
			return si < sj
		}
		return where[i].Column < where[j].Column
	})
	pred := where[0]
	lookup := ""
	for _, key := range keys {
		if !strings.EqualFold(key, pred.Column) {
			lookup = key
			break
		}
	}
	if lookup == "" {
		for _, other := range preds {
			if !strings.EqualFold(other.Column, pred.Column) {
				lookup = other.Column
				break
			}
		}
	}
	if lookup == "" {
		return
	}
	whereSQL := pred.Column + " " + pred.Op
	if pred.Op == "=" {
		whereSQL += " " + pred.Value
	}
	add(candidatePlan{
		kind:    "partial",
		note:    "partial index stores only rows matching " + whereSQL + "; smaller and cheaper to maintain",
		partial: true,
		sel:     normSel(pred.Selectivity),
		idx: catalog.Index{
			Name: indexName(table, lookup, "partial", pred.Column), Table: table,
			Columns: []string{lookup}, Where: whereSQL,
		},
	})
}

func boolKey(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func pctText(v float64) string {
	text := strconv.FormatFloat(v, 'f', 2, 64)
	text = strings.TrimRight(text, "0")
	return strings.TrimRight(text, ".")
}

// scanWarnings records why a table above the selectivity cutoff gets no index.
func scanWarnings(spec PlanSpec) []Warning {
	var out []Warning
	for _, table := range orderedTables(spec) {
		preds := predicatesForTable(spec, table)
		if len(preds) == 0 {
			continue
		}
		best := bestTableSelectivity(preds)
		if best <= scanCutoff {
			continue
		}
		out = append(out, Warning{
			Kind:  "FULL_SCAN_OPTIMAL",
			Table: table,
			Message: "best predicate selectivity " + pctText(best) + " is above " +
				pctText(scanCutoff) + "; a new index would add writes without repaying them",
		})
	}
	return out
}

// redundantWarnings finds an index whose key columns are a proper prefix of
// another index on the same table. A partial or expression index is never
// dropped by this rule: it still answers a narrower predicate.
func redundantWarnings(cat catalog.Catalog, spec PlanSpec) []Warning {
	var out []Warning
	for _, table := range orderedTables(spec) {
		tbl, ok := cat.Table(table)
		if !ok {
			continue
		}
		for i, a := range tbl.Indexes {
			if a.Name == "" || a.Expression || a.Where != "" || len(a.Columns) == 0 {
				continue
			}
			for j, b := range tbl.Indexes {
				if i == j || b.Expression || b.Where != "" {
					continue
				}
				if !hasPrefixColumns(a.Columns, b.Columns) {
					continue
				}
				out = append(out, Warning{
					Kind:    "REDUNDANT_INDEX",
					Table:   tbl.Name,
					Message: "index " + a.Name + " is a prefix of " + b.Name + "; " + b.Name + " serves its lookups",
					DDL:     "DROP INDEX " + a.Name + ";",
				})
				break
			}
		}
	}
	if len(out) > maxCatalogWarns {
		out = out[:maxCatalogWarns]
	}
	return out
}

// planWarnings is the compact result payload: scan cutoffs plus redundant
// indexes on the tables this query touches.
func planWarnings(cat catalog.Catalog, spec PlanSpec) []Warning {
	out := scanWarnings(spec)
	out = append(out, redundantWarnings(cat, spec)...)
	if len(out) > maxCatalogWarns {
		out = out[:maxCatalogWarns]
	}
	return out
}

// buildCandidatesFor applies one dialect's index rules. The important ones:
// DuckDB gets no B-tree candidate at all, InnoDB never duplicates the primary
// key into a secondary index, and covering indexes use INCLUDE where the
// engine supports it (PostgreSQL, SQL Server) and a composite key elsewhere.
func buildCandidatesFor(cat catalog.Catalog, spec PlanSpec, before Plan, dialect string) []Candidate {
	plans := candidateIndexesFor(cat, spec, dialect)
	if len(plans) == 0 {
		return nil
	}

	type scored struct {
		candidate Candidate
	}
	var scoredOut []scored
	for _, plan := range plans {
		tbl, ok := cat.Table(plan.idx.Table)
		if !ok {
			continue
		}
		after, err := ComputeProfile(cat.WithTable(tbl.EnsureIndex(plan.idx)), spec, dialect)
		if err != nil {
			continue
		}
		reduction := 0.0
		if before.Total > 0 {
			reduction = (before.Total - after.Total) / before.Total * 100
		}
		reduction = math.Round(reduction*100) / 100
		// A recommendation that does not lower cost must not exist: it would
		// offer the UI a 0.0% index whose addition only removes the suggestion.
		if reduction <= 0 {
			continue
		}
		cols := len(plan.idx.Columns) + len(plan.idx.Include)
		size := estimateIndexSizeKb(tbl, cols)
		write := writeOverheadPct(cols, plan.idx.Covering)
		if plan.partial {
			size = math.Max(0.1, math.Round(size*plan.sel*10)/10)
			write = math.Max(0.5, math.Round(write*plan.sel*10)/10)
		}
		ddl := IndexDDLFor(tbl, plan.idx, dialect)
		if ddl == "" {
			continue
		}
		scoredOut = append(scoredOut, scored{candidate: Candidate{
			DDL:              ddl,
			Kind:             plan.kind,
			Note:             plan.note,
			ProjectedCost:    math.Round(after.Total*100) / 100,
			CostReductionPct: reduction,
			EstimatedSizeKb:  size,
			WriteOverheadPct: write,
			Index:            plan.idx,
		}})
	}
	// Rank by reduction desc, then cost asc, then DDL so ties are stable.
	sort.SliceStable(scoredOut, func(i, j int) bool {
		a, b := scoredOut[i].candidate, scoredOut[j].candidate
		if b.CostReductionPct != a.CostReductionPct {
			return b.CostReductionPct < a.CostReductionPct
		}
		if b.ProjectedCost != a.ProjectedCost {
			return b.ProjectedCost < a.ProjectedCost
		}
		return a.DDL < b.DDL
	})
	// Dedupe by DDL and cap at maxCandidates.
	out := make([]Candidate, 0, maxCandidates)
	ddlSeen := map[string]bool{}
	for _, s := range scoredOut {
		if ddlSeen[s.candidate.DDL] {
			continue
		}
		ddlSeen[s.candidate.DDL] = true
		out = append(out, s.candidate)
		if len(out) == maxCandidates {
			break
		}
	}
	return out
}

// AcceptedCandidates applies the read-gain/write-tradeoff policy the UI uses:
// keep only candidates at least 5% cheaper with at most 15% more write
// maintenance. It reports how many pass and the best gain/write among them, so
// the classifier never calls an all-rejected list a missing index.
func AcceptedCandidates(cs []Candidate) (count int, bestReduction, bestWrite float64) {
	for _, c := range cs {
		if c.CostReductionPct < 5 || c.WriteOverheadPct > 15 {
			continue
		}
		count++
		if c.CostReductionPct > bestReduction {
			bestReduction = c.CostReductionPct
		}
		if c.WriteOverheadPct > bestWrite {
			bestWrite = c.WriteOverheadPct
		}
	}
	return count, bestReduction, bestWrite
}

// BestReduction is the strongest read gain among the scored candidates.
func BestReduction(candidates []Candidate) float64 {
	best := 0.0
	for _, c := range candidates {
		if c.CostReductionPct > best {
			best = c.CostReductionPct
		}
	}
	return best
}

// BestWriteOverhead is the highest write penalty among candidates that do lower
// cost; a candidate that does not improve read cost has no write case.
func BestWriteOverhead(candidates []Candidate) float64 {
	best := 0.0
	for _, c := range candidates {
		if c.CostReductionPct > 0 && c.WriteOverheadPct > best {
			best = c.WriteOverheadPct
		}
	}
	return best
}

// targetTable is the table an index belongs to: its own Table when set, else the
// queried table.
func targetTable(idx catalog.Index, spec PlanSpec) string {
	if idx.Table != "" {
		return idx.Table
	}
	return spec.Table
}
