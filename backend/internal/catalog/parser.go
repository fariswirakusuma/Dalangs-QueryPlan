package catalog

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrTooLarge  = errors.New("catalog: input exceeds 512 KiB limit")
	ErrEmpty     = errors.New("catalog: empty input")
	ErrFormat    = errors.New("catalog: unsupported format, want sql or csv")
	ErrNoTable   = errors.New("catalog: no CREATE TABLE or CSV table name found")
	ErrCSVBroken = errors.New("catalog: malformed csv")
	ErrCSVRagged = errors.New("catalog: csv row has more fields than the header")
)

// identPattern matches a bare, double-quoted, backticked or bracketed
// identifier. Quoted identifiers may contain spaces.
const identPattern = `(?:"[^"]+"|` + "`[^`]+`" + `|\[[^\]]+\]|[\w.]+)`

var (
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComment  = regexp.MustCompile(`(?m)--.*$`)
	createTable  = regexp.MustCompile(`(?is)^create\s+(?:or\s+replace\s+)?(?:temporary\s+|temp\s+)?table\s+(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s*\(`)
	createCTAS   = regexp.MustCompile(`(?is)^create\s+(?:or\s+replace\s+)?(?:temporary\s+|temp\s+)?table\s+(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s+as\s+(.+)$`)
	createView   = regexp.MustCompile(`(?is)^create\s+(?:or\s+replace\s+)?(?:temporary\s+|temp\s+)?(?:materialized\s+)?view\s+(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s*(?:\(([^)]*)\))?\s+as\s+(.+)$`)
	asAlias      = regexp.MustCompile(`(?is)^(.+)\s+as\s+(` + identPattern + `)\s*$`)
	castType     = regexp.MustCompile(`(?is)cast\s*\(.+?\s+as\s+([a-z][a-z0-9_ ]*(?:\([0-9, ]+\))?)\s*\)`)
	createIndex  = regexp.MustCompile(`(?is)^create\s+(unique\s+)?index\s+(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s+on\s+(` + identPattern + `)\s*\(([^)]*)\)`)
	// Only additive ALTER TABLE is applied by the schema importer. Destructive
	// ALTER statements stay classified warnings and never mutate this catalog.
	alterAddColumn = regexp.MustCompile(`(?is)^alter\s+table\s+(?:if\s+exists\s+)?(` + identPattern + `)\s+add\s+(?:column\s+)?(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s+(.+)$`)
	constraint     = regexp.MustCompile(`(?is)^(primary|unique|constraint|foreign|check|index|key)\b`)
	primaryKey     = regexp.MustCompile(`(?is)primary\s+key\s*\(([^)]*)\)`)
	uniqueKey      = regexp.MustCompile(`(?is)unique(?:\s+key\s+` + identPattern + `)?\s*\(([^)]*)\)`)
	foreignKey     = regexp.MustCompile(`(?is)foreign\s+key\s*\(([^)]*)\)\s+references\s+(` + identPattern + `)\s*(?:\(([^)]*)\))?`)
	references     = regexp.MustCompile(`(?is)references\s+(` + identPattern + `)\s*(?:\(([^)]*)\))?`)
	uniqueWord     = regexp.MustCompile(`(?i)\bunique\b`)
	// rowDirective is a `-- rows: N` comment annotating the next CREATE TABLE.
	rowDirective = regexp.MustCompile(`(?i)^--\s*rows\s*:\s*([0-9]+)\s*$`)
)

// knownStatement marks scripts that carry real SQL but no catalog object. Such
// a script yields an empty catalog instead of ErrNoTable, so the importer can
// report zero mounted objects and let the caller decide.
var knownStatement = map[string]bool{
	"select": true, "with": true, "values": true,
	"insert": true, "update": true, "delete": true, "merge": true,
	"replace": true, "upsert": true,
	"create": true, "drop": true, "alter": true, "truncate": true,
	"attach": true, "use": true, "comment": true, "grant": true,
	"revoke": true, "vacuum": true, "analyze": true, "refresh": true,
	"explain": true, "pragma": true, "set": true, "begin": true,
	"commit": true, "rollback": true,
}

