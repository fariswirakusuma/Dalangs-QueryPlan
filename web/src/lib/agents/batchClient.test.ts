import { describe, expect, it, vi } from 'vitest';
import {
	BatchClient,
	BatchError,
	MAX_BATCH_STATEMENTS,
	MAX_SUMMARY_BYTES,
	MAX_SUMMARIES,
	resolveLocalRefs,
	singleStatementBatch,
	statementsBatch,
	validateBatchRequest,
	validateBatchResult
} from './batchClient';
import type { BatchRequest, BatchResult, PlanSummary } from '#lib/types/plan';
import type { WasmBridge } from '#lib/wasm/workerClient';
import batchSchema from '../../../static/schemas/batch-request.schema.json';
import summarySchema from '../../../static/schemas/plan-summary.schema.json';

const catalog = {
	tables: [
		{
			name: 'orders',
			rows: 5_000_000,
			pageSize: 8192,
			columns: [
				{ name: 'id', distinct: 5_000_000, indexed: true },
				{ name: 'customer_id', distinct: 400_000, indexed: false }
			],
			indexes: [{ name: 'pk_orders', columns: ['id'], unique: true }]
		}
	]
};

function request(): BatchRequest {
	return singleStatementBatch(catalog, 'SELECT * FROM orders WHERE customer_id = 42', 'ecommerce');
}

function summary(index = 0): PlanSummary {
	return {
		statement: index,
		kind: 'select',
		tables: ['orders'],
		plan: 'IndexScan on orders',
		cost: 120,
		rows: 12,
		bottleneck: 'none'
	};
}

function result(summaries = [summary()]): BatchResult {
	return {
		statements: [{ index: 0, kind: 'select' }],
		top_k_summaries: summaries,
		plan_summary_bytes: JSON.stringify(summaries).length,
		cross_database_joins: 0,
		limits: {
			sql_bytes: 1,
			statements: 1,
			nesting_depth: 1,
			databases: 1,
			schemas_per_db: 1,
			tables_per_schema: 1,
			joins_per_block: 1,
			top_summaries: MAX_SUMMARIES,
			summary_bytes: MAX_SUMMARY_BYTES,
			llm_payload_bytes: MAX_SUMMARY_BYTES
		},
		committed: false
	};
}

function fakeBridge(value: BatchResult) {
	return {
		call: vi.fn(async () => ({
			result: value,
			meta: { wasm_exec_duration_ms: 1 },
			roundTripMs: 1,
			bridgeOverheadMs: 0,
			ipcBytesIn: 1,
			ipcBytesOut: 1
		}))
	} as unknown as Pick<WasmBridge, 'call'>;
}

const schemas = {
	loadSchema: async (path: string) =>
		path.endsWith('batch-request.schema.json') ? batchSchema : summarySchema
};

describe('batch request schema', () => {
	it('resolves the published $defs and accepts the single-statement request', () => {
		const resolved = resolveLocalRefs(batchSchema) as { properties?: { databases?: unknown } };
		expect(resolved.properties?.databases).toBeDefined();
		expect(validateBatchRequest(batchSchema, request())).toEqual([]);
	});

	it('rejects an empty statement list and an extra property', () => {
		expect(validateBatchRequest(batchSchema, { databases: [], statements: [] })).not.toEqual([]);
		const extra = { ...request(), commit_note: 'nope' };
		expect(validateBatchRequest(batchSchema, extra).join()).toContain('commit_note');
	});
});

describe('singleStatementBatch', () => {
	it('carries the dialect, column type and covering-index fields the engine reads', () => {
		const shaped = singleStatementBatch(
			{
				tables: [
					{
						name: 'orders',
						rows: 1000,
						pageSize: 16384,
						writeRatePerSec: 18000,
						columns: [{ name: 'id', distinct: 1000, indexed: true, type: 'bigint' }],
						indexes: [
							{ name: 'idx_orders_status', columns: ['id'], include: ['status'], covering: true, unique: false }
						]
					}
				]
			},
			'SELECT 1',
			'shop',
			'public',
			'mysql'
		);
		const database = shaped.databases[0];
		const table = database.schemas[0].tables[0];

		expect(database.dialect).toBe('mysql');
		expect(table).toMatchObject({
			writeRatePerSec: 18000,
			columns: [{ name: 'id', type: 'bigint' }],
			indexes: [{ include: ['status'], covering: true }]
		});
	});
});

describe('statementsBatch', () => {
	it('keeps every non-empty statement and caps at the schema limit', () => {
		const shaped = statementsBatch(catalog, ['SELECT 1', '  ', 'SELECT 2'], 'ecommerce');
		expect(shaped.statements).toEqual([{ sql: 'SELECT 1' }, { sql: 'SELECT 2' }]);

		const many = Array.from({ length: MAX_BATCH_STATEMENTS + 5 }, (_, i) => `SELECT ${i}`);
		expect(statementsBatch(catalog, many).statements).toHaveLength(MAX_BATCH_STATEMENTS);
	});
});

describe('batch result limits', () => {
	it('accepts one valid summary', () => {
		expect(validateBatchResult(summarySchema, result())).toEqual([]);
	});

	it('rejects a summary that misses the schema', () => {
		const bad = result([{ ...summary(), plan: '' }]);
		expect(validateBatchResult(summarySchema, bad).join()).toContain('/top_k_summaries/0');
	});

	it(`rejects more than ${MAX_SUMMARIES} summaries`, () => {
		const many = result(Array.from({ length: MAX_SUMMARIES + 1 }, (_, index) => summary(index)));
		expect(validateBatchResult(summarySchema, many).join()).toContain('above the 5 limit');
	});

	it(`rejects a payload above ${MAX_SUMMARY_BYTES} bytes`, () => {
		const heavy = summary();
		heavy.plan = 'x'.repeat(512);
		heavy.note = 'y'.repeat(512);
		heavy.recommended_ddl = ['z'.repeat(1024), 'w'.repeat(1024)];
		const oversized = result(Array.from({ length: MAX_SUMMARIES }, (_, index) => ({
			...heavy,
			statement: index
		})));
		expect(validateBatchResult(summarySchema, oversized).join()).toContain('byte limit');
	});
});

describe('BatchClient', () => {
	it('validates the request before the Wasm call and returns a valid batch', async () => {
		const bridge = fakeBridge(result());
		const client = new BatchClient(bridge, schemas);
		await expect(client.run(request())).resolves.toMatchObject({ top_k_summaries: [summary()] });
		expect(bridge.call).toHaveBeenCalledWith('analyzeBatch', request(), undefined);
	});

	it('fails closed with a typed error before Wasm on a bad request', async () => {
		const bridge = fakeBridge(result());
		const client = new BatchClient(bridge, schemas);
		await expect(client.run({ databases: [], statements: [] })).rejects.toBeInstanceOf(BatchError);
		expect(bridge.call).not.toHaveBeenCalled();
	});

	it('fails closed with a typed error on an oversized result', async () => {
		const bridge = fakeBridge(result(Array.from({ length: MAX_SUMMARIES + 1 }, (_, i) => summary(i))));
		const client = new BatchClient(bridge, schemas);
		await expect(client.run(request())).rejects.toMatchObject({ stage: 'summary_limit' });
	});
});
