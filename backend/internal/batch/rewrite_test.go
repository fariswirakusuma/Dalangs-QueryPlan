package batch

import (
	"encoding/json"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/planner"
)

func TestBatchSummaryFlagsUnguardedUpsert(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{
		SQL: "INSERT INTO shop.public.orders (id, customer_id) VALUES (1, 2) ON CONFLICT (id) DO UPDATE SET customer_id = EXCLUDED.customer_id",
	}}})
	if len(resp.TopSummaries) != 1 {
		t.Fatalf("want one summary, got %+v", resp.TopSummaries)
	}
	summary := resp.TopSummaries[0]
	if summary.Bottleneck != planner.BottleneckUnguardedUpsert {
		t.Fatalf("bottleneck = %q, want %q", summary.Bottleneck, planner.BottleneckUnguardedUpsert)
	}
	if resp.Statements[0].Bottleneck != planner.BottleneckUnguardedUpsert {
		t.Fatalf("statement bottleneck = %q", resp.Statements[0].Bottleneck)
	}
	if b, _ := json.Marshal(summary); len(b) > MaxSummaryBytes {
		t.Fatalf("summary is %d bytes, want <= %d", len(b), MaxSummaryBytes)
	}
}

func TestBatchSummaryClassifiesUpdateInSubquery(t *testing.T) {
	resp := run(t, Request{Databases: singleShard(), Statements: []Statement{{
		SQL: "UPDATE shop.public.orders SET status = 'x' WHERE id IN (SELECT order_id FROM shop.public.items)",
	}}})
	summary := summaryFor(t, resp, 0)
	if summary.Bottleneck == "" || summary.Bottleneck == planner.BottleneckNone {
		t.Fatalf("UPDATE ... IN (SELECT) classified as %q (%q)", summary.Bottleneck, summary.BottleneckDetail)
	}
}
