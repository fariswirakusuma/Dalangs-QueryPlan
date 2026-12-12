import { describe, expect, it } from 'vitest';
import type { PlanResult } from '#lib/types/plan';
import { actionReceipt, argsDigest } from '#lib/mcp/apply';
import { archiveFiles, buildExportBundle, bundleFiles } from './bundle';
import { buildSchemaSql } from './schema';

const plan: PlanResult = {
	before: {
		root: { op: 'SeqScan', relation: 'orders', rows: 1_000, pages: 100, cost: 1_000 },
		total: 1_000
	},
	after: {
		root: { op: 'IndexScan', relation: 'orders', index: 'idx_orders_customer', rows: 10, pages: 5, cost: 50 },
		total: 50
	},
	deltaPercent: 95,
	recommended: [{ name: 'idx_orders_customer', table: 'orders', columns: ['customer_id'] }],
	exportSql: 'CREATE INDEX idx_orders_customer ON orders (customer_id);',
	spec: { table: 'orders' }
};

const projection = {
	delta_percent: 95,
	candidates_evaluated: [
		{
			ddl: 'CREATE INDEX idx_orders_customer ON orders (customer_id)',
			status: 'Accepted',
			index: { name: 'idx_orders_customer', table: 'orders', columns: ['customer_id'] }
		},
		{
			ddl: 'CREATE INDEX idx_orders_created ON orders (created_at)',
			status: 'Rejected',
			reason: 'Minimal read gain',
			index: { name: 'idx_orders_created', table: 'orders', columns: ['created_at'] }
		}
	]
};

