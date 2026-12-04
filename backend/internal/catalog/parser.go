package catalog

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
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
	createTable  = regexp.MustCompile(`(?is)^create\s+table\s+(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s*\(`)
	createIndex  = regexp.MustCompile(`(?is)^create\s+(unique\s+)?index\s+(?:if\s+not\s+exists\s+)?(` + identPattern + `)\s+on\s+(` + identPattern + `)\s*\(([^)]*)\)`)
	constraint   = regexp.MustCompile(`(?is)^(primary|unique|constraint|foreign|check|index|key)\b`)
	primaryKey   = regexp.MustCompile(`(?is)primary\s+key\s*\(([^)]*)\)`)
)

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

func parseSQL(src string) (Catalog, error) {
	src = lineComment.ReplaceAllString(blockComment.ReplaceAllString(src, " "), " ")
	cat := Catalog{}
	for _, stmt := range splitTop(stripSemicolons(src), ';') {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if m := createTable.FindStringSubmatchIndex(stmt); m != nil {
			name := lastPart(stmt[m[2]:m[3]])
			body, ok := parenBody(stmt, m[1]-1)
			if !ok {
				return Catalog{}, fmt.Errorf("catalog: unterminated CREATE TABLE %s", name)
			}
			cat.Tables = append(cat.Tables, buildTable(name, body))
			continue
		}
		if m := createIndex.FindStringSubmatch(stmt); m != nil {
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
		}
	}
	if len(cat.Tables) == 0 {
		return Catalog{}, ErrNoTable
	}
	return cat, nil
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
				for _, col := range splitTop(m[1], ',') {
					if colName := leadingIdent(col); colName != "" {
						t.Columns = append(t.Columns, Column{Name: colName, Distinct: DefaultRows, Indexed: true})
						t.Indexes = append(t.Indexes, Index{Name: "pk_" + name, Columns: []string{colName}, Unique: true})
					}
				}
			}
			continue
		}
		columnName := leadingIdent(part)
		if columnName == "" {
			continue
		}
		inlinePK := strings.Contains(strings.ToLower(part), "primary key")
		t.Columns = append(t.Columns, Column{
			Name: columnName, Distinct: DefaultRows / 10, Indexed: inlinePK,
			Type: columnType(part),
		})
		if inlinePK {
			t.Indexes = append(t.Indexes, Index{Name: "pk_" + name, Columns: []string{columnName}, Unique: true})
		}
	}
	return t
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