// Parse turns a .sql or .csv payload into catalog statistics.
// The size cap is enforced here, before any allocation proportional to the input.
func Parse(format, table string, content []byte) (Catalog, error) {
	if len(content) > MaxInputBytes {
		return Catalog{}, ErrTooLarge
	}
	content = bytes.TrimPrefix(content, []byte("\xef\xbb\xbf")) // utf-8 BOM from spreadsheets
	if len(bytes.TrimSpace(content)) == 0 {
		return Catalog{}, ErrEmpty
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "sql":
		return parseSQL(string(content))
	case "csv":
		return parseCSV(strings.TrimSpace(table), content)
	default:
		return Catalog{}, ErrFormat
	}
}

// SplitStatements strips SQL comments and splits a script on top-level
// semicolons, ignoring separators inside quotes or parentheses. Parse and the
// batch classifier share it so both agree on what one statement is.
func SplitStatements(src string) []string {
	src = lineComment.ReplaceAllString(blockComment.ReplaceAllString(src, " "), " ")
	out := make([]string, 0, 8)
	for _, stmt := range splitTop(stripSemicolons(src), ';') {
		if s := strings.TrimSpace(stmt); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// scanRowDirectives returns the `-- rows: N` annotation for each statement in
// SplitStatements(src), 0 meaning none. It reads the raw source because
// SplitStatements removes comments before the parser can see them.
func scanRowDirectives(src string) []int {
	out := make([]int, 0, 8)
	pending, hasCode := 0, false
	depth, quote := 0, byte(0)
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '-' && i+1 < len(src) && src[i+1] == '-':
			body := src[i:]
			if end := strings.IndexByte(body, '\n'); end >= 0 {
				body = body[:end]
			}
			if m := rowDirective.FindStringSubmatch(strings.TrimSpace(body)); m != nil {
				// ParseInt with 32 bits keeps the result identical on the 32-bit
				// Wasm target and rejects values that would overflow int.
				if n, err := strconv.ParseInt(m[1], 10, 32); err == nil && n > 0 {
					pending = int(n)
				}
			}
			i += len(body) - 1 // loop increment lands on the newline
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			if end := strings.Index(src[i+2:], "*/"); end >= 0 {
				i += end + 3
			} else {
				hasCode = true // SplitStatements leaves an unterminated block comment intact
			}
		case c == '\'' || c == '"' || c == '`':
			quote, hasCode = c, true
		case c == '(':
			depth, hasCode = depth+1, true
		case c == ')':
			if depth > 0 {
				depth--
			}
			hasCode = true
		case c == ';' && depth == 0:
			if hasCode {
				out = append(out, pending)
				pending, hasCode = 0, false
			}
		case c != ' ' && c != '\t' && c != '\r' && c != '\n':
			hasCode = true
		}
	}
	if hasCode {
		out = append(out, pending)
	}
	return out
}

func parseSQL(src string) (Catalog, error) {
	cat := Catalog{Tables: []Table{}}
	recognized := false
	rowOverrides := scanRowDirectives(src)
	for i, stmt := range SplitStatements(src) {
		rows := 0
		if i < len(rowOverrides) {
			rows = rowOverrides[i]
		}
		if m := createTable.FindStringSubmatchIndex(stmt); m != nil {
			recognized = true
			name := lastPart(stmt[m[2]:m[3]])
			body, ok := parenBody(stmt, m[1]-1)
			if !ok {
				return Catalog{}, fmt.Errorf("catalog: unterminated CREATE TABLE %s", name)
			}
			t := buildTable(name, body)
			if rows > 0 {
				t.Rows = rows
			}
			upsertTable(&cat, t)
			continue
		}
		if m := createCTAS.FindStringSubmatchIndex(stmt); m != nil {
			recognized = true
			if t, ok := buildCTAS(lastPart(stmt[m[2]:m[3]]), stmt[m[4]:m[5]]); ok {
				if rows > 0 {
					t.Rows = rows
				}
				upsertTable(&cat, t)
			}
			continue
		}
		if m := createView.FindStringSubmatchIndex(stmt); m != nil {
			recognized = true
			name := lastPart(stmt[m[2]:m[3]])
			columns := ""
			if m[4] >= 0 {
				columns = stmt[m[4]:m[5]]
			}
			upsertTable(&cat, buildView(name, columns, stmt[m[6]:m[7]]))
			continue
		}
		if m := createIndex.FindStringSubmatch(stmt); m != nil {
			recognized = true
			tableName := lastPart(m[3])
			idx := Index{Name: lastPart(m[2]), Unique: strings.TrimSpace(m[1]) != ""}
			for _, col := range splitTop(m[4], ',') {
				if name := leadingIdent(col); name != "" {
					idx.Columns = append(idx.Columns, name)
				}
			}
			if len(idx.Columns) == 0 {
				continue
			}
			attachIndex(&cat, tableName, idx)
			continue
		}
		if m := alterAddColumn.FindStringSubmatch(stmt); m != nil {
			recognized = true
			tableName := lastPart(m[1])
			colName := leadingIdent(m[2])
			if colName == "" {
				continue
			}
			for i := range cat.Tables {
				if cat.Tables[i].Name != tableName {
					continue
				}
				if _, exists := cat.Tables[i].Column(colName); !exists {
					cat.Tables[i].Columns = append(cat.Tables[i].Columns, Column{
						Name:     colName,
						Distinct: DefaultRows / 10,
						Type:     columnType(strings.TrimSpace(m[2] + " " + m[3])),
					})
				}
				break
			}
			continue
		}
		if knownStatement[firstSQLWord(stmt)] {
			recognized = true
		}
	}
	if len(cat.Tables) == 0 {
		if recognized {
			return cat, nil
		}
		return Catalog{}, ErrNoTable
	}
	return cat, nil
}

