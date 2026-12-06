import { describe, expect, it } from 'vitest';
import type { Preset } from '#lib/types/catalog';
import duckdbMesh from '../../../static/presets/duckdb_20db_800tables.json';
import { CatalogStore } from './catalogStore.svelte';

function store(): CatalogStore {
	const catalog = new CatalogStore();
	catalog.adopt({
		tables: [
			{ name: 'orders', rows: 1000, columns: [{ name: 'id', indexed: true }], indexes: [] }
		]
	});
	return catalog;
}

describe('CatalogStore federated preset loading', () => {
	it('flattens a preset that publishes databases without a duplicate tables array', () => {
		const catalog = new CatalogStore();
		catalog.presets = [duckdbMesh as unknown as Preset];

		expect(catalog.selectPreset('duckdb_20db_800tables')).toBe(true);
		expect(catalog.catalog.tables).toHaveLength(800);
		expect(catalog.dialect).toBe('duckdb');
	});
});

describe('CatalogStore index resolution', () => {
	it('attaches an index reported as schema.table to the bare table', () => {
		const catalog = store();
		const index = {
			name: 'idx_orders_customer',
			table: 'shop.public.orders',
			columns: ['customer_id'],
			include: ['status'],
			covering: true
		};

		expect(catalog.addIndex('shop.public.orders', index)).toBe(true);
		expect(catalog.hasIndex('orders', 'idx_orders_customer')).toBe(true);
		const attached = catalog.catalog.tables[0].indexes?.[0];
		expect(attached).toMatchObject({ table: 'orders', include: ['status'], covering: true });
	});

	it('reports a failed attachment instead of silently no-op-ing', () => {
		const catalog = store();
		expect(catalog.addIndex('ghost.widgets', { name: 'idx_x', columns: ['id'] })).toBe(false);
		expect(catalog.deleteIndex('orders', 'idx_missing')).toBe(false);
	});

	it('deletes by either the qualified or the bare table name', () => {
		const catalog = store();
		catalog.addIndex('orders', { name: 'idx_orders_id', columns: ['id'] });
		expect(catalog.deleteIndex('shop.public.orders', 'idx_orders_id')).toBe(true);
		expect(catalog.hasIndex('orders', 'idx_orders_id')).toBe(false);
	});
});
