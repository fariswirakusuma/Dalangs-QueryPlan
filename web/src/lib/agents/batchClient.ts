// Fail-closed client for the `analyzeBatch` Wasm method.
//
// The published batch schema uses local `#/$defs/...` references, which the
// dependency-free validator deliberately refuses to resolve. This module
// inlines them before validating, so the request still matches the exact
// document served from the static root. Only the plan summaries cross into the
// UI: a sixth summary or a 12 KiB payload is rejected, never truncated.

import type { Catalog } from '#lib/types/catalog';
import type { BatchRequest, BatchResult, WasmMeta } from '#lib/types/plan';
import type { WasmBridge } from '#lib/wasm/workerClient';
import { validateAgainst } from './validator';

export const MAX_SUMMARIES = 5;
export const MAX_SUMMARY_BYTES = 12 * 1024;
/** Mirrors the published batch-request schema's `statements.maxItems`. */
export const MAX_BATCH_STATEMENTS = 500;

export type BatchStage = 'request' | 'result' | 'summary_limit' | 'summary_bytes';

/** Typed fail-closed error: the caller must not treat this as a plan. */
export class BatchError extends Error {
	constructor(
		readonly stage: BatchStage,
		readonly problems: string[]
	) {
		super(`analyzeBatch ${stage} rejected: ${problems.join('; ')}`);
		this.name = 'BatchError';
	}
}

type JsonRecord = Record<string, unknown>;

/** Inlines local `#/...` references so the validator can see the real shape. */
export function resolveLocalRefs(schema: unknown, root: unknown = schema, seen: string[] = []): unknown {
	if (Array.isArray(schema)) return schema.map((item) => resolveLocalRefs(item, root, seen));
	if (!schema || typeof schema !== 'object') return schema;

	const node = schema as JsonRecord;
	const ref = node.$ref;
	if (typeof ref === 'string') {
		if (!ref.startsWith('#/')) throw new Error(`unsupported $ref ${ref}`);
		if (seen.includes(ref)) throw new Error(`circular $ref ${ref}`);
		const target = ref
			.slice(2)
			.split('/')
			.reduce<unknown>(
				(acc, key) => (acc && typeof acc === 'object' ? (acc as JsonRecord)[key] : undefined),
				root
			);
		if (target === undefined) throw new Error(`unresolvable $ref ${ref}`);
		const rest = { ...node };
		delete rest.$ref;
		const resolved = resolveLocalRefs(target, root, [...seen, ref]);
		return Object.keys(rest).length === 0 ? resolved : { ...(resolved as JsonRecord), ...rest };
	}

	const out: JsonRecord = {};
	for (const [key, value] of Object.entries(node)) out[key] = resolveLocalRefs(value, root, seen);
	return out;
}

export function validateBatchRequest(schema: unknown, request: unknown): string[] {
	try {
		return validateAgainst(resolveLocalRefs(schema), request);
	} catch (error) {
		return [error instanceof Error ? error.message : String(error)];
	}
}

/** Validates every summary and the only two hard limits the LLM payload has. */
export function validateBatchResult(summarySchema: unknown, result: unknown): string[] {
	if (!result || typeof result !== 'object') return ['/result must be an object'];
	const batch = result as BatchResult;
	if (!Array.isArray(batch.top_k_summaries)) return ['/top_k_summaries must be an array'];
	if (batch.top_k_summaries.length > MAX_SUMMARIES) {
		return [`/top_k_summaries has ${batch.top_k_summaries.length} items, above the ${MAX_SUMMARIES} limit`];
	}

	const problems: string[] = [];
	batch.top_k_summaries.forEach((summary, index) => {
		for (const problem of validateAgainst(summarySchema, summary)) {
			problems.push(`/top_k_summaries/${index}${problem === '/' ? '' : problem}`);
		}
	});

	const bytes = new TextEncoder().encode(JSON.stringify(batch.top_k_summaries)).length;
	if (bytes > MAX_SUMMARY_BYTES) {
		problems.push(`top_k_summaries is ${bytes} bytes, above the ${MAX_SUMMARY_BYTES}-byte limit`);
	}
	if (typeof batch.plan_summary_bytes === 'number' && batch.plan_summary_bytes > MAX_SUMMARY_BYTES) {
		problems.push(`plan_summary_bytes is ${batch.plan_summary_bytes}, above the ${MAX_SUMMARY_BYTES}-byte limit`);
	}
	return problems;
}

