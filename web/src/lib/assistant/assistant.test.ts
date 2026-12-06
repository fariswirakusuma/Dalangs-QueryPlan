import { describe, expect, it } from 'vitest';
import type { Catalog, CatalogTable } from '#lib/types/catalog';
import {
	ASSISTANT_SYSTEM_PROMPT,
	buildAssistantContext,
	buildCatalogContext,
	CATALOG_CONTEXT_LIMIT,
	extractSqlBlocks,
	PLAN_SUMMARY_LIMIT,
	referencedTableNames,
	SQL_CONTEXT_LIMIT,
	trimAssistantHistory,
	type AssistantMessage
} from './assistant';

const catalog: Catalog = {
	tables: [
		{
			name: 'users',
			rows: 10,
			columns: [{ name: 'id', type: 'bigint' }]
		},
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

describe('ASSISTANT_SYSTEM_PROMPT', () => {
	it('states the SQL / plan / database domain and the exact refusal', () => {
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/SQL/);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/execution plan/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toContain(
			'I can only help with SQL, execution plans, indexes, and this catalog.'
		);
	});

	it('treats test, demo, and multi-statement authoring as in-domain', () => {
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/test/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/demo/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/multi-statement/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/do not refuse it/i);
	});

	it('forbids arithmetic and engine-only numbers outside the PlanSummary', () => {
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/never calculate/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/Do not do arithmetic/);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/PlanSummary/);
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/Compute Plan/);
	});

	it('forbids execution and routes SQL through Load into SQL Editor', () => {
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/never execute/i);
		expect(ASSISTANT_SYSTEM_PROMPT).toContain('Load into SQL Editor');
		expect(ASSISTANT_SYSTEM_PROMPT).toMatch(/credentials/);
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

	it('lists focused tables before the rest', () => {
		const context = buildCatalogContext(catalog, 'postgres', ['orders']);
		expect(context.indexOf('- orders')).toBeLessThan(context.indexOf('- users'));
	});
});

describe('referencedTableNames', () => {
	it('returns the last identifier after FROM/JOIN, deduped', () => {
		expect(
			referencedTableNames(
				'SELECT * FROM public.orders o JOIN customers c ON o.customer_id = c.id JOIN orders x ON true'
			)
		).toEqual(['orders', 'customers']);
	});
});

describe('buildAssistantContext', () => {
	it('includes the active SQL and the engine PlanSummary verbatim', () => {
		const summary = { plan_summary: 'SeqScan on orders · cost 150000', statements: 1 };
		const context = buildAssistantContext({
			catalog,
			dialect: 'postgres',
			sql: 'SELECT * FROM orders WHERE customer_id = 42',
			planSummary: summary
		});
		expect(context).toContain('Active SQL (reference only; never execute):');
		expect(context).toContain('SELECT * FROM orders WHERE customer_id = 42');
		expect(context).toContain('Engine PlanSummary (verbatim; do not recalculate):');
		expect(context).toContain(JSON.stringify(summary));
	});

	it('caps the PlanSummary block at the limit', () => {
		const context = buildAssistantContext({
			catalog,
			dialect: 'postgres',
			planSummary: 'x'.repeat(5000)
		});
		const section = context.split('Engine PlanSummary (verbatim; do not recalculate):\n')[1] ?? '';
		expect(section.length).toBeLessThanOrEqual(PLAN_SUMMARY_LIMIT);
	});

	it('caps the active SQL block at the limit', () => {
		const context = buildAssistantContext({
			catalog,
			dialect: 'postgres',
			sql: `SELECT ${'x'.repeat(5000)}`
		});
		const section = context.match(/Active SQL \(reference only; never execute\):\n([\s\S]*?)\n\n/)?.[1] ?? '';
		expect(section.length).toBeLessThanOrEqual(SQL_CONTEXT_LIMIT);
	});

	it('says the engine has not computed a summary instead of guessing', () => {
		const context = buildAssistantContext({ catalog, dialect: 'postgres', sql: 'SELECT 1' });
		expect(context).toContain(
			'Engine PlanSummary: not computed. Do not calculate; ask the visitor to run Compute Plan or Run Agentic Reasoning.'
		);
	});

	it('puts tables referenced by the active SQL first', () => {
		const context = buildAssistantContext({
			catalog,
			dialect: 'postgres',
			sql: 'SELECT * FROM orders'
		});
		expect(context.indexOf('- orders')).toBeLessThan(context.indexOf('- users'));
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
