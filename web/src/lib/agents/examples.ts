// Example queries, one per published catalog.
//
// The default SQL used to be hardcoded for the e-commerce preset, so switching
// the preset (or parsing a DDL/CSV catalog) left a query that referenced tables
// the current catalog no longer had. Every example now belongs to its catalog,
// and a parsed catalog gets a query that is valid by construction.

import type { Catalog } from '#lib/types/catalog';

/** Chosen to hit an unindexed, selective column so the projection is visible. */
export const PRESET_QUERIES: Record<string, string> = {
	ecommerce:
		"SELECT o.id, o.total_cents FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.total_cents = 4999",
	pg_enrollment_oltp:
		"SELECT e.id, e.grade, c.code, s.campus_id FROM enrollments e JOIN courses c ON e.course_id = c.id JOIN students s ON e.student_id = s.id WHERE e.course_id = 4242 AND e.enrolled_at >= '2026-01-01';",
	pg_point_lookup: 'SELECT id, total_cents FROM orders WHERE id = 918273;',
	mysql_inventory_innodb:
		"SELECT `l`.`id`, `l`.`sku_id`, `p`.`sku` FROM `order_lines` `l` JOIN `products` `p` ON `l`.`sku_id` = `p`.`id` WHERE `l`.`sku_id` = 99123 AND `l`.`created_at` >= '2026-01-01';",
	duckdb_event_warehouse:
		"SELECT d.year, c.region, COUNT(DISTINCT f.order_id) AS total_orders, SUM(f.quantity * p.unit_price) AS gross_amount FROM fct_order_items f JOIN dim_date d ON f.date_key = d.date_key JOIN dim_customer c ON f.customer_id = c.customer_id JOIN dim_product p ON f.product_id = p.product_id WHERE d.year = 2026 GROUP BY d.year, c.region ORDER BY gross_amount DESC;",
	sqlite_sensor_log:
		"SELECT id, value, recorded_at FROM sensor_readings WHERE status = 'warning';",
	tsql_orders_year:
		"SELECT [id], [customer_id], [total_cents] FROM [orders] WHERE YEAR([order_date]) = 2026 AND [status] = 'OPEN';",
	warehouse:
		'SELECT l.id, l.amount_cents FROM sales_order_lines l JOIN products p ON l.product_id = p.id WHERE p.brand_id = 4242 AND l.amount_cents = 4999',
	duckdb_20db_800tables: `SELECT a.id, b.tenant_id, l.amount FROM dw00.main.dw00_t00 a JOIN dw01.main.dw01_t00 b ON b.id = a.tenant_id JOIN dw02.main.dw02_t00 c ON c.id = b.tenant_id JOIN dw03.main.dw03_t00 d ON d.id = c.tenant_id JOIN dw04.main.dw04_t00 e ON e.id = d.tenant_id JOIN dw05.main.dw05_t00 f ON f.id = e.tenant_id JOIN dw06.main.dw06_t00 g ON g.id = f.tenant_id JOIN dw07.main.dw07_t00 h ON h.id = g.tenant_id JOIN dw08.main.dw08_t00 i ON i.id = h.tenant_id JOIN dw09.main.dw09_t00 j ON j.id = i.tenant_id JOIN dw10.main.dw10_t00 k ON k.id = j.tenant_id JOIN dw11.main.dw11_t00 l ON l.id = k.tenant_id WHERE a.tenant_id = 4242;
SELECT a.id, j.region FROM dw10.main.dw10_t01 a JOIN dw11.main.dw11_t01 b ON b.id = a.tenant_id JOIN dw12.main.dw12_t01 c ON c.id = b.tenant_id JOIN dw13.main.dw13_t01 d ON d.id = c.tenant_id JOIN dw14.main.dw14_t01 e ON e.id = d.tenant_id JOIN dw15.main.dw15_t01 f ON f.id = e.tenant_id JOIN dw16.main.dw16_t01 g ON g.id = f.tenant_id JOIN dw17.main.dw17_t01 h ON h.id = g.tenant_id JOIN dw18.main.dw18_t01 i ON i.id = h.tenant_id JOIN dw19.main.dw19_t01 j ON j.id = i.tenant_id WHERE j.status = 'active';
SELECT a.region, COUNT(*) AS hits, SUM(h.amount) AS gross FROM dw02.main.dw02_t02 a JOIN dw03.main.dw03_t02 b ON b.id = a.tenant_id JOIN dw04.main.dw04_t02 c ON c.id = b.tenant_id JOIN dw05.main.dw05_t02 d ON d.id = c.tenant_id JOIN dw06.main.dw06_t02 e ON e.id = d.tenant_id JOIN dw07.main.dw07_t02 f ON f.id = e.tenant_id JOIN dw08.main.dw08_t02 g ON g.id = f.tenant_id JOIN dw09.main.dw09_t02 h ON h.id = g.tenant_id GROUP BY a.region ORDER BY gross DESC;
SELECT id, amount FROM dw03.main.dw03_t07 WHERE id = 918273;
SELECT id, tenant_id, amount FROM dw05.main.dw05_t12 WHERE tenant_id = 777;
SELECT a.region, COUNT(*) AS hits, SUM(f.amount) AS gross FROM dw12.main.dw12_t03 a JOIN dw13.main.dw13_t03 b ON b.id = a.tenant_id JOIN dw14.main.dw14_t03 c ON c.id = b.tenant_id JOIN dw15.main.dw15_t03 d ON d.id = c.tenant_id JOIN dw16.main.dw16_t03 e ON e.id = d.tenant_id JOIN dw17.main.dw17_t03 f ON f.id = e.tenant_id GROUP BY a.region ORDER BY hits DESC;
SELECT a.id, e.amount FROM dw00.main.dw00_t04 a JOIN dw01.main.dw01_t04 b ON b.id = a.tenant_id JOIN dw02.main.dw02_t04 c ON c.id = b.tenant_id JOIN dw03.main.dw03_t04 d ON d.id = c.tenant_id JOIN dw04.main.dw04_t04 e ON e.id = d.tenant_id WHERE YEAR(a.created_at) = 2026;
SELECT a.id, d.status FROM dw06.main.dw06_t05 a JOIN dw07.main.dw07_t05 b ON b.id = a.tenant_id JOIN dw08.main.dw08_t05 c ON c.id = b.tenant_id JOIN dw09.main.dw09_t05 d ON d.id = c.tenant_id WHERE LOWER(a.status) = 'active';
SELECT a.id, i.region FROM dw09.main.dw09_t06 a JOIN dw10.main.dw10_t06 b ON b.id = a.tenant_id JOIN dw11.main.dw11_t06 c ON c.id = b.tenant_id JOIN dw12.main.dw12_t06 d ON d.id = c.tenant_id JOIN dw13.main.dw13_t06 e ON e.id = d.tenant_id JOIN dw14.main.dw14_t06 f ON f.id = e.tenant_id JOIN dw15.main.dw15_t06 g ON g.id = f.tenant_id JOIN dw16.main.dw16_t06 h ON h.id = g.tenant_id JOIN dw17.main.dw17_t06 i ON i.id = h.tenant_id WHERE i.status = 'active';
SELECT a.region, COUNT(*) AS hits, SUM(g.amount) AS gross FROM dw04.main.dw04_t07 a JOIN dw05.main.dw05_t07 b ON b.id = a.tenant_id JOIN dw06.main.dw06_t07 c ON c.id = b.tenant_id JOIN dw07.main.dw07_t07 d ON d.id = c.tenant_id JOIN dw08.main.dw08_t07 e ON e.id = d.tenant_id JOIN dw09.main.dw09_t07 f ON f.id = e.tenant_id JOIN dw10.main.dw10_t07 g ON g.id = f.tenant_id GROUP BY a.region ORDER BY gross DESC;
SELECT a.id, j.tenant_id FROM dw05.main.dw05_t08 a JOIN dw06.main.dw06_t08 b ON b.id = a.tenant_id JOIN dw07.main.dw07_t08 c ON c.id = b.tenant_id JOIN dw08.main.dw08_t08 d ON d.id = c.tenant_id JOIN dw09.main.dw09_t08 e ON e.id = d.tenant_id JOIN dw10.main.dw10_t08 f ON f.id = e.tenant_id JOIN dw11.main.dw11_t08 g ON g.id = f.tenant_id JOIN dw12.main.dw12_t08 h ON h.id = g.tenant_id JOIN dw13.main.dw13_t08 i ON i.id = h.tenant_id JOIN dw14.main.dw14_t08 j ON j.id = i.tenant_id WHERE a.tenant_id = 2026;
SELECT a.region, COUNT(*) AS hits, SUM(h.amount) AS gross FROM dw11.main.dw11_t09 a JOIN dw12.main.dw12_t09 b ON b.id = a.tenant_id JOIN dw13.main.dw13_t09 c ON c.id = b.tenant_id JOIN dw14.main.dw14_t09 d ON d.id = c.tenant_id JOIN dw15.main.dw15_t09 e ON e.id = d.tenant_id JOIN dw16.main.dw16_t09 f ON f.id = e.tenant_id JOIN dw17.main.dw17_t09 g ON g.id = f.tenant_id JOIN dw18.main.dw18_t09 h ON h.id = g.tenant_id GROUP BY a.region ORDER BY gross DESC;`,
	pg_antipattern_rewrites: `-- 1 · CORRELATED_SUBQUERY: correlated scalar + IN (SELECT ...)
SELECT o.order_id, c.email,
       (SELECT COUNT(*) FROM order_items oi WHERE oi.order_id = o.order_id) AS item_count
FROM orders o
JOIN customers c ON c.customer_id = o.customer_id
WHERE o.status = 'PAID'
  AND o.order_id IN (SELECT oi2.order_id FROM order_items oi2 WHERE oi2.product_id = 5005);

-- 2 · REDUNDANT_JOIN: 10-table join, five joined tables never referenced
SELECT o.order_id, o.total_cents, c.email, s.carrier
FROM orders o
JOIN customers c ON c.customer_id = o.customer_id
JOIN addresses a ON a.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'PAID' AND c.country = 'US';

-- 3 · REPEATED_SUBQUERY_SCAN: the same CTE is scanned by the outer query and AVG()
WITH active_orders AS (
  SELECT order_id, total_cents FROM orders WHERE status = 'PAID'
)
SELECT order_id, total_cents
FROM active_orders
WHERE total_cents > (SELECT AVG(total_cents) FROM active_orders);

-- 4 · UNGUARDED_UPSERT: ON CONFLICT DO UPDATE without IS DISTINCT FROM
INSERT INTO order_items (order_item_id, order_id, product_id, quantity, unit_price, discount_cents)
VALUES (991, 5001, 2002, 2, 49.99, 0)
ON CONFLICT (order_item_id) DO UPDATE
SET quantity = EXCLUDED.quantity,
    unit_price = EXCLUDED.unit_price,
    discount_cents = EXCLUDED.discount_cents;`,
	pg_enterprise_multi_query: `-- 10-table join + correlated scalar subquery + IN (SELECT ...)
SELECT o.order_id, c.email, o.total_cents, s.carrier,
       (SELECT COUNT(*) FROM order_items oi2 WHERE oi2.order_id = o.order_id) AS item_count
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN addresses a ON a.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'PAID' AND c.country = 'US' AND cat.name = 'Electronics'
  AND o.order_id IN (SELECT oi3.order_id FROM order_items oi3 WHERE oi3.product_id = 5005);

-- 9-table join with a promotion filter
SELECT o.order_id, o.total_cents, c.email, pr.code, s.carrier
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'SHIPPED' AND pr.discount_pct >= 25;

-- CTE + window function + scalar subquery
WITH recent AS (
  SELECT order_id, customer_id, total_cents, order_date
  FROM orders WHERE order_date >= '2026-01-01'
)
SELECT r.order_id, c.email, r.total_cents,
       ROW_NUMBER() OVER (PARTITION BY c.country ORDER BY r.total_cents DESC) AS rn
FROM recent r
JOIN customers c ON c.customer_id = r.customer_id
WHERE r.total_cents > (SELECT AVG(total_cents) FROM orders);

-- EXISTS subquery
SELECT o.order_id, o.total_cents
FROM orders o
WHERE EXISTS (SELECT 1 FROM shipments s WHERE s.order_id = o.order_id AND s.status = 'DELIVERED')
  AND o.status = 'PAID';

-- update -> select: UPDATE with a nested IN subquery, then read it back
UPDATE orders SET status = 'PAID'
WHERE order_id IN (SELECT order_id FROM order_items WHERE product_id = 5005);
SELECT o.order_id, o.status, o.total_cents,
       (SELECT COUNT(*) FROM shipments s WHERE s.order_id = o.order_id) AS shipment_count
FROM orders o
WHERE o.order_id IN (SELECT order_id FROM order_items WHERE product_id = 5005);

-- delete -> insert -> insert: nested DELETE, INSERT ... SELECT, ON CONFLICT
DELETE FROM order_items WHERE order_id IN (SELECT order_id FROM orders WHERE status = 'CANCELLED');
INSERT INTO shipments (shipment_id, order_id, warehouse_id, carrier, shipped_at, delivered_at, status)
SELECT 9100 + order_id, order_id, 7, 'DHL', '2026-01-02', '2026-01-05', 'DELIVERED'
FROM orders WHERE order_id = 1001;
INSERT INTO shipments (shipment_id, order_id, warehouse_id, carrier, shipped_at, delivered_at, status)
VALUES (9200, 1002, 7, 'DHL', '2026-01-02', '2026-01-05', 'DELIVERED')
ON CONFLICT (shipment_id) DO UPDATE SET status = 'DELIVERED';

-- create view with a nested select -> select from the view with a scalar subquery
CREATE VIEW v_active_orders AS
SELECT o.order_id, c.email,
       (SELECT COUNT(*) FROM order_items oi WHERE oi.order_id = o.order_id) AS items
FROM orders o
JOIN customers c ON c.customer_id = o.customer_id
WHERE o.status = 'PAID';
SELECT v.order_id, v.email, v.items
FROM v_active_orders v
WHERE v.items > (SELECT AVG(items) FROM v_active_orders);

-- HAVING + UNION ALL
SELECT m.country, cat.name AS category, SUM(oi.quantity * oi.unit_price) AS gross
FROM orders o
JOIN merchants m ON m.merchant_id = o.merchant_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON p.product_id = oi.product_id
JOIN categories cat ON cat.category_id = p.category_id
GROUP BY m.country, cat.name
HAVING SUM(oi.quantity * oi.unit_price) > 100000
UNION ALL
SELECT 'TOTAL', 'ALL', SUM(oi.quantity * oi.unit_price) FROM order_items oi;`
};

const IDENTIFIER = /^[A-Za-z_][A-Za-z0-9_$]*$/;

function quote(name: string): string {
	return IDENTIFIER.test(name) ? name : `"${name.replaceAll('"', '""')}"`;
}

/**
 * The sample query for a catalog: the curated one for a published preset,
 * otherwise a bare scan of the first parsed table (always in the catalog).
 */
export function exampleQuery(presetName: string, catalog: Catalog): string {
	const curated = PRESET_QUERIES[presetName];
	if (curated) return curated;
	const table = catalog.tables[0];
	return table ? `SELECT * FROM ${quote(table.name)}` : 'SELECT 1';
}
