// Example queries, one per published catalog.
//
// The default SQL used to be hardcoded for the e-commerce preset, so switching
// the preset (or parsing a DDL/CSV catalog) left a query that referenced tables
// the current catalog no longer had. Every example now belongs to its catalog,
// and a parsed catalog gets a query that is valid by construction.

import type { Catalog } from '#lib/contracts/rpc';

/** Chosen to hit an unindexed, selective column so the projection is visible. */
export const PRESET_QUERIES: Record<string, string> = {
	ecommerce:
		"SELECT o.id, o.total_cents FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.total_cents = 4999",
	airlines:
		'SELECT b.id, b.fare_class FROM bookings b JOIN flights f ON b.flight_id = f.id WHERE f.aircraft_id = 77 AND b.passenger_id = 123456',
	campus:
		'SELECT e.id, e.grade FROM enrollments e JOIN courses c ON e.course_id = c.id WHERE e.course_id = 4242',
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
