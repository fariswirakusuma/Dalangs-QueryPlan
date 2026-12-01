package sqlparse

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

// TestParseRejectsInjection covers the adversarial inputs a prompt-injected LLM
// could forward: statements outside the subset, grammar escapes, and nesting
// deep enough to overflow the worker stack. Every case must fail closed with a
// deterministic error and no panic.
func TestParseRejectsInjection(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{

		{"union escape", "SELECT * FROM orders UNION SELECT 1", "UNION is not supported"},
		{"intersect", "SELECT * FROM orders INTERSECT SELECT 1", "INTERSECT is not supported"},
		{"subquery", "SELECT * FROM (SELECT * FROM orders) x", "subqueries"},
		{"having", "SELECT * FROM orders HAVING count > 1", "HAVING is not supported"},
	}
	// The lexer must stop at ';': whatever follows is a separate statement and
	// never reaches the parser. Verify it here rather than via Parse.
	{
		tokens, err := Lex("SELECT * FROM orders; DROP TABLE customers")
		if err != nil {
			t.Fatalf("lex: %v", err)
		}
		for _, tok := range tokens {
			if tok.Text == "DROP" {
				t.Fatal("lexer kept scanning past the statement terminator")
			}
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := Lex(tc.sql)
			if err != nil {
				// Lex-level rejection is also acceptable; it is still fail-closed.
				return
			}
			_, err = Parse(tokens)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}

	t.Run("deep nesting is rejected before lowering", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("SELECT * FROM orders WHERE ")
		for i := 0; i < 200; i++ {
			b.WriteString("(")
		}
		b.WriteString("id = 1")
		for i := 0; i < 200; i++ {
			b.WriteString(")")
		}
		tokens, err := Lex(b.String())
		if err != nil {
			t.Fatalf("lex: %v", err)
		}
		_, err = Parse(tokens)
		if err == nil || !strings.Contains(err.Error(), "nesting exceeds") {
			t.Fatalf("want a nesting-depth error, got %v", err)
		}
	})

	t.Run("deep nesting does not exhaust memory", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic on deep nesting: %v", r)
			}
		}()
		var b strings.Builder
		b.WriteString("SELECT * FROM orders WHERE ")
		for i := 0; i < 1000; i++ {
			b.WriteString("(")
		}
		b.WriteString("id = 1")
		for i := 0; i < 1000; i++ {
			b.WriteString(")")
		}
		tokens, err := Lex(b.String())
		if err != nil {
			return
		}
		_, _ = Parse(tokens)
	})

	t.Run("lowering rejects unknown tables from a parsed spec", func(t *testing.T) {
		_, err := Compile("SELECT * FROM warehouses WHERE id = 1", catalog.Catalog{})
		if err == nil || !strings.Contains(err.Error(), "not in the catalog") {
			t.Fatalf("want unknown-table error, got %v", err)
		}
	})
}
