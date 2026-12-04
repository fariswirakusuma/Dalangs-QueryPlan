// Catalog tree helpers: group a preset or the live session catalog into the
// Database [dialect] -> Schema -> Table shape the UI renders. Pure functions so
// the tree and its labels are testable without mounting a component.

import type { CatalogTable } from '#lib/types/catalog';
import type { BatchDatabase } from '#lib/types/plan';

export interface CatalogTableNode {
	database: string;
	schema: string;
	name: string;
	/** Qualified `db.schema.table`, quoted only when a segment needs it. */
	label: string;
	table: CatalogTable;
}

export interface CatalogSchemaNode {
	name: string;
	label: string;
	tables: CatalogTableNode[];
}

export interface CatalogDatabaseNode {
	name: string;
	label: string;
	dialect: string;
	schemas: CatalogSchemaNode[];
}

// A segment that needs quoting is quoted, so `db.schema.table` stays unambiguous
// when a name itself contains a dot.
const IDENTIFIER = /^[A-Za-z_][A-Za-z0-9_$]*$/;

function segment(value: string): string {
	return IDENTIFIER.test(value) ? value : `"${value.replaceAll('"', '""')}"`;
}

export function qualified(...parts: string[]): string {
	return parts.map(segment).join('.');
}

function tableNode(database: string, schema: string, table: CatalogTable): CatalogTableNode {
	return {
		database,
		schema,
		name: table.name,
		label: qualified(database, schema, table.name),
		table
	};
}

/**
 * Groups tables into a tree. When the catalog shape has no database metadata,
 * the flat session catalog becomes one database with one `public` schema.
 */
export function buildCatalogTree(
	tables: readonly CatalogTable[],
	databases?: readonly BatchDatabase[] | null,
	fallbackDatabase = 'catalog',
	fallbackDialect = 'postgres'
): CatalogDatabaseNode[] {
	if (databases && databases.length > 0) {
		return databases.map((db) => ({
			name: db.name,
			label: qualified(db.name),
			dialect: db.dialect || fallbackDialect,
			schemas: (db.schemas ?? []).map((schema) => ({
				name: schema.name,
				label: qualified(db.name, schema.name),
				tables: (schema.tables ?? []).map((table) => tableNode(db.name, schema.name, table))
			}))
		}));
	}

	return [
		{
			name: fallbackDatabase,
			label: qualified(fallbackDatabase),
			dialect: fallbackDialect,
			schemas: [
				{
					name: 'public',
					label: qualified(fallbackDatabase, 'public'),
					tables: tables.map((table) => tableNode(fallbackDatabase, 'public', table))
				}
			]
		}
	];
}

export function findTable(
	tree: readonly CatalogDatabaseNode[],
	label: string | null
): CatalogTableNode | undefined {
	if (!label) return undefined;
	for (const database of tree) {
		for (const schema of database.schemas) {
			const table = schema.tables.find((node) => node.label === label);
			if (table) return table;
		}
	}
	return undefined;
}

export function flattenTree(tree: readonly CatalogDatabaseNode[]): CatalogTableNode[] {
	return tree.flatMap((database) => database.schemas.flatMap((schema) => schema.tables));
}
