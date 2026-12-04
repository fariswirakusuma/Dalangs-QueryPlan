// Parsing for the two metadata-only MCP tools.
//
// The bridge is not allowed to keep row data. Every field the server returns is
// dropped unless it is part of the catalog/statistics or plan-metadata shape
// this module declares, so a tool that answers with sample rows cannot leak
// them into the session, a model payload, or the audit receipt.

import type { Catalog, CatalogColumn, CatalogIndex, CatalogTable } from '#lib/types/catalog';
import type { BatchDatabase, BatchSchema } from '#lib/types/plan';
import { parseJsonLoose } from '#lib/agents/jsonRepair';

const ROW_DATA_KEYS = new Set([
	'sample',
	'samples',
	'sample_rows',
	'rows_preview',
	'row_data',
	'result_rows',
	'records',
	'preview',
	'data_preview'
]);

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function str(value: unknown): string | undefined {
	return typeof value === 'string' && value.trim() !== '' ? value : undefined;
}

function num(value: unknown): number | undefined {
	return typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : undefined;
}

function parseJson(text: string): unknown {
	try {
		return parseJsonLoose(text);
	} catch {
		return null;
	}
}

/** Drops the row-shaped keys a tool might add before anything is kept. */
function stripRowData(value: unknown): unknown {
	if (Array.isArray(value)) return value.map(stripRowData);
	if (!isRecord(value)) return value;
	const out: Record<string, unknown> = {};
	for (const [key, entry] of Object.entries(value)) {
		if (ROW_DATA_KEYS.has(key.toLowerCase())) continue;
		out[key] = stripRowData(entry);
	}
	return out;
}

function sanitizeColumn(raw: unknown): CatalogColumn | null {
	if (!isRecord(raw)) return null;
	const name = str(raw.name);
	if (!name) return null;
	return {
		name,
		...(num(raw.distinct) !== undefined ? { distinct: num(raw.distinct) } : {}),
		...(typeof raw.indexed === 'boolean' ? { indexed: raw.indexed } : {}),
		...(str(raw.type) ? { type: str(raw.type) } : {})
	};
}

function sanitizeIndex(raw: unknown): CatalogIndex | null {
	if (!isRecord(raw)) return null;
	const name = str(raw.name);
	const columns = Array.isArray(raw.columns)
		? raw.columns.map((column) => str(column)).filter((column): column is string => Boolean(column))
		: [];
	if (!name || columns.length === 0) return null;
	return {
		name,
		columns,
		...(str(raw.table) ? { table: str(raw.table) } : {}),
		...(typeof raw.unique === 'boolean' ? { unique: raw.unique } : {})
	};
}

function sanitizeTable(raw: unknown): CatalogTable | null {
	if (!isRecord(raw)) return null;
	const name = str(raw.name);
	const columns = Array.isArray(raw.columns)
		? raw.columns.map(sanitizeColumn).filter((column): column is CatalogColumn => column !== null)
		: [];
	if (!name || columns.length === 0) return null;
	const indexes = Array.isArray(raw.indexes)
		? raw.indexes.map(sanitizeIndex).filter((index): index is CatalogIndex => index !== null)
		: [];
	const partitions = Array.isArray(raw.partitions)
		? raw.partitions.map((column) => str(column)).filter((column): column is string => Boolean(column))
		: [];
	return {
		name,
		rows: num(raw.rows) ?? 0,
		...(num(raw.pageSize) !== undefined ? { pageSize: num(raw.pageSize) } : {}),
		columns,
		...(indexes.length > 0 ? { indexes } : {}),
		...(partitions.length > 0 ? { partitions } : {})
	};
}

function sanitizeSchema(raw: unknown, index: number): BatchSchema | null {
	if (!isRecord(raw)) return null;
	const name = str(raw.name) ?? `schema_${index + 1}`;
	const tables = Array.isArray(raw.tables)
		? raw.tables.map(sanitizeTable).filter((table): table is CatalogTable => table !== null)
		: [];
	if (tables.length === 0) return null;
	return { name, tables };
}

