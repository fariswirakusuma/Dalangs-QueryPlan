import { describe, expect, it } from 'vitest';
import type { Catalog } from '#lib/types/catalog';
import type { BatchDatabase } from '#lib/types/plan';
import { buildSchemaSql } from './schema';

const flat: Catalog = {
	tables: [
		{
			name: 'orders',
			rows: 1_000,
			columns: [
				{ name: 'id', type: 'integer' },
				{ name: 'customer_id' },
				{ name: 'created_at', type: 'timestamptz' }
			],
			indexes: [
				{ name: 'idx_orders_customer', columns: ['customer_id'] },
				{ name: 'pk_orders', columns: ['id'], unique: true }
			]
		}
	]
};

const databases: BatchDatabase[] = [
	{
		name: 'oltp_pg',
		dialect: 'postgres',
		schemas: [{ name: 'sales', tables: [{ name: 'orders', rows: 10, columns: [{ name: 'id', type: 'bigint' }] }] }]
	},
	{
		name: 'dw_duckdb',
		dialect: 'duckdb',
		schemas: [
			{
				name: 'analytics',
				tables: [
					{
						name: 'sales_order_lines',
						rows: 10,
						columns: [{ name: 'amount_cents' }],
						indexes: [{ name: 'idx_lines_order', columns: ['order_id'] }]
					}
				]
			}
		]
	},
	{
		name: 'parquet_lake',
		dialect: 'duckdb',
		schemas: [{ name: 'raw', tables: [{ name: 'web_events', rows: 10, columns: [{ name: 'event' }] }] }]
	}
];

describe('buildSchemaSql', () => {
	it('emits database, schema, table and index DDL from the flat catalog', () => {
		const sql = buildSchemaSql({
			catalog: flat,
			databaseName: 'shop',
			dialect: 'postgres',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(sql).toContain('Generated from catalog statistics, not the original DDL text');
		expect(sql).toContain('CREATE DATABASE shop;');
		expect(sql).toContain('CREATE SCHEMA public;');
		expect(sql).toContain('CREATE TABLE public.orders (');
		expect(sql).toContain('id integer');
		expect(sql).toContain('customer_id text');
		expect(sql).toContain('created_at timestamptz');
		expect(sql).toContain('CREATE INDEX idx_orders_customer ON public.orders (customer_id);');
		expect(sql).toContain('CREATE UNIQUE INDEX pk_orders ON public.orders (id);');
	});

	it('emits a 3-database federation with per-database dialects', () => {
		const sql = buildSchemaSql({
			catalog: { tables: [] },
			databases,
			dialect: 'postgres',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		for (const database of databases) {
			expect(sql).toContain(`CREATE DATABASE ${database.name};`);
			for (const schema of database.schemas) expect(sql).toContain(`CREATE SCHEMA ${schema.name};`);
		}
		expect(sql).toContain('CREATE TABLE sales.orders (');
		expect(sql).toContain('id bigint');
		expect(sql).toContain('CREATE TABLE analytics.sales_order_lines (');
		expect(sql).toContain('amount_cents text');
		expect(sql).toContain('CREATE TABLE raw.web_events (');
	});

	it('uses backticks for mysql identifiers that need quoting', () => {
		const sql = buildSchemaSql({
			catalog: {
				tables: [
					{
						name: 'order-items',
						rows: 10,
						columns: [{ name: 'total$', type: 'DECIMAL(10,2)' }]
					}
				]
			},
			databaseName: 'shop',
			dialect: 'mysql',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(sql).toContain('CREATE TABLE public.`order-items` (');
		expect(sql).toContain('`total$` DECIMAL(10,2)');
		expect(sql).not.toContain('"order-items"');
	});

	it('falls back to the clickhouse default type', () => {
		const sql = buildSchemaSql({
			catalog: { tables: [{ name: 'events', rows: 1, columns: [{ name: 'kind' }] }] },
			databaseName: 'logs',
			dialect: 'clickhouse',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(sql).toContain('kind String');
	});
});
