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
		"SELECT e.id, e.grade, c.code FROM enrollments e JOIN courses c ON e.course_id = c.id JOIN students s ON e.student_id = s.id WHERE e.course_id = 4242 AND e.enrolled_at >= '2026-01-01';",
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
	pg_enterprise_multi_query: `SELECT o.order_id, c.email, o.total_cents, s.carrier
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
WHERE o.status = 'PAID' AND c.country = 'US' AND cat.name = 'Electronics' AND s.status = 'DELIVERED';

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

SELECT m.country, cat.name AS category, COUNT(*) AS line_items, SUM(oi.quantity * oi.unit_price) AS gross_cents
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.order_date >= '2026-01-01' AND w.region = 'EU'
GROUP BY m.country, cat.name
ORDER BY gross_cents DESC;

SELECT order_id, customer_id, status, total_cents FROM orders WHERE order_id = 918273641;

SELECT order_item_id, quantity, unit_price FROM order_items WHERE order_id = 4815162342 AND product_id = 7391;

SELECT customer_id, full_name, country FROM customers WHERE email = 'ada@example.com';

SELECT cat.name AS category, m.country, SUM(oi.quantity * oi.unit_price) AS gross_cents
FROM order_items oi
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN orders o ON oi.order_id = o.order_id
JOIN merchants m ON o.merchant_id = m.merchant_id
WHERE o.status = 'PAID'
GROUP BY cat.name, m.country
ORDER BY gross_cents DESC;

SELECT o.order_id, o.order_date, o.total_cents, c.email
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
WHERE YEAR(o.order_date) = 2026 AND o.status = 'PAID';

SELECT c.customer_id, c.email, c.country FROM customers c WHERE LOWER(c.email) = 'ada@example.com' AND c.country = 'AU';

SELECT s.carrier, w.region, m.country, COUNT(*) AS shipments, SUM(o.total_cents) AS booked_cents
FROM shipments s
JOIN orders o ON s.order_id = o.order_id
JOIN warehouses w ON s.warehouse_id = w.warehouse_id
JOIN merchants m ON o.merchant_id = m.merchant_id
WHERE s.status = 'DELIVERED' AND s.delivered_at >= '2026-01-01'
GROUP BY s.carrier, w.region, m.country
ORDER BY booked_cents DESC;

SELECT pr.code, m.name AS merchant_name, p.category_id, SUM(oi.quantity) AS units, SUM(oi.discount_cents) AS discount_cents
FROM promotions pr
JOIN orders o ON o.promotion_id = pr.promotion_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
WHERE pr.ends_at >= '2026-01-01'
GROUP BY pr.code, m.name, p.category_id
ORDER BY discount_cents DESC;

SELECT w.name AS warehouse, COUNT(*) AS lines, SUM(oi.quantity) AS units
FROM warehouses w
JOIN order_items oi ON oi.warehouse_id = w.warehouse_id
JOIN products p ON oi.product_id = p.product_id
JOIN orders o ON oi.order_id = o.order_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'PAID' AND s.status = 'SHIPPED'
GROUP BY w.name
ORDER BY units DESC;`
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