function sanitizeDatabase(raw: unknown, index: number): BatchDatabase | null {
	if (!isRecord(raw)) return null;
	const name = str(raw.name) ?? `db_${index + 1}`;
	const schemas = Array.isArray(raw.schemas)
		? raw.schemas
				.map((schema, schemaIndex) => sanitizeSchema(schema, schemaIndex))
				.filter((schema): schema is BatchSchema => schema !== null)
		: [];
	// A server that answers a flat table list still fills one default schema.
	if (schemas.length === 0 && Array.isArray(raw.tables)) {
		const tables = raw.tables
			.map(sanitizeTable)
			.filter((table): table is CatalogTable => table !== null);
		if (tables.length > 0) schemas.push({ name: str(raw.schema) ?? 'public', tables });
	}
	if (schemas.length === 0) return null;
	return {
		name,
		...(str(raw.dialect) ? { dialect: str(raw.dialect) } : {}),
		schemas
	};
}

function databaseList(payload: unknown): unknown[] {
	if (Array.isArray(payload)) return payload;
	if (!isRecord(payload)) return [];
	if (Array.isArray(payload.databases)) return payload.databases;
	if (isRecord(payload.catalog)) return databaseList(payload.catalog);
	if (Array.isArray(payload.schemas) || Array.isArray(payload.tables)) return [payload];
	return [];
}

export function parseIntrospectPayload(
	text: string
): { databases: BatchDatabase[] } | { error: string } {
	if (!text.trim()) return { error: 'introspect_catalog returned an empty response' };
	const payload = stripRowData(parseJson(text));
	const databases = databaseList(payload)
		.map((entry, index) => sanitizeDatabase(entry, index))
		.filter((database): database is BatchDatabase => database !== null);
	if (databases.length === 0) {
		return { error: 'introspect_catalog returned no catalog metadata (tables with columns are required)' };
	}
	return { databases };
}

/** The 3-level batch shape collapsed to the flat catalog the Wasm action reads. */
export function flattenCatalog(databases: BatchDatabase[]): Catalog {
	const seen = new Set<string>();
	const tables: CatalogTable[] = [];
	for (const database of databases) {
		for (const schema of database.schemas) {
			for (const table of schema.tables) {
				// The Wasm catalog is flat; a duplicate name keeps its first table
				// rather than silently replacing statistics from another schema.
				const name = seen.has(table.name) ? `${schema.name}.${table.name}` : table.name;
				if (seen.has(name)) continue;
				seen.add(name);
				tables.push({ ...table, name });
			}
		}
	}
	return { tables };
}

const PLAN_KEYS = new Set([
	'plan',
	'plan_text',
	'node_type',
	'total_cost',
	'startup_cost',
	'rows',
	'width',
	'cost_before',
	'cost_after',
	'delta_percent',
	'estimated_rows',
	'index',
	'indexes',
	'table',
	'database',
	'schema',
	'dialect',
	'pageSize',
	'accessPath',
	'columns',
	'summary',
	'note'
]);

function pickPlanMetadata(value: unknown): Record<string, unknown> {
	const clean = stripRowData(value);
	if (!isRecord(clean)) return {};
	const out: Record<string, unknown> = {};
	for (const [key, entry] of Object.entries(clean)) {
		if (PLAN_KEYS.has(key)) out[key] = entry; // nested plan trees are metadata, not rows
	}
	return out;
}

export function parseExplainPayload(
	text: string
): { plan: Record<string, unknown> } | { error: string } {
	if (!text.trim()) return { error: 'explain_plan returned an empty response' };
	const payload = parseJson(text);
	const plan = pickPlanMetadata(payload);
	if (Object.keys(plan).length === 0) {
		return { error: 'explain_plan returned no plan metadata' };
	}
	return { plan };
}
