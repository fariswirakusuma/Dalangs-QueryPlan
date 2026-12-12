package sqlparse

import (
	"strings"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func lowerTestCatalog() catalog.Catalog {
	return catalog.Catalog{Tables: []catalog.Table{{
		Name: "users", Rows: 10_000, PageSize: 8192,
		Columns: []catalog.Column{
			{Name: "id", Distinct: 10_000},
			{Name: "email", Distinct: 9_000},
			{Name: "status", Distinct: 5},
			{Name: "created_at", Distinct: 9_000},
			{Name: "order_date", Distinct: 400},
		},
	}}}
}

func TestAggregateArgumentCapturesEveryColumn(t *testing.T) {
	tokens, err := Lex(`SELECT SUM(o.amount * c.weight) FROM orders o JOIN customers c ON c.id = o.customer_id`)
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	stmt, err := ParseQuery(tokens)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(stmt.Aggregates) != 1 {
		t.Fatalf("aggregates = %d, want 1", len(stmt.Aggregates))
	}
	got := map[string]bool{}
	for _, col := range stmt.Aggregates[0].Columns {
		got[col.Table+"."+col.Name] = true
	}
	for _, want := range []string{"o.amount", "c.weight"} {
		if !got[want] {
			t.Fatalf("aggregate columns %v missing %q", got, want)
		}
	}
}

func lowerQuery(t *testing.T, sql string) cost.PlanSpec {
	t.Helper()
	tokens, err := Lex(sql)
	if err != nil {
		t.Fatalf("lex: %v", err)
	}
	stmt, err := ParseQuery(tokens)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	spec, err := LowerBlock(stmt, lowerTestCatalog())
	if err != nil {
		t.Fatalf("lower: %v", err)
	}
	return spec
}

func findPredicate(t *testing.T, spec cost.PlanSpec, column string) cost.PredicateSpec {
	t.Helper()
	for _, pred := range spec.Predicates {
		if strings.EqualFold(pred.Column, column) {
			return pred
		}
	}
	t.Fatalf("predicate on %q missing: %+v", column, spec.Predicates)
	return cost.PredicateSpec{}
}

func TestLowerBlockPopulatesTypedPredicatesOrderAndProjection(t *testing.T) {
	spec := lowerQuery(t,
		`SELECT id FROM users WHERE LOWER(email) = 'a@b' AND status = 'ok' ORDER BY created_at DESC`)

	if len(spec.Predicates) != 2 {
		t.Fatalf("predicates = %+v, want two conjuncts", spec.Predicates)
	}
	lowered := findPredicate(t, spec, "email")
	if lowered.Sargability != cost.NonSargableFunc || lowered.Expr != "LOWER(email)" {
		t.Fatalf("function predicate metadata lost: %+v", lowered)
	}
	status := findPredicate(t, spec, "status")
	if status.Sargability != cost.SargableEQ || status.Value != "'ok'" {
		t.Fatalf("equality predicate metadata lost: %+v", status)
	}

	if len(spec.OrderBy) != 1 || !strings.EqualFold(spec.OrderBy[0].Column, "created_at") || !spec.OrderBy[0].Desc {
		t.Fatalf("ORDER BY not lowered: %+v", spec.OrderBy)
	}

	var projected []string
	for _, p := range spec.Projection {
		if strings.EqualFold(p.Table, "users") {
			projected = p.Columns
		}
	}
	for _, want := range []string{"id", "email", "status", "created_at"} {
		found := false
		for _, col := range projected {
			if strings.EqualFold(col, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("projection %v is missing %q", projected, want)
		}
	}
}

func TestLowerBlockExtractPredicateKeepsFieldAndColumn(t *testing.T) {
	spec := lowerQuery(t, `SELECT id FROM users WHERE EXTRACT(YEAR FROM order_date) = 2024`)
	pred := findPredicate(t, spec, "order_date")
	if pred.Sargability != cost.NonSargableFunc {
		t.Fatalf("EXTRACT must be non-sargable: %+v", pred)
	}
	if pred.Expr != "EXTRACT(YEAR FROM order_date)" {
		t.Fatalf("expression = %q, want the full EXTRACT call", pred.Expr)
	}
}

func TestLowerBlockPopulatesGroupBy(t *testing.T) {
	spec := lowerQuery(t, `SELECT status, COUNT(*) FROM users GROUP BY status ORDER BY status`)
	if len(spec.GroupBy) != 1 || !strings.EqualFold(spec.GroupBy[0].Column, "status") {
		t.Fatalf("GROUP BY not lowered: %+v", spec.GroupBy)
	}
	if len(spec.OrderBy) != 1 || !strings.EqualFold(spec.OrderBy[0].Column, "status") {
		t.Fatalf("ORDER BY not lowered: %+v", spec.OrderBy)
	}
}
