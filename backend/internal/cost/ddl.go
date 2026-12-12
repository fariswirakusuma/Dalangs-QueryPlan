package cost

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// IndexDDL renders the CREATE INDEX statement for one table using the table's
// own dialect metadata. Callers that resolved a dialect explicitly use
// IndexDDLFor instead.
func IndexDDL(t catalog.Table, idx catalog.Index) string {
	return IndexDDLFor(t, idx, t.Dialect)
}

// IndexDDLFor renders CREATE INDEX for one dialect. INCLUDE is only emitted for
// engines whose profile supports it; the analyzer never builds an include list
// for the others. SQL Server uses CREATE NONCLUSTERED INDEX. Expression keys
// are wrapped in an extra pair of parentheses. Identifiers are quoted for the
// target dialect, and only the supported, validated subset of partial-index
// predicates is emitted.
func IndexDDLFor(t catalog.Table, idx catalog.Index, dialect string) string {
	dialect = ProfileFor(dialect).Name
	prefix := "CREATE INDEX"
	if dialect == DialectTSQL {
		prefix = "CREATE NONCLUSTERED INDEX"
	}
	keys := make([]string, len(idx.Columns))
	for i, col := range idx.Columns {
		if idx.Expression {
			expr, ok := renderIndexExpression(col, dialect)
			if !ok {
				return ""
			}
			keys[i] = "(" + expr + ")"
		} else {
			keys[i] = quoteIdentifier(col, dialect)
		}
	}
	ddl := fmt.Sprintf("%s %s ON %s (%s)", prefix,
		quoteIdentifier(idx.Name, dialect), quoteCatalogTableName(t.Name, dialect), strings.Join(keys, ", "))
	if len(idx.Include) > 0 && ProfileFor(dialect).SupportsInclude {
		include := make([]string, len(idx.Include))
		for i, col := range idx.Include {
			include[i] = quoteIdentifier(col, dialect)
		}
		ddl += " INCLUDE (" + strings.Join(include, ", ") + ")"
	}
	if idx.Where != "" {
		predicate, ok := renderIndexPredicate(idx.Where, dialect)
		if !ok {
			return ""
		}
		ddl += " WHERE " + predicate
	}
	return ddl + ";"
}

func quoteIdentifier(name, dialect string) string {
	open, close := `"`, `"`
	switch dialect {
	case DialectMySQL:
		open, close = "`", "`"
	case DialectTSQL:
		open, close = "[", "]"
	}
	return open + strings.ReplaceAll(name, close, close+close) + close
}

func quoteQualifiedIdentifier(parts []string, dialect string) string {
	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = quoteIdentifier(part, dialect)
	}
	return strings.Join(quoted, ".")
}

func quoteCatalogTableName(name, dialect string) string {
	parts := strings.Split(name, ".")
	return quoteQualifiedIdentifier(parts, dialect)
}

// renderIndexExpression accepts the simple function-over-column expressions
// produced by the planner. Unsupported expression text is omitted rather than
// copied into executable DDL.
func renderIndexExpression(expr, dialect string) (string, bool) {
	i := 0
	skipSQLSpace(expr, &i)
	name, ok := readBareIdentifier(expr, &i)
	if !ok || (!strings.EqualFold(name, "lower") && !strings.EqualFold(name, "upper")) {
		return "", false
	}
	skipSQLSpace(expr, &i)
	if !consumeSQLChar(expr, &i, '(') {
		return "", false
	}
	skipSQLSpace(expr, &i)
	column, ok := readQualifiedIdentifier(expr, &i)
	if !ok {
		return "", false
	}
	skipSQLSpace(expr, &i)
	if !consumeSQLChar(expr, &i, ')') {
		return "", false
	}
	skipSQLSpace(expr, &i)
	if i != len(expr) {
		return "", false
	}
	return strings.ToUpper(name) + "(" + quoteQualifiedIdentifier(column, dialect) + ")", true
}

