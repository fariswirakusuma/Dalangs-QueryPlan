// schema.sql from the active catalog.
//
// The original DDL text is not kept in the session, so this reconstructs a
// semantically equivalent schema from the statistics the Wasm engine holds:
// databases, schemas, tables (declared column types, else a dialect default)
// and indexes. It reads no network and no credential.

import type { BatchDatabase } from '#lib/types/plan';
import type { Catalog, CatalogIndex, CatalogTable } from '#lib/types/catalog';

export interface SchemaSource {
	/** The flat engine catalog: always the active session shape. */
	catalog: Catalog;
	/** A federated preset's 3-level databases, when the preset declares them. */
	databases?: BatchDatabase[] | null;
	databaseName?: string;
	dialect?: string;
	generatedAt?: string;
}

const DEFAULT_TYPES: Record<string, string> = {
	mysql: 'TEXT',
	clickhouse: 'String',
	duckdb: 'text',
	postgres: 'text'
};

export function quoteIdentifier(identifier: string, dialect: string): string {
	if (/^[A-Za-z_][A-Za-z0-9_]*$/.test(identifier)) return identifier;
	const tick = dialect === 'mysql' || dialect === 'clickhouse';
	if (tick) return `\`${identifier.replaceAll('`', '``')}\``;
	return `"${identifier.replaceAll('"', '""')}"`;
}

function defaultType(dialect: string): string {
	return DEFAULT_TYPES[dialect] ?? 'text';
}

function qualified(table: string, schema: string, dialect: string): string {
	return `${quoteIdentifier(schema, dialect)}.${quoteIdentifier(table, dialect)}`;
}

function indexSql(index: CatalogIndex, owner: string, schema: string, dialect: string): string {
	const name = quoteIdentifier(index.name, dialect);
	const target = qualified(index.table ?? owner, schema, dialect);
	const columns = index.columns.map((column) => quoteIdentifier(column, dialect)).join(', ');
	return `CREATE ${index.unique ? 'UNIQUE ' : ''}INDEX ${name} ON ${target} (${columns});`;
}

function tableSql(table: CatalogTable, schema: string, dialect: string): string[] {
	const columns = table.columns.map(
		(column) => `  ${quoteIdentifier(column.name, dialect)} ${column.type?.trim() || defaultType(dialect)}`
	);
	const body = columns.length > 0 ? columns.join(',\n') : `  -- no columns declared for ${table.name}`;
	const lines = [`CREATE TABLE ${qualified(table.name, schema, dialect)} (`, body, ');'];
	for (const index of table.indexes ?? []) lines.push(indexSql(index, table.name, schema, dialect));
	return lines;
}

/** `db.schema.table` as the 3-level catalog displays it, or a flat fallback. */
function databasesOf(source: SchemaSource): BatchDatabase[] {
	if (source.databases && source.databases.length > 0) return source.databases;
	return [
		{
			name: source.databaseName?.trim() || 'dalangs',
			dialect: source.dialect,
			schemas: [{ name: 'public', tables: source.catalog.tables ?? [] }]
		}
	];
}

export function buildSchemaSql(source: SchemaSource): string {
	const at = source.generatedAt ?? new Date().toISOString();
	const lines = [
		'-- Dalangs QueryPlan · schema.sql',
		'-- Generated from catalog statistics, not the original DDL text.',
		'-- Columns without a declared type use the dialect default (text/TEXT/String).',
		`-- generated ${at} · dialect ${source.dialect ?? 'postgres'}`,
		''
	];

	for (const database of databasesOf(source)) {
		const dialect = (database.dialect ?? source.dialect ?? 'postgres').toLowerCase();
		lines.push(`CREATE DATABASE ${quoteIdentifier(database.name, dialect)};`);
		for (const schema of database.schemas ?? []) {
			const schemaName = schema.name?.trim() || 'public';
			lines.push(`CREATE SCHEMA ${quoteIdentifier(schemaName, dialect)};`);
			for (const table of schema.tables ?? []) lines.push(...tableSql(table, schemaName, dialect));
		}
		lines.push('');
	}

	return lines.join('\n');
}
