import { describe, expect, it } from 'vitest';
import network from '../../../static/dalangs_network.json';
import { PRESET_QUERIES, exampleQuery } from './examples';

describe('example queries', () => {
	it('has a curated query for every published preset', () => {
		expect(Object.keys(PRESET_QUERIES).sort()).toEqual([
			'duckdb_20db_800tables',
			'duckdb_event_warehouse',
			'ecommerce',
			'mysql_inventory_innodb',
			'pg_antipattern_rewrites',
			'pg_enrollment_oltp',
			'pg_enterprise_multi_query',
			'pg_point_lookup',
			'sqlite_sensor_log',
			'tsql_orders_year',
			'warehouse'
		]);
	});

	it('accepts every curated preset in the front-agent input schema', () => {
		const front = network.tools.find((tool) => tool.name === network.front_agent) as
			| { input_schema?: { properties?: { catalog_preset?: { enum?: string[] } } } }
			| undefined;
		const allowed = new Set(front?.input_schema?.properties?.catalog_preset?.enum ?? []);

		expect(allowed.size).toBeGreaterThan(0);
		for (const preset of Object.keys(PRESET_QUERIES)) {
			expect(allowed.has(preset), `${preset} is missing from catalog_preset`).toBe(true);
		}
	});

	it('returns the preset query for a known preset', () => {
		expect(exampleQuery('pg_enrollment_oltp', { tables: [] })).toBe(PRESET_QUERIES.pg_enrollment_oltp);
	});

	it('scans the first parsed table for an unknown preset', () => {
		expect(exampleQuery('custom', { tables: [{ name: 'events', rows: 3, columns: [] }] })).toBe('SELECT * FROM events');
	});

	it('quotes a table name that is not a bare identifier', () => {
		expect(exampleQuery('custom', { tables: [{ name: 'order items', rows: 3, columns: [] }] })).toBe(
			'SELECT * FROM "order items"'
		);
	});

	it('falls back to a valid statement for an empty catalog', () => {
		expect(exampleQuery('custom', { tables: [] })).toBe('SELECT 1');
	});
});
