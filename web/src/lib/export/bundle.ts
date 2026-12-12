// Client-side SQL + audit export bundle.
//
// Generated from the already-computed Wasm plan and the session's audit trail,
// so there is no server round trip and no credential read. The receipt picks
// explicit fields only and redacts credential-shaped keys, so a token cannot be
// carried out even if a caller passes a larger audit object.

import type { PlanResult } from '#lib/types/plan';
import type { McpActionReceipt } from '#lib/mcp/apply';
import { quoteIdentifier } from './schema';
import { zipFiles, type ExportFile } from './zip';

export type { ExportFile };

export interface AcceptedIndex {
	name: string;
	table?: string;
	columns: string[];
	unique?: boolean;
}

export interface ExportBundleInput {
	plan?: PlanResult | null;
	projection?: {
		candidates_evaluated?: Array<Record<string, unknown>>;
		delta_percent?: number;
	} | null;
	summary?: { plan_summary?: string } | string | null;
	model?: { mode?: string; model?: string; router?: string } | null;
	audit?: Record<string, unknown>;
	/** Reviewed MCP proposals and what each one actually did. */
	actions?: McpActionReceipt[];
	dialect?: string;
	generatedAt?: string;
}

export interface ExportBundle {
	'migration_up.sql': string;
	'migration_down.sql': string;
	'audit_receipt.json': string;
}

const CREDENTIAL_KEY = /(key|token|secret|password|credential|authorization|bearer)/i;
const CREDENTIAL_VALUE = /^(sk|pk|ghp|xox[baprs])[-_]|^bearer\s+/i;

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function pickString(value: unknown): string | undefined {
	return typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined;
}