// buildView infers a virtual table for a CREATE [MATERIALIZED] VIEW. An explicit
// column list wins; otherwise the SELECT list is reused from CTAS inference.
func buildView(name, columns, query string) Table {
	t := Table{Name: name, Rows: DefaultRows, PageSize: 8192}
	for _, part := range splitTop(columns, ',') {
		if col := leadingIdent(part); col != "" {
			t.Columns = append(t.Columns, Column{Name: col, Distinct: DefaultRows / 10})
		}
	}
	if len(t.Columns) == 0 {
		if inferred, ok := buildCTAS(name, query); ok {
			t.Columns = inferred.Columns
		}
	}
	return t
}

func upsertTable(cat *Catalog, t Table) {
	for i := range cat.Tables {
		if cat.Tables[i].Name == t.Name {
			cat.Tables[i] = t
			return
		}
	}
	cat.Tables = append(cat.Tables, t)
}

func firstSQLWord(stmt string) string {
	fields := strings.Fields(stmt)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(strings.Trim(fields[0], ";"))
}

func buildTable(name, body string) Table {
	t := Table{Name: name, Rows: DefaultRows, PageSize: 8192}
	for _, part := range splitTop(body, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if constraint.MatchString(part) {
			if m := primaryKey.FindStringSubmatch(part); m != nil {
				pk := Index{Name: "pk_" + name, Unique: true}
				for _, col := range splitTop(m[1], ',') {
					colName := leadingIdent(col)
					if colName == "" {
						continue
					}
					if i := columnIndex(t.Columns, colName); i >= 0 {
						t.Columns[i].Indexed = true
					} else {
						t.Columns = append(t.Columns, Column{Name: colName, Distinct: DefaultRows, Indexed: true})
					}
					pk.Columns = append(pk.Columns, colName)
				}
				if len(pk.Columns) > 0 {
					t.Indexes = append(t.Indexes, pk)
				}
			}
			if uq := uniqueKey.FindStringSubmatch(part); uq != nil && !strings.Contains(strings.ToLower(part), "primary") {
				addUniqueColumns(&t, name, columnList(uq[1]))
			}
			if fk := foreignKey.FindStringSubmatch(part); fk != nil {
				t.ForeignKeys = append(t.ForeignKeys, ForeignKey{
					Columns:    columnList(fk[1]),
					RefTable:   lastPart(fk[2]),
					RefColumns: columnList(fk[3]),
				})
			}
			continue
		}
		columnName := leadingIdent(part)
		if columnName == "" {
			continue
		}
		lower := strings.ToLower(part)
		inlinePK := strings.Contains(lower, "primary key")
		t.Columns = append(t.Columns, Column{
			Name: columnName, Distinct: DefaultRows / 10, Indexed: inlinePK,
			Type: columnType(part),
		})
		if inlinePK {
			t.Indexes = append(t.Indexes, Index{Name: "pk_" + name, Columns: []string{columnName}, Unique: true})
		}
		if uniqueWord.MatchString(lower) && !inlinePK {
			addUniqueColumns(&t, name, []string{columnName})
		}
		if ref := references.FindStringSubmatch(part); ref != nil {
			t.ForeignKeys = append(t.ForeignKeys, ForeignKey{
				Columns:    []string{columnName},
				RefTable:   lastPart(ref[1]),
				RefColumns: columnList(ref[2]),
			})
		}
	}
	return t
}