// renderIndexPredicate handles the simple comparisons emitted for planner
// partial-index candidates. It parses the complete predicate and re-quotes its
// identifier; unsupported imported predicates are deliberately omitted.
func renderIndexPredicate(predicate, dialect string) (string, bool) {
	i := 0
	skipSQLSpace(predicate, &i)
	column, ok := readQualifiedIdentifier(predicate, &i)
	if !ok {
		return "", false
	}
	skipSQLSpace(predicate, &i)
	if consumeSQLWord(predicate, &i, "IS") {
		skipSQLSpace(predicate, &i)
		notNull := consumeSQLWord(predicate, &i, "NOT")
		if notNull {
			skipSQLSpace(predicate, &i)
		}
		if !consumeSQLWord(predicate, &i, "NULL") {
			return "", false
		}
		skipSQLSpace(predicate, &i)
		if i != len(predicate) {
			return "", false
		}
		op := " IS NULL"
		if notNull {
			op = " IS NOT NULL"
		}
		return quoteQualifiedIdentifier(column, dialect) + op, true
	}

	op := ""
	for _, candidate := range []string{"<=", ">=", "<>", "!=", "=", "<", ">"} {
		if strings.HasPrefix(predicate[i:], candidate) {
			op = candidate
			i += len(candidate)
			break
		}
	}
	if op == "" {
		return "", false
	}
	skipSQLSpace(predicate, &i)
	value, ok := readSQLLiteral(predicate, &i)
	if !ok {
		return "", false
	}
	skipSQLSpace(predicate, &i)
	if i != len(predicate) {
		return "", false
	}
	return quoteQualifiedIdentifier(column, dialect) + " " + op + " " + value, true
}

func readSQLLiteral(input string, i *int) (string, bool) {
	if *i >= len(input) {
		return "", false
	}
	start := *i
	if input[*i] == '\'' {
		*i++
		for *i < len(input) {
			switch input[*i] {
			case '\\':
				// Backslash quoting differs by dialect; reject it rather than
				// risk a literal becoming SQL syntax on another engine.
				return "", false
			case '\'':
				*i++
				if *i < len(input) && input[*i] == '\'' {
					*i++
					continue
				}
				return input[start:*i], true
			default:
				*i++
			}
		}
		return "", false
	}
	for *i < len(input) && (isSQLWordByte(input[*i]) || input[*i] == '.' || input[*i] == '+' || input[*i] == '-') {
		*i++
	}
	value := input[start:*i]
	if value == "" || !validNumericOrKeyword(value) {
		return "", false
	}
	return value, true
}

func validNumericOrKeyword(value string) bool {
	if strings.EqualFold(value, "NULL") || strings.EqualFold(value, "TRUE") || strings.EqualFold(value, "FALSE") {
		return true
	}
	seenDigit, seenDot, seenExponent := false, false, false
	for i, r := range value {
		switch {
		case r >= '0' && r <= '9':
			seenDigit = true
		case (r == '+' || r == '-') && (i == 0 || value[i-1] == 'e' || value[i-1] == 'E'):
		case r == '.' && !seenDot && !seenExponent:
			seenDot = true
		case (r == 'e' || r == 'E') && seenDigit && !seenExponent:
			seenExponent = true
		default:
			return false
		}
	}
	return seenDigit
}

func readQualifiedIdentifier(input string, i *int) ([]string, bool) {
	var parts []string
	for {
		part, ok := readSQLIdentifier(input, i)
		if !ok {
			return nil, false
		}
		parts = append(parts, part)
		skipSQLSpace(input, i)
		if !consumeSQLChar(input, i, '.') {
			break
		}
		skipSQLSpace(input, i)
	}
	return parts, true
}

func readSQLIdentifier(input string, i *int) (string, bool) {
	if *i >= len(input) {
		return "", false
	}
	open := input[*i]
	close := byte(0)
	switch open {
	case '"', '`':
		close = open
	case '[':
		close = ']'
	default:
		return readBareIdentifier(input, i)
	}
	*i++
	var out strings.Builder
	for *i < len(input) {
		if input[*i] != close {
			out.WriteByte(input[*i])
			*i++
			continue
		}
		*i++
		if *i < len(input) && input[*i] == close {
			out.WriteByte(close)
			*i++
			continue
		}
		return out.String(), out.Len() > 0
	}
	return "", false
}

func readBareIdentifier(input string, i *int) (string, bool) {
	start := *i
	for *i < len(input) {
		r, size := utf8.DecodeRuneInString(input[*i:])
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$') ||
			(*i == start && (unicode.IsDigit(r) || r == '$')) {
			break
		}
		*i += size
	}
	if start == *i {
		return "", false
	}
	return input[start:*i], true
}

func skipSQLSpace(input string, i *int) {
	for *i < len(input) && (input[*i] == ' ' || input[*i] == '\t' || input[*i] == '\n' || input[*i] == '\r') {
		*i++
	}
}

func consumeSQLChar(input string, i *int, want byte) bool {
	if *i < len(input) && input[*i] == want {
		*i++
		return true
	}
	return false
}

func consumeSQLWord(input string, i *int, want string) bool {
	if len(input)-*i < len(want) || !strings.EqualFold(input[*i:*i+len(want)], want) {
		return false
	}
	end := *i + len(want)
	if end < len(input) && isSQLWordByte(input[end]) {
		return false
	}
	*i = end
	return true
}

func isSQLWordByte(b byte) bool {
	return b == '_' || b == '$' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
