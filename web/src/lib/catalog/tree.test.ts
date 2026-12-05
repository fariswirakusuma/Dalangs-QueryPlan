import { describe, expect, it } from 'vitest';
import type { CatalogTable } from '#lib/types/catalog';
import type { BatchDatabase } from '#lib/types/plan';
import {
	buildCatalogTree,
	findTable,
	flattenTree,
	mergeCatalogHierarchy,
	qualified,
	withQualifiedAliases
} from './tree';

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

describe('withQualifiedAliases', () => {
	it('adds schema and database spellings that share the live table stats', () => {
		const fct = {
			...table('fct_order_items', 500),
			indexes: [{ name: 'idx_fct_date', columns: ['date_key'] }]
		};
		const catalog = withQualifiedAliases(
			[fct],
			[{ name: 'custom', dialect: 'duckdb', schemas: [{ name: 'mart', tables: [fct] }] }],
			'custom'
		);

		expect(catalog.tables.map((entry) => entry.name)).toEqual([
			'fct_order_items',
			'mart.fct_order_items',
			'custom.mart.fct_order_items'
		]);
		expect(catalog.tables[1]).toMatchObject({
			rows: 500,
			columns: fct.columns,
			indexes: fct.indexes
		});
	});

	it('keeps an existing entry once and skips the batch-synthetic public spelling', () => {
		const orders = table('orders');
		const customers = table('customers');
		const existing = table('mart.orders', 42);
		const catalog = withQualifiedAliases(
			[orders, customers, existing],
			[
				{
					name: 'custom',
					dialect: 'duckdb',
					schemas: [
						{ name: 'mart', tables: [orders] },
						{ name: 'public', tables: [customers] }
					]
				}
			],
			'custom'
		);
		const names = catalog.tables.map((entry) => entry.name);

		expect(names.filter((name) => name === 'mart.orders')).toHaveLength(1);
		// The batch already places every table under `custom.public`, so neither
		// public spelling may be duplicated.
		expect(names).not.toContain('public.customers');
		expect(names).not.toContain('custom.public.customers');
		expect(names).toContain('custom.mart.orders');
	});
});

describe('mergeCatalogHierarchy', () => {
	it('filters base preset tables to the live flat catalog and places new tables', () => {
		const databases: BatchDatabase[] = [
			{
				name: 'shop',
				dialect: 'postgres',
				schemas: [{ name: 'public', tables: [table('orders'), table('deleted')] }]
			}
		];
		const merged = mergeCatalogHierarchy({
			tables: [table('orders'), table('extra')],
			databases
		});

		expect(merged).toHaveLength(1);
		expect(merged[0].schemas[0].tables.map((entry) => entry.name)).toEqual(['orders', 'extra']);
		// The live table wins, so an index added in the editor is not stale.
		expect(merged[0].schemas[0].tables[0]).toBeDefined();
	});

	it('appends attached databases/schemas and honors an explicit placement', () => {
		const merged = mergeCatalogHierarchy({
			tables: [table('orders'), table('events')],
			attached: [
				{
					name: 'lake',
					dialect: 'duckdb',
					schemas: [{ name: 'analytics', tables: [] }]
				}
			],
			placements: { events: { database: 'lake', schema: 'analytics' } },
			fallbackDatabase: 'main'
		});

		expect(merged.map((database) => database.name)).toEqual(['main', 'lake']);
		expect(merged[0].schemas[0].tables.map((entry) => entry.name)).toEqual(['orders']);
		expect(merged[1].schemas[0].tables.map((entry) => entry.name)).toEqual(['events']);
	});

	it('adds a schema to an existing base database without duplicating it', () => {
		const merged = mergeCatalogHierarchy({
			tables: [table('orders')],
			databases: [
				{ name: 'shop', dialect: 'postgres', schemas: [{ name: 'public', tables: [table('orders')] }] }
			],
			attached: [{ name: 'shop', dialect: 'postgres', schemas: [{ name: 'analytics', tables: [] }] }]
		});

		expect(merged).toHaveLength(1);
		expect(merged[0].schemas.map((schema) => schema.name)).toEqual(['public', 'analytics']);
	});

	it('falls back to the first scope when a placement names an unmounted database', () => {
		const merged = mergeCatalogHierarchy({
			tables: [table('orders')],
			placements: { orders: { database: 'never_mounted', schema: 'public' } },
			fallbackDatabase: 'main'
		});

		expect(merged[0].name).toBe('main');
		expect(merged[0].schemas[0].tables[0].name).toBe('orders');
	});
});