func columnList(list string) []string {
	var out []string
	for _, part := range splitTop(list, ',') {
		if name := leadingIdent(part); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func addUniqueColumns(t *Table, tableName string, columns []string) {
	idx := Index{Name: "uq_" + tableName, Unique: true, Columns: append([]string{}, columns...)}
	if len(idx.Columns) == 0 {
		return
	}
	for _, existing := range t.Indexes {
		if existing.Unique && sameColumns(existing.Columns, idx.Columns) {
			return
		}
	}
	for _, col := range idx.Columns {
		if i := columnIndex(t.Columns, col); i >= 0 {
			t.Columns[i].Indexed = true
		}
	}
	t.Indexes = append(t.Indexes, idx)
}

func sameColumns(a, b []string) bool {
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

// columnIndex finds a declared column by name so a table-level constraint can
// flag it instead of appending a duplicate.
func columnIndex(columns []Column, name string) int {
	for i := range columns {
		if columns[i].Name == name {
			return i
		}
	}
	return -1
}

// buildCTAS infers a table shape from CREATE TABLE ... AS SELECT. The catalog
// only needs names and widths for costing; a SELECT * with no raw table to
// resolve is skipped rather than inventing columns.
func buildCTAS(name, query string) (Table, bool) {
	list := trimSelectModifier(topLevelSelectList(query))
	if list == "" {
		return Table{}, false
	}
	t := Table{Name: name, Rows: DefaultRows, PageSize: 8192}
	seen := map[string]bool{}
	for _, item := range splitTop(list, ',') {
		col, ok := ctasColumn(item)
		if !ok || seen[col.Name] {
			continue
		}
		seen[col.Name] = true
		t.Columns = append(t.Columns, col)
	}
	return t, len(t.Columns) > 0
}

func ctasColumn(item string) (Column, bool) {
	item = strings.TrimSpace(item)
	if item == "" || item == "*" || strings.HasSuffix(item, ".*") {
		return Column{}, false
	}
	expr, name := item, ""
	if m := asAlias.FindStringSubmatch(item); m != nil {
		expr, name = m[1], lastPart(m[2])
	} else if plainIdent.MatchString(item) {
		name = lastPart(item)
	} else {
		return Column{}, false
	}
	typ := ""
	if m := castType.FindStringSubmatch(expr); m != nil {
		typ = strings.ToLower(strings.TrimSpace(m[1]))
	} else if strings.HasPrefix(strings.ToLower(strings.TrimSpace(expr)), "extract(") {
		typ = "integer"
	}
	return Column{Name: name, Distinct: DefaultRows / 10, Type: typ}, true
}

var plainIdent = regexp.MustCompile(`^` + identPattern + `$`)

// topLevelSelectList returns the outermost SELECT list of a CTAS body: the text
// between the first depth-0 SELECT and the first depth-0 FROM or set operator.
// Taking the first SELECT keeps a UNION's first arm and skips a WITH preamble,
// whose CTE bodies are parenthesised.
func topLevelSelectList(q string) string {
	lower := strings.ToLower(q)
	depth, quote := 0, byte(0)
	selectEnd, stop := -1, -1
	for i := 0; i < len(lower); i++ {
		c := lower[i]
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
			if depth > 0 {
				depth--
			}
		default:
			if depth != 0 {
				continue
			}
			if selectEnd < 0 {
				if keywordAt(lower, i, "select") {
					selectEnd, i = i+6, i+5
				}
				continue
			}
			if keywordAt(lower, i, "from") || keywordAt(lower, i, "union") ||
				keywordAt(lower, i, "intersect") || keywordAt(lower, i, "except") {
				stop = i
				i = len(lower)
			}
		}
	}
	if selectEnd < 0 {
		return ""
	}
	if stop < 0 {
		stop = len(lower)
	}
	if stop <= selectEnd {
		return ""
	}
	return q[selectEnd:stop]
}

// trimSelectModifier drops a leading ALL/DISTINCT (and DISTINCT ON (...)) so the
// first inferred column is a real expression, not the modifier word.
func trimSelectModifier(list string) string {
	list = strings.TrimSpace(list)
	lower := strings.ToLower(list)
	switch {
	case keywordAt(lower, 0, "all"):
		return strings.TrimSpace(list[3:])
	case keywordAt(lower, 0, "distinct"):
		list = strings.TrimSpace(list[8:])
		if !keywordAt(strings.ToLower(list), 0, "on") {
			return list
		}
		if open := strings.IndexByte(list, '('); open >= 0 {
			if body, ok := parenBody(list, open); ok {
				return strings.TrimSpace(list[open+1+len(body)+1:])
			}
		}
		return list
	}
	return list
}

func keywordAt(s string, i int, keyword string) bool {
	if i+len(keyword) > len(s) || s[i:i+len(keyword)] != keyword {
		return false
	}
	if i > 0 && identChar(s[i-1]) {
		return false
	}
	if i+len(keyword) < len(s) && identChar(s[i+len(keyword)]) {
		return false
	}
	return true
}

func identChar(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func attachIndex(cat *Catalog, tableName string, idx Index) {
	for i := range cat.Tables {
		if cat.Tables[i].Name == tableName {
			cat.Tables[i] = cat.Tables[i].EnsureIndex(idx)
			return
		}
	}
	cat.Tables = append(cat.Tables, Table{Name: tableName, Rows: DefaultRows, PageSize: 8192}.EnsureIndex(idx))
}

func parseCSV(table string, content []byte) (Catalog, error) {
	if table == "" {
		return Catalog{}, ErrNoTable
	}
	r := csv.NewReader(bytes.NewReader(content))
	// Strict quoting: an unterminated or bare quote is a contract violation, not data.
	r.FieldsPerRecord = -1
	r.LazyQuotes = false

	header, err := r.Read()
	if err != nil {
		return Catalog{}, ErrCSVBroken
	}
	seen := make([]map[string]struct{}, len(header))
	for i := range seen {
		seen[i] = map[string]struct{}{}
	}
	rows := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Catalog{}, ErrCSVBroken
		}
		if len(rec) > len(header) {
			return Catalog{}, fmt.Errorf("%w: line %d has %d fields, header has %d", ErrCSVRagged, rows+2, len(rec), len(header))
		}
		rows++
		for i := range seen {
			if i < len(rec) {
				seen[i][rec[i]] = struct{}{}
			}
		}
	}
	if rows == 0 {
		return Catalog{}, ErrEmpty
	}
	t := Table{Name: table, Rows: rows, PageSize: 8192}
	for i, name := range header {
		t.Columns = append(t.Columns, Column{Name: lastPart(name), Distinct: len(seen[i])})
	}
	return Catalog{Tables: []Table{t}}, nil
}

// splitTop splits on sep while ignoring separators nested in parentheses or quotes.
func splitTop(s string, sep rune) []string {
	var out []string
	depth, quote, start := 0, rune(0), 0
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"' || r == '`':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			if depth > 0 {
				depth--
			}
		case r == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// parenBody returns the text inside the parenthesis opening at open.
func parenBody(s string, open int) (string, bool) {
	if open < 0 || open >= len(s) || s[open] != '(' {
		return "", false
	}
	depth, quote := 0, byte(0)
	for i := open; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return s[open+1 : i], true
			}
		}
	}
	return "", false
}

