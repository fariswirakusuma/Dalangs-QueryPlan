package rpc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestComputePlanProjectsCorrelatedSubqueryRewrite(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "rw-1",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			"sql":     "SELECT o.id, (SELECT COUNT(*) FROM customers c WHERE c.id = o.customer_id) AS n FROM orders o",
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Before struct {
			Total float64 `json:"total"`
		} `json:"before"`
		After struct {
			Total float64 `json:"total"`
		} `json:"after"`
		DeltaPercent   float64 `json:"deltaPercent"`
		BottleneckKind string  `json:"bottleneck_kind"`
		RewriteSQL     string  `json:"rewrite_sql"`
		RewriteOptions []struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
			SQL   string `json:"sql"`
		} `json:"rewrite_options"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result shape: %v", err)
	}
	if out.BottleneckKind != "CORRELATED_SUBQUERY" {
		t.Fatalf("bottleneck = %q, want CORRELATED_SUBQUERY", out.BottleneckKind)
	}
	if !(out.After.Total < out.Before.Total) || out.DeltaPercent <= 0 {
		t.Fatalf("rewrite projection missing: before=%.2f after=%.2f delta=%.4f",
			out.Before.Total, out.After.Total, out.DeltaPercent)
	}
	if !strings.Contains(out.RewriteSQL, "LEFT JOIN") || !strings.Contains(out.RewriteSQL, "GROUP BY") {
		t.Fatalf("deterministic rewrite missing:\n%s", out.RewriteSQL)
	}
	if len(out.RewriteOptions) != 2 || out.RewriteOptions[0].Kind != "safe" || out.RewriteOptions[1].Kind != "advanced" {
		t.Fatalf("safe/advanced options missing: %+v", out.RewriteOptions)
	}
	t.Logf("before=%.2f after=%.2f delta=%.2f%%", out.Before.Total, out.After.Total, out.DeltaPercent)
}

func TestComputePlanClassifiesUnguardedUpsert(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "rw-2",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			"sql":     "INSERT INTO orders (id, customer_id) VALUES (1, 2) ON CONFLICT (id) DO UPDATE SET customer_id = EXCLUDED.customer_id",
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		BottleneckKind string `json:"bottleneck_kind"`
		RewriteOptions []struct {
			Kind string `json:"kind"`
			SQL  string `json:"sql"`
		} `json:"rewrite_options"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result shape: %v", err)
	}
	if out.BottleneckKind != "UNGUARDED_UPSERT" {
		t.Fatalf("bottleneck = %q, want UNGUARDED_UPSERT", out.BottleneckKind)
	}
	if len(out.RewriteOptions) != 2 || !strings.Contains(out.RewriteOptions[0].SQL, "IS DISTINCT FROM EXCLUDED") {
		t.Fatalf("upsert rewrite options missing: %+v", out.RewriteOptions)
	}
}