/** The smallest batch the current editor can run: one statement, one database. */
export function singleStatementBatch(
	catalog: Catalog,
	sql: string,
	database = 'dalangs',
	schema = 'public',
	dialect = 'postgres'
): BatchRequest {
	return statementsBatch(catalog, [sql], database, dialect, schema);
}

/** Every statement of the editor script, capped at the schema's 500 limit. */
export function statementsBatch(
	catalog: Catalog,
	statements: string[],
	database = 'dalangs',
	dialect = 'postgres',
	schema = 'public'
): BatchRequest {
	const present = <T>(value: T | undefined, key: string): Record<string, T> =>
		value === undefined ? {} : { [key]: value };
	return {
		databases: [
			{
				name: database,
				dialect,
				schemas: [
					{
						name: schema,
						tables: catalog.tables.map((table) => ({
							name: table.name,
							rows: table.rows,
							...(table.pageSize === undefined ? {} : { pageSize: table.pageSize }),
							...(table.writeRatePerSec === undefined
								? {}
								: { writeRatePerSec: table.writeRatePerSec }),
							columns: table.columns.map((column) => ({
								name: column.name,
								...(column.distinct === undefined ? {} : { distinct: column.distinct }),
								...(column.indexed === undefined ? {} : { indexed: column.indexed }),
								...(column.type === undefined ? {} : { type: column.type })
							})),
							...(table.indexes?.length
								? {
										indexes: table.indexes.map((index) => ({
											name: index.name,
											columns: [...index.columns],
											...(index.table ? { table: index.table } : {}),
											...(index.include?.length ? { include: [...index.include] } : {}),
											...present(index.covering, 'covering'),
											...present(index.unique, 'unique')
										}))
									}
								: {})
						}))
					}
				]
			}
		],
		statements: statements
			.map((sql) => sql.trim())
			.filter(Boolean)
			.slice(0, MAX_BATCH_STATEMENTS)
			.map((sql) => ({ sql }))
	};
}

const REQUEST_SCHEMA = '/schemas/batch-request.schema.json';
const SUMMARY_SCHEMA = '/schemas/plan-summary.schema.json';

export interface BatchClientOptions {
	/** Test seam; the app reads the published schemas from the static root. */
	loadSchema?: (path: string) => Promise<unknown>;
}

export class BatchClient {
	#bridge: Pick<WasmBridge, 'call'>;
	#loadSchema: (path: string) => Promise<unknown>;
	#schemas = new Map<string, Promise<unknown>>();

	constructor(bridge: Pick<WasmBridge, 'call'>, options: BatchClientOptions = {}) {
		this.#bridge = bridge;
		this.#loadSchema = options.loadSchema ?? loadPublishedSchema;
	}

	/** Meta of the last successful call, so the session can record it verbatim. */
	lastMeta?: WasmMeta;

	async run(request: BatchRequest, signal?: AbortSignal): Promise<BatchResult> {
		// Both schemas load before Wasm runs, so a missing contract fails closed
		// instead of executing and then having nowhere to validate the answer.
		const [requestSchema, summarySchema] = await Promise.all([
			this.#schema(REQUEST_SCHEMA),
			this.#schema(SUMMARY_SCHEMA)
		]);

		const requestProblems = validateBatchRequest(requestSchema, request);
		if (requestProblems.length > 0) throw new BatchError('request', requestProblems);

		const call = await this.#bridge.call<BatchResult>('analyzeBatch', request, signal);
		const result = call.result;
		this.lastMeta = call.meta;
		if (Array.isArray(result?.top_k_summaries) && result.top_k_summaries.length > MAX_SUMMARIES) {
			throw new BatchError('summary_limit', [
				`${result.top_k_summaries.length} summaries returned, above the ${MAX_SUMMARIES} limit`
			]);
		}
		const resultProblems = validateBatchResult(summarySchema, result);
		if (resultProblems.length > 0) {
			const stage: BatchStage = resultProblems.some((problem) => problem.includes('byte'))
				? 'summary_bytes'
				: 'result';
			throw new BatchError(stage, resultProblems);
		}
		return result;
	}

	#schema(path: string): Promise<unknown> {
		let schema = this.#schemas.get(path);
		if (!schema) {
			schema = this.#loadSchema(path);
			this.#schemas.set(path, schema);
		}
		return schema;
	}
}

async function loadPublishedSchema(path: string): Promise<unknown> {
	// no-cache revalidates online and still reaches the SW offline; no-store
	// makes Firefox bypass the Service Worker, which breaks the offline shell.
	const response = await fetch(path, { cache: 'no-cache' });
	if (!response.ok) throw new Error(`${path}: HTTP ${response.status}`);
	return response.json();
}
