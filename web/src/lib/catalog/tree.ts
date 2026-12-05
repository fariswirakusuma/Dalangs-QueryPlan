// Catalog tree helpers: group a preset or the live session catalog into the
// Database [dialect] -> Schema -> Table shape the UI renders. Pure functions so
// the tree and its labels are testable without mounting a component.

import type { Catalog, CatalogTable } from '#lib/types/catalog';
import type { BatchDatabase } from '#lib/types/plan';

export interface CatalogTarget {
	database: string;
	schema: string;
}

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

/**
 * The single hierarchy the UI renders: a base federation/preset filtered to
 * the live flat catalog, plus databases and schemas attached this session, plus
 * flat tables placed under a chosen `db.schema` (or the first one).
 *
 * The flat catalog stays canonical, so deleting a table removes it from the
 * tree even when the base preset still carries it.
 */
export function mergeCatalogHierarchy(options: {
	tables: readonly CatalogTable[];
	databases?: readonly BatchDatabase[] | null;
	attached?: readonly BatchDatabase[] | null;
	placements?: Record<string, CatalogTarget>;
	fallbackDatabase?: string;
	fallbackDialect?: string;
}): BatchDatabase[] {
	const {
		tables,
		databases,
		attached,
		placements = {},
		fallbackDatabase = 'catalog',
		fallbackDialect = 'postgres'
	} = options;

	const base: BatchDatabase[] =
		databases && databases.length > 0
			? databases.map((database) => ({
					name: database.name,
					dialect: database.dialect || fallbackDialect,
					schemas: (database.schemas ?? []).map((schema) => ({ name: schema.name, tables: [] }))
				}))
			: [
					{
						name: fallbackDatabase,
						dialect: fallbackDialect,
						schemas: [{ name: 'public', tables: [] }]
					}
				];

	for (const extra of attached ?? []) {
		let database = base.find((candidate) => candidate.name === extra.name);
		if (!database) {
			database = {
				name: extra.name,
				dialect: extra.dialect || fallbackDialect,
				schemas: []
			};
			base.push(database);
		}
		for (const schema of extra.schemas ?? []) {
			if (!database.schemas.some((candidate) => candidate.name === schema.name)) {
				database.schemas.push({ name: schema.name, tables: [] });
			}
		}
	}

	const live = new Map(tables.map((table) => [table.name, table] as const));
	const placed = new Set<string>();
	// Base tables must exist in the live flat catalog, or a preset would keep
	// showing a table the visitor deleted.
	for (const database of base) {
		for (const schema of database.schemas) {
			const source = databases?.find((candidate) => candidate.name === database.name);
			const sourceSchema = source?.schemas?.find((candidate) => candidate.name === schema.name);
			for (const table of sourceSchema?.tables ?? []) {
				const current = live.get(table.name);
				if (!current || placed.has(table.name)) continue;
				schema.tables.push(current);
				placed.add(table.name);
			}
		}
	}

	for (const table of tables) {
		if (placed.has(table.name)) continue;
		const target = placements[table.name];
		let database = target && base.find((candidate) => candidate.name === target.database);
		if (!database) database = base[0];
		let schema = target && database.schemas.find((candidate) => candidate.name === target.schema);
		if (!schema) {
			schema = database.schemas[0];
			if (!schema) {
				schema = { name: 'public', tables: [] };
				database.schemas.push(schema);
			}
		}
		schema.tables.push(table);
		placed.add(table.name);
	}

	return base;
}

/**
 * The flat catalog a Wasm action reads: the live tables plus the qualified
 * spelling of every tree placement, so SQL written as `schema.table` or
 * `db.schema.table` resolves. Aliases are derived per call and never enter the
 * tree, so the UI still shows each table once.
 *
 * shortcut: aliases triple the batch's single schema, so ~84+ tables in a
 * non-public schema can exceed the 250-table request cap; pass the tree
 * hierarchy to the batch when imports that large are supported.
 */
export function withQualifiedAliases(
	tables: readonly CatalogTable[],
	databases: readonly BatchDatabase[],
	batchDatabase = 'dalangs'
): Catalog {
	const out = [...tables];
	const seen = new Set(tables.map((table) => table.name));
	const add = (name: string, table: CatalogTable): void => {
		if (seen.has(name)) return;
		seen.add(name);
		out.push({ ...table, name });
	};

	for (const database of databases) {
		for (const schema of database.schemas ?? []) {
			for (const table of schema.tables ?? []) {
				// The batch already stores every table under `<batchDatabase>.public`,
				// so adding that spelling again would make it ambiguous in the engine.
				if (schema.name === 'public' && database.name === batchDatabase) continue;
				if (schema.name !== 'public') add(`${schema.name}.${table.name}`, table);
				add(`${database.name}.${schema.name}.${table.name}`, table);
			}
		}
	}
	return { tables: out };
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
