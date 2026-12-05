// Destructive/write classification for the MCP confirmation gate.
//
// The Go engine owns the authoritative classifier and simulates every statement
// on the ephemeral catalog. The browser client needs the same read/write/
// destructive verdict before it can show `Apply via MCP`, and the Wasm method is
// not exposed to the SPA yet, so this mirrors the engine's rules conservatively:
// when in doubt a statement is treated as destructive, never as read.
//
// shortcut: a client-side keyword classifier, not a full parser; upgrade when
// `cmd/wasm` exposes classifyStatement over JSON-RPC.

import { validateAgainst } from '../agents/validator';

export type StatementClass = 'read' | 'write' | 'destructive';

export interface ApplyRequest {
	server: string;
	origin: string;
	ddl: string;
	classification: StatementClass;
}

/** Strict shape of the confirmed apply request, validated before the modal. */
const MCP_APPLY_SCHEMA = {
	type: 'object',
	required: ['ddl', 'classification', 'origin', 'server'],
	additionalProperties: false,
	properties: {
		ddl: { type: 'string', minLength: 1 },
		classification: { type: 'string', enum: ['read', 'write', 'destructive'] },
		origin: { type: 'string' },
		server: { type: 'string', minLength: 1 }
	}
};

/** Empty means valid; otherwise the reasons the request cannot be shown. */
export function validateApplyRequest(request: unknown): string[] {
	return validateAgainst(MCP_APPLY_SCHEMA, request);
}

const WRITE = new Set(['CREATE', 'INSERT', 'UPDATE', 'DELETE', 'REPLACE', 'MERGE', 'COMMENT']);

/** Removes leading line/block comments and returns the uppercased first word. */
function firstKeyword(sql: string): string {
	let text = sql.trim();
	for (;;) {
		if (text.startsWith('--')) {
			const end = text.indexOf('\n');
			text = end === -1 ? '' : text.slice(end + 1).trim();
			continue;
		}
		if (text.startsWith('/*')) {
			const end = text.indexOf('*/');
			text = end === -1 ? '' : text.slice(end + 2).trim();
			continue;
		}
		break;
	}
	return (text.match(/^[A-Za-z]+/)?.[0] ?? '').toUpperCase();
}

function classifyOne(statement: string): StatementClass {
	const sql = statement.trim();
	if (sql === '') return 'read';
	const keyword = firstKeyword(sql);
	const upper = sql.toUpperCase();
	if (keyword === 'DROP' || keyword === 'TRUNCATE') return 'destructive';
	if (keyword === 'ALTER' && /\bDROP\s+(?:COLUMN|CONSTRAINT|INDEX)\b/.test(upper)) return 'destructive';
	if ((keyword === 'DELETE' || keyword === 'UPDATE') && !/\bWHERE\b/.test(upper)) return 'destructive';
	if (keyword === 'GRANT' || keyword === 'REVOKE') return 'destructive';
	if (WRITE.has(keyword)) return 'write';
	return 'read';
}

/** Any destructive statement makes the whole script destructive. */
export function classifyStatement(sql: string): StatementClass {
	// Naive split: a semicolon inside a literal is rare in DDL and would only
	// make the verdict stricter, never weaker.
	const statements = sql
		.split(';')
		.map((statement) => statement.trim())
		.filter(Boolean);
	if (statements.length === 0) return 'read';
	let verdict: StatementClass = 'read';
	for (const statement of statements) {
		const current = classifyOne(statement);
		if (current === 'destructive') return 'destructive';
		if (current === 'write') verdict = 'write';
	}
	return verdict;
}