describe('buildExportBundle', () => {
	it('emits up/down SQL for accepted candidates only, in rollback order', () => {
		const bundle = buildExportBundle({
			plan,
			projection,
			summary: { plan_summary: 'SeqScan → IndexScan' },
			model: { mode: 'deterministic', router: 'none' },
			dialect: 'postgres',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(bundle['migration_up.sql']).toContain('CREATE INDEX idx_orders_customer ON orders (customer_id);');
		expect(bundle['migration_up.sql']).not.toContain('idx_orders_created');
		expect(bundle['migration_down.sql']).toContain('DROP INDEX IF EXISTS idx_orders_customer;');
	});

	it('renders accepted indexes from quoted fields, never from untrusted DDL or predicates', () => {
		const bundle = buildExportBundle({
			plan,
			projection: {
				candidates_evaluated: [
					{
						ddl: 'CREATE INDEX injected ON orders (id); DROP TABLE ddl_payload; --',
						status: 'Accepted',
						costReductionPct: 20,
						index: {
							name: 'idx"; DROP TABLE identifier_payload; --',
							table: 'orders',
							columns: ['customer_id"); DROP TABLE column_payload; --']
						}
					},
					{
						ddl: 'CREATE INDEX injected ON orders (id); DROP TABLE predicate_ddl_payload; --',
						status: 'Accepted',
						costReductionPct: 20,
						index: {
							name: 'idx_partial',
							table: 'orders',
							columns: ['customer_id'],
							predicate: 'id > 0); DROP TABLE predicate_payload; --'
						}
					}
				]
			},
			dialect: 'postgres',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		const migration = bundle['migration_up.sql'];

		expect(migration).toContain(
			'CREATE INDEX "idx""; DROP TABLE identifier_payload; --" ON orders ("customer_id""); DROP TABLE column_payload; --");'
		);
		expect(migration).toContain('1 accepted candidate(s)');
		expect(migration.match(/CREATE INDEX/g)).toHaveLength(1);
		expect(migration).not.toContain('DROP TABLE ddl_payload');
		expect(migration).not.toContain('DROP TABLE predicate_ddl_payload');
		expect(migration).not.toContain('DROP TABLE predicate_payload');
		expect(migration).not.toMatch(/^\s*DROP TABLE/m);
	});

	it('never emits a 0% or negative-gain index into the migration', () => {
		const bundle = buildExportBundle({
			plan: { ...plan, deltaPercent: 0, recommended: [] },
			projection: {
				candidates_evaluated: [
					{
						status: 'Accepted',
						costReductionPct: 0,
						index: { name: 'idx_orders_created', table: 'orders', columns: ['created_at'] }
					},
					{
						status: 'Accepted',
						costReductionPct: -2,
						index: { name: 'idx_orders_status', table: 'orders', columns: ['status'] }
					},
					{
						status: 'Accepted',
						costReductionPct: 12,
						index: { name: 'idx_orders_customer', table: 'orders', columns: ['customer_id'] }
					}
				]
			},
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(bundle['migration_up.sql']).not.toContain('idx_orders_created');
		expect(bundle['migration_up.sql']).not.toContain('idx_orders_status');
		expect(bundle['migration_up.sql']).toContain('CREATE INDEX idx_orders_customer ON orders (customer_id);');
	});

	it('does not fall back to a recommendation when the plan barely improves', () => {
		const bundle = buildExportBundle({
			plan: { ...plan, deltaPercent: 0 },
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(bundle['migration_up.sql']).not.toContain('CREATE INDEX');
	});

	it('builds a receipt with the required keys and no credentials', () => {
		const bundle = buildExportBundle({
			plan,
			projection,
			summary: { plan_summary: 'SeqScan → IndexScan' },
			model: { mode: 'mixed', model: 'openai/gpt-4o-mini', router: 'router' },
			dialect: 'postgres',
			generatedAt: '2026-01-01T00:00:00.000Z',
			audit: {
				consent_decision: 'granted',
				api_key: 'sk-live-must-not-export',
				nested: { token: 'mcp-token' },
				note: 'sk-live-in-a-value'
			}
		});
		const receipt = JSON.parse(bundle['audit_receipt.json']) as Record<string, any>;
		expect(receipt).toMatchObject({
			bundle_version: '1.0',
			profile: 'Worldwide Agentic Web MVP 0.3',
			generated_at: '2026-01-01T00:00:00.000Z',
			dialect: 'postgres',
			plan_summary: 'SeqScan → IndexScan',
			plan: { before_cost: 1_000, after_cost: 50, delta_percent: 95 },
			migration: { up: 'migration_up.sql', down: 'migration_down.sql' },
			model: { mode: 'mixed', model: 'openai/gpt-4o-mini', router: 'router' },
			credentials_included: false
		});
		expect(receipt.candidates.accepted).toHaveLength(1);
		expect(receipt.candidates.rejected[0]).toMatchObject({ name: 'idx_orders_created', reason: 'Minimal read gain' });
		expect(receipt.audit_trail).toEqual({ consent_decision: 'granted', nested: {}, note: '[redacted]' });
		expect(bundle['audit_receipt.json']).not.toContain('sk-live');
		expect(bundle['audit_receipt.json']).not.toContain('mcp-token');
	});

	it('binds a confirmed dry-run proposal to its receipt', () => {
		const base = {
			server: 'https://db.example/mcp',
			origin: 'https://db.example',
			ddl: 'CREATE INDEX idx_orders_customer ON orders (customer_id)',
			classification: 'write' as const
		};
		const requestId = 'b7f6f3b3-6f2f-4f3e-9f2b-2a1c3d4e5f60';
		const bundle = buildExportBundle({
			plan,
			generatedAt: '2026-01-01T00:00:00.000Z',
			actions: [actionReceipt({ ...base, requestId, argsDigest: argsDigest(base) }, 'answered')]
		});
		const receipt = JSON.parse(bundle['audit_receipt.json']) as Record<string, any>;
		expect(receipt.actions).toEqual([
			{
				request_id: requestId,
				args_digest: argsDigest(base),
				target: base.server,
				classification: 'write',
				outcome: 'answered'
			}
		]);
	});

	it('uses the dialect-specific rollback and falls back to generated DDL', () => {
		const bundle = buildExportBundle({
			plan,
			model: { mode: 'deterministic' },
			dialect: 'mysql',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		expect(bundle['migration_up.sql']).toContain('CREATE INDEX idx_orders_customer ON orders (customer_id);');
		expect(bundle['migration_down.sql']).toContain('DROP INDEX idx_orders_customer ON orders;');
	});

	it('scrubs a token hidden in an audit URL query', () => {
		const bundle = buildExportBundle({
			plan,
			model: { mode: 'deterministic' },
			generatedAt: '2026-01-01T00:00:00.000Z',
			audit: { endpoints: ['https://mcp.test/mcp?token=mcp-secret-in-query'] }
		});
		expect(bundle['audit_receipt.json']).not.toContain('mcp-secret-in-query');
		expect(bundle['audit_receipt.json']).toContain('redacted');
	});

	it('returns the three named files in download order', () => {
		const files = bundleFiles(buildExportBundle({ plan, generatedAt: '2026-01-01T00:00:00.000Z' }));
		expect(files.map((file) => file.name)).toEqual([
			'migration_up.sql',
			'migration_down.sql',
			'audit_receipt.json'
		]);
	});

	it('appends schema.sql as the fourth zip entry, leaving separate downloads at three', () => {
		const trio = bundleFiles(buildExportBundle({ plan, generatedAt: '2026-01-01T00:00:00.000Z' }));
		const schema = { name: 'schema.sql', content: 'CREATE TABLE orders (id integer);\n' };
		expect(archiveFiles(trio, schema).map((file) => file.name)).toEqual([
			'migration_up.sql',
			'migration_down.sql',
			'audit_receipt.json',
			'schema.sql'
		]);
		expect(archiveFiles(trio, null)).toBe(trio);
	});

	it('keeps schema.sql complete while migration_up.sql stays accepted-only', () => {
		const schema = buildSchemaSql({
			catalog: {
				tables: [
					{
						name: 'orders',
						rows: 1_000,
						columns: [{ name: 'customer_id' }, { name: 'created_at' }],
						indexes: [
							{ name: 'idx_orders_customer', columns: ['customer_id'] },
							{ name: 'idx_orders_created', columns: ['created_at'] }
						]
					}
				]
			},
			databaseName: 'shop',
			dialect: 'postgres',
			generatedAt: '2026-01-01T00:00:00.000Z'
		});
		const bundle = buildExportBundle({
			plan,
			projection: { candidates_evaluated: [projection.candidates_evaluated[0]] },
			generatedAt: '2026-01-01T00:00:00.000Z'
		});

		expect(schema).toContain('idx_orders_created');
		expect(bundle['migration_up.sql']).not.toContain('idx_orders_created');
		expect(bundle['migration_up.sql']).toContain('idx_orders_customer');
	});
});
