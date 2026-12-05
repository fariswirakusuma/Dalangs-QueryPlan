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
		'SELECT l.id, l.amount_cents FROM sales_order_lines l JOIN products p ON l.product_id = p.id WHERE p.brand_id = 4242 AND l.amount_cents = 4999'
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
