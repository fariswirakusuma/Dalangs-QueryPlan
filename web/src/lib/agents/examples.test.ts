import { describe, expect, it } from 'vitest';
import { PRESET_QUERIES, exampleQuery } from './examples';

describe('example queries', () => {
	it('has a curated query for every published preset', () => {
		expect(Object.keys(PRESET_QUERIES).sort()).toEqual(['airlines', 'campus', 'ecommerce', 'warehouse']);
	});

	it('returns the preset query for a known preset', () => {
		expect(exampleQuery('airlines', { tables: [] })).toBe(PRESET_QUERIES.airlines);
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
