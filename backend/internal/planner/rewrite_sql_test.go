package planner

import (
	"strings"
	"testing"
)

func TestRewriteSQLCorrelatedScalar(t *testing.T) {
	sql := `SELECT o.order_id, c.email,
       (SELECT COUNT(*) FROM items oi WHERE oi.order_id = o.order_id) AS item_count
FROM orders o
JOIN customers c ON c.id = o.customer_id
WHERE o.status = 'PAID'
  AND o.order_id IN (SELECT oi2.order_id FROM items oi2 WHERE oi2.id = 5005)`
	res, err := Analyze(sql, rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	out := res.RewriteSQL
	t.Logf("rewrite:\n%s", out)
	if !strings.Contains(out, "LEFT JOIN (SELECT oi.order_id, COUNT(*) AS item_count") {
		t.Fatalf("missing pre-aggregated LEFT JOIN:\n%s", out)
	}
	if !strings.Contains(out, "GROUP BY oi.order_id") {
		t.Fatalf("missing GROUP BY:\n%s", out)
	}
	if !strings.Contains(out, "agg_item_count.order_id = o.order_id") {
		t.Fatalf("missing join key:\n%s", out)
	}
	if !strings.Contains(out, "agg_item_count.item_count AS item_count") {
		t.Fatalf("scalar was not replaced:\n%s", out)
	}
}

func TestRewriteSQLRepeatedCTE(t *testing.T) {
	sql := `WITH active_orders AS (
  SELECT order_id, total_cents FROM orders WHERE status = 'PAID'
)
SELECT order_id, total_cents FROM active_orders
WHERE total_cents > (SELECT AVG(total_cents) FROM active_orders)`
	res, err := Analyze(sql, rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if !strings.Contains(res.RewriteSQL, "AS MATERIALIZED (") {
		t.Fatalf("CTE was not materialised:\n%s", res.RewriteSQL)
	}
}

func TestRewriteSQLPrunesUnusedJoin(t *testing.T) {
	res, err := Analyze(`SELECT a.id FROM a JOIN b ON b.id = a.k JOIN c ON c.id = b.k`,
		chainCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	out := res.RewriteSQL
	if strings.Contains(out, "JOIN c") {
		t.Fatalf("prunable join c was kept:\n%s", out)
	}
	if !strings.Contains(out, "JOIN b") {
		t.Fatalf("used join b was removed:\n%s", out)
	}
}

func TestRewriteSQLSemiJoinIN(t *testing.T) {
	sql := `SELECT o.id FROM orders o WHERE o.id IN (SELECT i.order_id FROM items i WHERE i.id = 5005)`
	res, err := Analyze(sql, rewriteCatalog(), DefaultOptions())
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	out := res.RewriteSQL
	if strings.Contains(out, "o.id IN (SELECT") {
		t.Fatalf("IN subquery was not rewritten:\n%s", out)
	}
	if !strings.Contains(out, "JOIN (SELECT DISTINCT i.order_id FROM items i WHERE i.id = 5005) AS semi_1") {
		t.Fatalf("missing semi join:\n%s", out)
	}
	if !strings.Contains(out, "semi_1.order_id = o.id") {
		t.Fatalf("missing semi join key:\n%s", out)
	}
}

func TestRewriteWriteSQLGuardsUpsert(t *testing.T) {
	sql := `INSERT INTO order_items (order_item_id, quantity) VALUES (1, 2)
ON CONFLICT (order_item_id) DO UPDATE SET quantity = EXCLUDED.quantity`
	out := RewriteWriteSQL(sql)
	if !strings.Contains(out, "WHERE order_items.quantity IS DISTINCT FROM EXCLUDED.quantity") {
		t.Fatalf("guard missing:\n%s", out)
	}
	if RewriteWriteSQL(out) != "" {
		t.Fatal("a guarded upsert was rewritten again")
	}
}
