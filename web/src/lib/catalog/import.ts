// Catalog import helpers shared by the panel and the session: file/zip reading,
// ATTACH credential stripping (defense in depth; the engine also ignores the
// URI), and the database/table declarations an uploaded script makes.

import type { DiscoveredDatabase } from '#lib/types/plan';
import type { CatalogTarget } from './tree';
import { readZip } from './zipReader';

export interface CatalogImportFile {
	name: string;
	content: string;
}

export type CatalogImportMode = 'replace' | 'merge';

/** What the importer reports back; a non-null error mutates nothing. */
export interface CatalogImportResult {
	error: string | null;
	files: number;
	databases: number;
	tables?: number;
	dialect?: string;
	/** Statements the DDL-only importer skips; they are never executed. */
	ignored?: number;
	/** True when the Go classifier found a destructive statement. */
	destructive?: boolean;
}

export type TablePlacement = Partial<CatalogTarget>;

/** A `CREATE SCHEMA` target; a bare name attaches to the first declared database. */
export interface SchemaPlacement {
	database?: string;
	schema: string;
}

const URI_CREDENTIAL =
	/(password|passwd|pwd|token|secret|credential|api[_-]?key|access[_-]?key|private[_-]?key)/i;
const ATTACH_URI = /(\battach\s+(?:database\s+)?')([^']*)(')/gi;
const ATTACH_DB = /\battach\s+(?:database\s+)?'[^']*'\s+as\s+([a-z_][a-z0-9_$]*)\s*(?:\(([^)]*)\))?/gi;
const ATTACH_TYPE = /\btype\s+([a-z][a-z0-9_]*)\b/i;
const CREATE_DB = /\bcreate\s+database\s+(?:if\s+not\s+exists\s+)?([a-z_][a-z0-9_$]*)/gi;
const CREATE_TABLE =
	/\bcreate\s+(?:or\s+replace\s+)?table\s+(?:if\s+not\s+exists\s+)?("[^"]+"|`[^`]+`|\[[^\]]+\]|[\w.$]+)/gi;
const CREATE_SCHEMA =
	/\bcreate\s+schema\s+(?:if\s+not\s+exists\s+)?("[^"]+"|`[^`]+`|\[[^\]]+\]|[\w$]+)(?:\s*\.\s*("[^"]+"|`[^`]+`|\[[^\]]+\]|[\w$]+))?/gi;

/** Removes userinfo and credential query params from every ATTACH URI. */
export function stripAttachCredentials(sql: string): string {
	return sql.replace(ATTACH_URI, (_match, prefix: string, uri: string, suffix: string) => {
		return `${prefix}${scrubUri(uri)}${suffix}`;
	});
}

function scrubUri(uri: string): string {
	const [beforeHash, hash] = uri.split('#', 2);
	const [path, query] = beforeHash.split('?', 2);
	const cleaned = path.replace(/^([a-z][a-z0-9+.-]*:\/\/|\/\/)?[^/?#@]*@/i, '$1');
	const kept = (query ?? '')
		.split('&')
		.filter((pair) => pair && !URI_CREDENTIAL.test(decodeKey(pair.split('=', 1)[0])));
	const queryPart = kept.length > 0 ? `?${kept.join('&')}` : '';
	return `${cleaned}${queryPart}${hash === undefined ? '' : `#${hash}`}`;
}

function decodeKey(value: string): string {
	try {
		return decodeURIComponent(value);
	} catch {
		return value;
	}
}

/** ATTACH drivers default to DuckDB; CREATE DATABASE defaults to Postgres. */
function normalizeDialect(value: string | undefined): string | undefined {
	const dialect = value?.trim().toLowerCase();
	if (!dialect) return undefined;
	if (dialect === 'postgresql') return 'postgres';
	if (dialect === 'mariadb') return 'mysql';
	return dialect;
}

/** The databases an imported script declares, in first-seen order. */
export function declaredDatabases(sql: string): DiscoveredDatabase[] {
	const hits: { at: number; database: DiscoveredDatabase }[] = [];
	for (const match of sql.matchAll(ATTACH_DB)) {
		const type = match[2]?.match(ATTACH_TYPE)?.[1];
		hits.push({
			at: match.index ?? 0,
			database: { name: match[1], dialect: normalizeDialect(type) ?? 'duckdb' }
		});
	}
	for (const match of sql.matchAll(CREATE_DB)) {
		hits.push({
			at: match.index ?? 0,
			database: { name: match[1], dialect: 'postgres' }
		});
	}
	const found = new Map<string, DiscoveredDatabase>();
	for (const hit of hits.sort((left, right) => left.at - right.at)) {
		if (!found.has(hit.database.name)) found.set(hit.database.name, hit.database);
	}
	return [...found.values()];
}

/**
 * Best-effort placement of `CREATE TABLE` targets, keyed by the table name the
 * engine parser reports (it keeps only the last identifier segment).
 */
export function declaredTableTargets(sql: string): Record<string, TablePlacement> {
	const out: Record<string, TablePlacement> = {};
	for (const match of sql.matchAll(CREATE_TABLE)) {
		const parts = match[1].split('.').map(unquote);
		const table = parts[parts.length - 1];
		if (!table) continue;
		if (parts.length >= 3) {
			out[table] = { database: parts[parts.length - 3], schema: parts[parts.length - 2] };
		} else if (parts.length === 2) {
			out[table] = { schema: parts[0] };
		} else {
			out[table] = { schema: 'public' };
		}
	}
	return out;
}

function unquote(value: string): string {
	return value.replace(/^["`[]|["`\]]$/g, '');
}

/** The schemas a script declares; `db.schema` keeps the database segment. */
export function declaredSchemas(sql: string): SchemaPlacement[] {
	const out: SchemaPlacement[] = [];
	for (const match of sql.matchAll(CREATE_SCHEMA)) {
		const first = unquote(match[1]);
		if (!first) continue;
		const second = match[2] ? unquote(match[2]) : '';
		out.push(second ? { database: first, schema: second } : { schema: first });
	}
	return out;
}

function extension(name: string): string {
	const base = name.split(/[\\/]/).pop() ?? name;
	const dot = base.lastIndexOf('.');
	return dot >= 0 ? base.slice(dot).toLowerCase() : '';
}

/** Reads .sql/.csv files and the .sql/.csv entries of .zip files. */
export async function readCatalogFiles(files: Iterable<File>): Promise<CatalogImportFile[]> {
	const out: CatalogImportFile[] = [];
	for (const file of files) {
		const kind = extension(file.name);
		if (kind === '.zip') {
			const entries = await readZip(await file.arrayBuffer());
			for (const entry of entries) {
				const entryKind = extension(entry.name);
				if (entryKind === '.sql' || entryKind === '.csv') {
					out.push({ name: entry.name, content: entry.text });
				}
			}
		} else if (kind === '.sql' || kind === '.csv') {
			out.push({ name: file.name, content: await file.text() });
		}
	}
	return out;
}