func stripSemicolons(s string) string { return strings.TrimRight(s, "; \n\t") }

// leadingIdent reads the identifier that starts a column definition, so
// `"total amount" NUMERIC(10,2)` yields `total amount`.
func leadingIdent(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	switch s[0] {
	case '"', '`':
		if i := strings.IndexByte(s[1:], s[0]); i >= 0 {
			return s[1 : 1+i]
		}
	case '[':
		if i := strings.IndexByte(s, ']'); i > 0 {
			return s[1:i]
		}
	}
	return lastPart(strings.Fields(s)[0])
}

func lastPart(s string) string {
	s = strings.Trim(s, "`\"[] ")
	if i := strings.LastIndex(s, "."); i >= 0 {
		return strings.Trim(s[i+1:], "`\"[] ")
	}
	return s
}

// columnType reads the declared type that follows a column name, so the planner
// can detect a comparison that forces an implicit cast. Unknown is "".
func columnType(part string) string {
	s := strings.TrimSpace(part)
	if s == "" {
		return ""
	}
	switch s[0] {
	case '"', '`':
		if i := strings.IndexByte(s[1:], s[0]); i >= 0 {
			s = s[i+2:]
		}
	case '[':
		if i := strings.IndexByte(s, ']'); i > 0 {
			s = s[i+1:]
		}
	default:
		if i := strings.IndexAny(s, " \t"); i >= 0 {
			s = s[i:]
		} else {
			return ""
		}
	}
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t("); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(strings.Trim(s, "`,;"))
}
