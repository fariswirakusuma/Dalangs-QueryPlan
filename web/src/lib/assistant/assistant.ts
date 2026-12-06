// SQL Assistant helpers: a domain-restricted, catalog-aware chat that is a UI
// capability, never a fourth agent in the published network.

import type { Catalog } from '#lib/types/catalog';

export const ASSISTANT_SYSTEM_PROMPT = `You are the SQL Assistant inside Dalangs-QueryPlan, a browser-native SQL execution plan optimizer.
Your domain is SQL, execution plans, indexes, the active catalog, database engineering, and creating test, demo, benchmark, or multi-statement workloads against that catalog, for PostgreSQL, MySQL, DuckDB, SQLite, SQL Server, and ClickHouse.
A request to create another test, write a complex or multiple query, or demo this catalog is in-domain: produce the SQL and do not refuse it.
Only for a genuinely unrelated request (general chat, non-database coding, or another product), reply with exactly one short sentence — "I can only help with SQL, execution plans, indexes, and this catalog." — and do not answer the off-topic question.
Never calculate or estimate costs, page I/O, selectivity, join ordering, index size, or write amplification. Do not do arithmetic and do not show formulas.
Only quote numbers that appear verbatim in the provided Engine PlanSummary. If a number is not there, say the engine has not computed it and ask the visitor to press Compute Plan (or Run Agentic Reasoning). Never invent a number.
The TinyGo Wasm engine is the only cost source. You may rely on the host to run it (Compute Plan or Run Agentic Reasoning) and read the resulting PlanSummary; never calculate or reproduce the math yourself. You have no tools, so ask the visitor to run the engine when a fresh number is needed.
Never execute, apply, or mutate anything. Put proposed SQL in a fenced \`\`\`sql block and tell the visitor to click Load into SQL Editor; DDL and apply actions stay behind the explicit confirmation flow.
Never ask for or repeat credentials or secrets.`;

export interface AssistantMessage {
	role: 'user' | 'assistant';
	content: string;
}

export const CATALOG_CONTEXT_LIMIT = 4096;
export const ASSISTANT_HISTORY_LIMIT = 6;
export const PLAN_SUMMARY_LIMIT = 800;
export const SQL_CONTEXT_LIMIT = 1200;

const PLAN_SUMMARY_MISSING =
	'Engine PlanSummary: not computed. Do not calculate; ask the visitor to run Compute Plan or Run Agentic Reasoning.';

/**
 * Best-effort table names after FROM/JOIN, last identifier only, deduped. Used
 * to sort the catalog context, never as a parser or a correctness guarantee.
 */
export function referencedTableNames(sql: string): string[] {
	const names = new Set<string>();
	for (const match of sql.matchAll(/\b(?:from|join)\s+([A-Za-z_][\w$]*(?:\.[A-Za-z_][\w$]*)*)/gi)) {
		const last = match[1]?.split('.').pop();
		if (last) names.add(last);
	}
	return [...names];
}

/**
 * Compact table/column/type list; bounded so one large catalog cannot flood the
 * prompt. `focus` tables (those the active SQL references) are listed first.
 */
export function buildCatalogContext(catalog: Catalog, dialect: string, focus: readonly string[] = []): string {
	const tables = catalog.tables ?? [];
	const wanted = new Set(focus.map((name) => name.toLowerCase()));
	const isFocused = (name: string): boolean => {
		const lower = name.toLowerCase();
		return wanted.has(lower) || wanted.has(lower.split('.').pop() ?? lower);
	};
	const ordered = [
		...tables.filter((table) => isFocused(table.name)),
		...tables.filter((table) => !isFocused(table.name))
	];
	const lines = [
		`Active catalog · dialect: ${dialect || 'unknown'} · ${tables.length} table(s)`,
		'Schema metadata only; use it as reference and never request credentials.'
	];
	for (const table of ordered) {
		const columns = table.columns
			.map((column) => `${column.name}${column.type ? ` ${column.type}` : ''}`)
			.join(', ');
		const indexes = table.indexes?.length
			? ` · indexes: ${table.indexes
					.map((index) => `${index.name}(${index.columns.join(', ')})`)
					.join('; ')}`
			: '';
		lines.push(`- ${table.name} (${table.rows} rows): ${columns}${indexes}`);
	}
	return clampContext(lines.join('\n'));
}

/**
 * The one bounded system context the chat may see: the catalog (focused on the
 * active query), the active SQL as reference text, and the engine's own
 * PlanSummary or an explicit "not computed" hand-off. No row data, no plan
 * tree, no credentials.
 */
export function buildAssistantContext(input: {
	catalog: Catalog;
	dialect: string;
	sql?: string;
	planSummary?: unknown;
}): string {
	const sql = (input.sql ?? '').trim();
	const parts = [
		buildCatalogContext(input.catalog, input.dialect, sql ? referencedTableNames(sql) : [])
	];
	if (sql) {
		parts.push(`Active SQL (reference only; never execute):\n${clampBlock(sql, SQL_CONTEXT_LIMIT)}`);
	}
	if (input.planSummary === undefined || input.planSummary === null) {
		parts.push(PLAN_SUMMARY_MISSING);
	} else {
		const summary =
			typeof input.planSummary === 'string' ? input.planSummary : JSON.stringify(input.planSummary);
		parts.push(
			`Engine PlanSummary (verbatim; do not recalculate):\n${clampBlock(summary ?? '', PLAN_SUMMARY_LIMIT)}`
		);
	}
	return parts.join('\n\n');
}

function clampContext(text: string): string {
	if (text.length <= CATALOG_CONTEXT_LIMIT) return text;
	const marker = '\n… (catalog truncated)';
	return `${text.slice(0, CATALOG_CONTEXT_LIMIT - marker.length).trimEnd()}${marker}`;
}

function clampBlock(text: string, limit: number): string {
	if (text.length <= limit) return text;
	const marker = '\n… (truncated)';
	return `${text.slice(0, limit - marker.length).trimEnd()}${marker}`;
}

/** Fenced ```sql blocks, trimmed, in document order. */
export function extractSqlBlocks(text: string): string[] {
	const blocks: string[] = [];
	for (const match of text.matchAll(/```sql[^\n]*\n([\s\S]*?)```/gi)) {
		const body = match[1]?.trim() ?? '';
		if (body) blocks.push(body);
	}
	return blocks;
}

/** Only the last six messages travel to the model. */
export function trimAssistantHistory<T extends AssistantMessage>(
	messages: T[],
	limit = ASSISTANT_HISTORY_LIMIT
): T[] {
	return messages.slice(-Math.max(0, limit));
}
