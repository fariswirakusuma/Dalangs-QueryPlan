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
)

var (
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComment  = regexp.MustCompile(`(?m)--.*$`)
	createTable  = regexp.MustCompile(`(?is)^create\s+table\s+(?:if\s+not\s+exists\s+)?["` + "`" + `]?([\w.]+)["` + "`" + `]?\s*\(`)
	createIndex  = regexp.MustCompile(`(?is)^create\s+(unique\s+)?index\s+(?:if\s+not\s+exists\s+)?["` + "`" + `]?(\w+)["` + "`" + `]?\s+on\s+["` + "`" + `]?([\w.]+)["` + "`" + `]?\s*\(([^)]*)\)`)
	constraint   = regexp.MustCompile(`(?is)^(primary|unique|constraint|foreign|check|index|key)\b`)
)

// Parse turns a .sql or .csv payload into catalog statistics.
// The size cap is enforced here, before any allocation proportional to the input.
func Parse(format, table string, content []byte) (Catalog, error) {
	if len(content) > MaxInputBytes {
		return Catalog{}, ErrTooLarge
	}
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
		if m := createTable.FindStringSubmatch(stmt); m != nil {
			name := lastPart(m[1])
			body, ok := parenBody(stmt, createTable.FindStringIndex(stmt)[1]-1)
			if !ok {
				return Catalog{}, fmt.Errorf("catalog: unterminated CREATE TABLE %s", name)
			}
			cat.Tables = append(cat.Tables, buildTable(name, body))
			continue
		}
		if m := createIndex.FindStringSubmatch(stmt); m != nil {
			tableName := lastPart(m[3])
			cols := splitTop(m[4], ',')
			idx := Index{Name: strings.TrimSpace(m[2]), Unique: strings.TrimSpace(m[1]) != ""}
			for _, col := range cols {
				idx.Columns = append(idx.Columns, lastPart(strings.TrimSpace(col)))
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
			if m := regexp.MustCompile(`(?is)primary\s+key\s*\(([^)]*)\)`).FindStringSubmatch(part); m != nil {
				for _, col := range splitTop(m[1], ',') {
					col = lastPart(strings.TrimSpace(col))
					t.Columns = append(t.Columns, Column{Name: col, Distinct: DefaultRows, Indexed: true})
					t.Indexes = append(t.Indexes, Index{Name: "pk_" + name, Columns: []string{col}, Unique: true})
				}
			}
			continue
		}
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		inlinePK := strings.Contains(strings.ToLower(part), "primary key")
		col := Column{Name: lastPart(fields[0]), Distinct: DefaultRows / 10, Indexed: inlinePK}
		t.Columns = append(t.Columns, col)
		if inlinePK {
			t.Indexes = append(t.Indexes, Index{Name: "pk_" + name, Columns: []string{col.Name}, Unique: true})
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
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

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
		t.Columns = append(t.Columns, Column{Name: strings.TrimSpace(lastPart(name)), Distinct: len(seen[i])})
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

func lastPart(s string) string {
	s = strings.Trim(s, "`\"[] ")
	if i := strings.LastIndex(s, "."); i >= 0 {
		return strings.Trim(s[i+1:], "`\"[] ")
	}
	return s
}