function pickNumber(value: unknown): number | undefined {
	return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

function hasUnsupportedPredicate(index: object): boolean {
	return ['predicate', 'where', 'filter'].some((key) => Object.hasOwn(index, key));
}

function fromEvaluated(raw: unknown): AcceptedIndex | null {
	if (!isRecord(raw)) return null;
	const index = isRecord(raw.index) ? raw.index : raw;
	// Partial/expression indexes need dialect-specific predicate rendering. Do
	// not silently turn one into a broader index or emit its raw SQL.
	if (hasUnsupportedPredicate(index)) return null;
	const name = pickString(index.name);
	const columns = Array.isArray(index.columns)
		? index.columns.map((column) => pickString(column)).filter((column): column is string => Boolean(column))
		: [];
	if (!name || columns.length === 0) return null;
	return {
		name,
		columns,
		...(pickString(index.table) ? { table: pickString(index.table) } : {}),
		...(typeof index.unique === 'boolean' ? { unique: index.unique } : {})
	};
}

/** Accepted candidates from the Wasm verifier, falling back to its recommendation. */
function acceptedIndexes(input: ExportBundleInput): AcceptedIndex[] {
	const evaluated = input.projection?.candidates_evaluated ?? [];
	if (evaluated.length > 0) {
		return evaluated
			.filter((candidate) => candidate?.status === 'Accepted')
			// A 0% index must never reach a migration: it only adds write cost.
			.filter((candidate) => {
				const reduction = pickNumber(candidate?.costReductionPct);
				return reduction === undefined || reduction > 0;
			})
			.map(fromEvaluated)
			.filter((index): index is AcceptedIndex => index !== null);
	}

	// No verifier detail: the engine only recommends a winner that lowers cost.
	if ((input.plan?.deltaPercent ?? 0) <= 0) return [];
	const recommended = (input.plan?.recommended ?? []).filter((index) => !hasUnsupportedPredicate(index));
	return recommended.map((index) => ({
		name: index.name,
		columns: [...index.columns],
		...(index.table ? { table: index.table } : {}),
		...(index.unique === undefined ? {} : { unique: index.unique })
	}));
}

function upStatement(index: AcceptedIndex, dialect: string): string {
	const name = quoteIdentifier(index.name, dialect);
	const columns = index.columns.map((column) => quoteIdentifier(column, dialect)).join(', ');
	const table = index.table ? quoteIdentifier(index.table, dialect) : '<table>';
	return `CREATE ${index.unique ? 'UNIQUE ' : ''}INDEX ${name} ON ${table} (${columns})`;
}

function downStatement(index: AcceptedIndex, dialect: string): string {
	const name = quoteIdentifier(index.name, dialect);
	if (dialect === 'mysql') {
		const table = index.table ? quoteIdentifier(index.table, dialect) : '<table>';
		return `DROP INDEX ${name} ON ${table}`;
	}
	if (dialect === 'clickhouse' && index.table) {
		return `ALTER TABLE ${quoteIdentifier(index.table, dialect)} DROP INDEX ${name}`;
	}
	return `DROP INDEX IF EXISTS ${name}`;
}

function header(title: string, dialect: string, generatedAt: string, count: number): string {
	return [
		`-- Dalangs QueryPlan · ${title}`,
		`-- Worldwide Agentic Web MVP Profile 0.3 · generated ${generatedAt}`,
		`-- dialect: ${dialect} · ${count} accepted candidate(s)`,
		''
	].join('\n');
}

function migrationUp(accepted: AcceptedIndex[], dialect: string, at: string): string {
	const body =
		accepted.length === 0
			? '-- No accepted index candidates; no migration statement was generated.\n'
			: accepted.map((index) => `${upStatement(index, dialect)};`).join('\n') + '\n';
	return `${header('migration_up.sql', dialect, at, accepted.length)}${body}`;
}

function migrationDown(accepted: AcceptedIndex[], dialect: string, at: string): string {
	const body =
		accepted.length === 0
			? '-- No accepted index candidates; nothing to roll back.\n'
			: [...accepted].reverse().map((index) => `${downStatement(index, dialect)};`).join('\n') + '\n';
	return `${header('migration_down.sql', dialect, at, accepted.length)}${body}`;
}

/** Drops credential-shaped keys/values from the audit trail before it is written. */
function redactSecrets(value: unknown): unknown {
	if (Array.isArray(value)) return value.map(redactSecrets);
	if (!isRecord(value)) {
		if (typeof value === 'string') {
			if (CREDENTIAL_VALUE.test(value.trim())) return '[redacted]';
			return scrubUrl(value);
		}
		return value;
	}
	const out: Record<string, unknown> = {};
	for (const [key, entry] of Object.entries(value)) {
		if (CREDENTIAL_KEY.test(key)) continue;
		out[key] = redactSecrets(entry);
	}
	return out;
}

/** A destination URL may carry a token in its query; scrub those values. */
function scrubUrl(value: string): string {
	try {
		const url = new URL(value);
		let changed = false;
		for (const key of [...url.searchParams.keys()]) {
			if (CREDENTIAL_KEY.test(key)) {
				url.searchParams.set(key, '[redacted]');
				changed = true;
			}
		}
		return changed ? url.toString() : value;
	} catch {
		return value;
	}
}

function receipt(input: ExportBundleInput, accepted: AcceptedIndex[], dialect: string, at: string): Record<string, unknown> {
	const plan = input.plan;
	const summary =
		typeof input.summary === 'string'
			? input.summary
			: (pickString(input.summary?.plan_summary) ?? '');
	const rejected = (input.projection?.candidates_evaluated ?? [])
		.filter((candidate) => candidate?.status === 'Rejected')
		.map((candidate) => {
			const index = isRecord(candidate.index) ? candidate.index : candidate;
			return {
				name: pickString(index.name) ?? 'candidate',
				...(pickString(index.table) ? { table: pickString(index.table) } : {}),
				reason: pickString(candidate.reason) ?? 'rejected by the Wasm verifier'
			};
		});

	return {
		bundle_version: '1.0',
		profile: 'Worldwide Agentic Web MVP 0.3',
		generated_at: at,
		dialect,
		plan_summary: summary,
		plan: {
			before_cost: pickNumber(plan?.before.total) ?? null,
			after_cost: pickNumber(plan?.after.total) ?? null,
			delta_percent: pickNumber(plan?.deltaPercent) ?? pickNumber(input.projection?.delta_percent) ?? null,
			access_path_before: pickString(plan?.before.root.op) ?? null,
			access_path_after: pickString(plan?.after.root.op) ?? null
		},
		candidates: {
			accepted: accepted.map((index) => ({
				name: index.name,
				...(index.table ? { table: index.table } : {}),
				columns: [...index.columns],
				...(index.unique === undefined ? {} : { unique: index.unique })
			})),
			rejected
		},
		migration: { up: 'migration_up.sql', down: 'migration_down.sql' },
		// The proposal -> receipt binding: request id, digest of the reviewed
		// arguments, target, classification, and the real outcome.
		actions: redactSecrets(input.actions ?? []),
		model: {
			mode: pickString(input.model?.mode) ?? 'deterministic',
			model: pickString(input.model?.model) ?? null,
			router: pickString(input.model?.router) ?? null
		},
		audit_trail: redactSecrets(input.audit ?? {}),
		credentials_included: false
	};
}

export function buildExportBundle(input: ExportBundleInput): ExportBundle {
	const dialect = (input.dialect ?? 'postgres').trim().toLowerCase() || 'postgres';
	const at = input.generatedAt ?? new Date().toISOString();
	const accepted = acceptedIndexes(input);
	return {
		'migration_up.sql': migrationUp(accepted, dialect, at),
		'migration_down.sql': migrationDown(accepted, dialect, at),
		'audit_receipt.json': `${JSON.stringify(receipt(input, accepted, dialect, at), null, 2)}\n`
	};
}

export function bundleFiles(bundle: ExportBundle): ExportFile[] {
	return [
		{ name: 'migration_up.sql', content: bundle['migration_up.sql'] },
		{ name: 'migration_down.sql', content: bundle['migration_down.sql'] },
		{ name: 'audit_receipt.json', content: bundle['audit_receipt.json'] }
	];
}

/**
 * Zip contents: the migration/receipt trio plus schema.sql when the catalog has
 * one. schema.sql describes every current index; migration_up.sql stays
 * accepted-only (CostReductionPct > 0), so the two files differ on purpose.
 */
export function archiveFiles(files: ExportFile[], schema: ExportFile | null): ExportFile[] {
	return schema ? [...files, schema] : files;
}

/** One Blob download; the object URL is revoked after the click is queued. */
function saveBlob(blob: Blob, name: string): void {
	const url = URL.createObjectURL(blob);
	const link = document.createElement('a');
	link.href = url;
	link.download = name;
	link.rel = 'noopener';
	document.body.append(link);
	link.click();
	link.remove();
	setTimeout(() => URL.revokeObjectURL(url), 0);
}

/** Three separate downloads: the original behaviour, kept behind the menu. */
export function downloadFiles(files: ExportFile[]): void {
	for (const file of files) {
		const blob = new Blob([file.content], {
			type: file.name.endsWith('.json') ? 'application/json' : 'text/plain'
		});
		saveBlob(blob, file.name);
	}
}

/** Every file in one store-only zip, so the browser does not block downloads. */
export function downloadZip(files: ExportFile[], name = 'dalangs-sql-audit.zip'): void {
	saveBlob(zipFiles(files), name);
}
