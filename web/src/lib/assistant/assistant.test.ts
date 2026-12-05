import { describe, expect, it } from 'vitest';
import type { Catalog, CatalogTable } from '#lib/types/catalog';
import {
	ASSISTANT_SYSTEM_PROMPT,
	buildCatalogContext,
	CATALOG_CONTEXT_LIMIT,
	extractSqlBlocks,
	trimAssistantHistory,
	type AssistantMessage
} from './assistant';

describe('ASSISTANT_SYSTEM_PROMPT', () => {
	it('states the SQL / plan / database domain and the decline rule', () => {
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/SQL/);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/execution plan/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/decline/i);
	});
});

describe('buildCatalogContext', () => {
	it('lists tables, columns and types compactly', () => {
		const catalog: Catalog = {
			tables: [
				{
					name: 'orders',
					rows: 250000,
					columns: [
						{ name: 'id', type: 'bigint' },
						{ name: 'customer_id', type: 'bigint' }
					],
					indexes: [{ name: 'idx_orders_customer', columns: ['customer_id'] }]
				}
			]
		};
		const context = buildCatalogContext(catalog, 'postgres');
		expect(context).toContain('dialect: postgres');
		expect(context).toContain('orders');
		expect(context).toContain('customer_id bigint');
		expect(context).toContain('idx_orders_customer(customer_id)');
		expect(context.length).toBeLessThanOrEqual(CATALOG_CONTEXT_LIMIT);
	});

	it('caps a large catalog at the context limit', () => {
		const tables: CatalogTable[] = Array.from({ length: 300 }, (_, index) => ({
			name: `table_${index}`,
			rows: 1000,
			columns: Array.from({ length: 20 }, (_, column) => ({
				name: `column_${column}_name`,
				type: 'bigint'
			}))
		}));
		const context = buildCatalogContext({ tables }, 'duckdb');
		expect(context.length).toBeLessThanOrEqual(CATALOG_CONTEXT_LIMIT);
		expect(context).toContain('catalog truncated');
	});
});

describe('extractSqlBlocks', () => {
	it('returns every fenced SQL block, trimmed', () => {
		const text = [
			'Try this:',
			'```sql',
			'  SELECT id FROM orders WHERE customer_id = 7;  ',
			'```',
			'Then:',
			'```SQL',
			'CREATE INDEX idx_orders_customer ON orders (customer_id);\n```',
			'```json',
			'{"not": "sql"}',
			'```'
		].join('\n');
		expect(extractSqlBlocks(text)).toEqual([
			'SELECT id FROM orders WHERE customer_id = 7;',
			'CREATE INDEX idx_orders_customer ON orders (customer_id);'
		]);
	});

	it('ignores empty fences and non-SQL languages', () => {
		expect(extractSqlBlocks('```sql\n\n```\n```ts\nSELECT 1;\n```')).toEqual([]);
		expect(extractSqlBlocks('no code here')).toEqual([]);
	});
});

describe('trimAssistantHistory', () => {
	it('keeps only the last six messages', () => {
		const messages: AssistantMessage[] = Array.from({ length: 10 }, (_, index) => ({
			role: index % 2 === 0 ? 'user' : 'assistant',
			content: String(index)
		}));
		const trimmed = trimAssistantHistory(messages);
		expect(trimmed).toHaveLength(6);
		expect(trimmed[0].content).toBe('4');
		expect(trimmed.at(-1)?.content).toBe('9');
	});
});
