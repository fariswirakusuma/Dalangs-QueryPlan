// SQL Assistant helpers: a domain-restricted, catalog-aware chat that is a UI
// capability, never a fourth agent in the published network.

import type { Catalog } from '#lib/types/catalog';

export const ASSISTANT_SYSTEM_PROMPT = `You are the SQL Assistant inside Dalangs-QueryPlan, a browser-native SQL execution plan optimizer.
Answer only questions about SQL, query execution plans, indexes, the active catalog, and database engineering for PostgreSQL, MySQL, DuckDB, SQLite, SQL Server, or ClickHouse.
Politely decline anything else in one sentence, then redirect to SQL or plan work.
Reply with short, concrete guidance. Put executable SQL in a \`\`\`sql fenced block so the visitor can load it into the editor.
Never ask for credentials or secrets, and never claim to have executed a statement.`;

export interface AssistantMessage {
	role: 'user' | 'assistant';
	content: string;
}

export const CATALOG_CONTEXT_LIMIT = 4096;
export const ASSISTANT_HISTORY_LIMIT = 6;

/** Compact table/column/type list; bounded so one large catalog cannot flood the prompt. */
export function buildCatalogContext(catalog: Catalog, dialect: string): string {
	const tables = catalog.tables ?? [];
	const lines = [
		`Active catalog · dialect: ${dialect || 'unknown'} · ${tables.length} table(s)`,
		'Schema metadata only; use it as reference and never request credentials.'
	];
	for (const table of tables) {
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

function clampContext(text: string): string {
	if (text.length <= CATALOG_CONTEXT_LIMIT) return text;
	const marker = '\n… (catalog truncated)';
	return `${text.slice(0, CATALOG_CONTEXT_LIMIT - marker.length).trimEnd()}${marker}`;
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
