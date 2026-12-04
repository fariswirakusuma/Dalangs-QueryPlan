import { describe, expect, it } from 'vitest';
import type { CatalogTable } from '#lib/types/catalog';
import type { BatchDatabase } from '#lib/types/plan';
import { buildCatalogTree, findTable, flattenTree, qualified } from './tree';

function table(name: string, rows = 1000): CatalogTable {
	return {
		name,
		rows,
		pageSize: 8192,
		columns: [{ name: 'id', distinct: rows, indexed: true }]
	};
}

describe('buildCatalogTree', () => {
	it('groups a flat session catalog under one database and the public schema', () => {
		const tree = buildCatalogTree([table('orders'), table('customers')], undefined, 'ecommerce');

		expect(tree).toHaveLength(1);
		expect(tree[0].name).toBe('ecommerce');
		expect(tree[0].dialect).toBe('postgres');
		expect(tree[0].schemas).toHaveLength(1);
		expect(tree[0].schemas[0].name).toBe('public');
		expect(tree[0].schemas[0].tables.map((node) => node.label)).toEqual([
			'ecommerce.public.orders',
			'ecommerce.public.customers'
		]);
	});

	it('keeps every level of an explicit database federation', () => {
		const databases: BatchDatabase[] = [
			{
				name: 'oltp_pg',
				dialect: 'postgres',
				schemas: [{ name: 'public', tables: [table('orders')] }]
			},
			{
				name: 'dw_duckdb',
				dialect: 'duckdb',
				schemas: [
					{ name: 'analytics', tables: [table('orders')] },
					{ name: 'operations', tables: [table('shipments')] }
				]
			}
		];

		const tree = buildCatalogTree([], databases);

		expect(tree.map((db) => `${db.name} [${db.dialect}]`)).toEqual([
			'oltp_pg [postgres]',
			'dw_duckdb [duckdb]'
		]);
		expect(tree[1].schemas.map((schema) => schema.label)).toEqual([
			'dw_duckdb.analytics',
			'dw_duckdb.operations'
		]);
		// The same table name in two databases still has a unique qualified label.
		expect(flattenTree(tree).map((node) => node.label)).toEqual([
			'oltp_pg.public.orders',
			'dw_duckdb.analytics.orders',
			'dw_duckdb.operations.shipments'
		]);
		expect(new Set(flattenTree(tree).map((node) => node.label)).size).toBe(3);
	});

	it('quotes a segment that would otherwise make the label ambiguous', () => {
		expect(qualified('db', 'public', 'order.items')).toBe('db.public."order.items"');
		expect(qualified('db', 'public', 'orders')).toBe('db.public.orders');

		const tree = buildCatalogTree([table('order.items')], undefined, 'db');
		expect(tree[0].schemas[0].tables[0].label).toBe('db.public."order.items"');
	});

	it('finds a selection by qualified label', () => {
		const tree = buildCatalogTree([table('orders')], undefined, 'shop');
		expect(findTable(tree, 'shop.public.orders')?.table.rows).toBe(1000);
		expect(findTable(tree, 'shop.public.missing')).toBeUndefined();
		expect(findTable(tree, null)).toBeUndefined();
	});
});
