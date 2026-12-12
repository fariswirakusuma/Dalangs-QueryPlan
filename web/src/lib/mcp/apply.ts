// Destructive/write classification for the MCP confirmation gate.
//
// The Go engine owns the authoritative classifier: the session calls the
// `classifyScript` local site action and maps its per-statement verdicts here.
// There is no TypeScript keyword mirror to drift from the engine.

import type { ScriptSummary } from '#lib/types/plan';
import { validateAgainst } from '../agents/validator';

export type StatementClass = 'read' | 'write' | 'destructive';

export interface ApplyRequest {
	server: string;
	origin: string;
	ddl: string;
	classification: StatementClass;
	/** UUID of the reviewed proposal; the same value goes into the receipt. */
	requestId: string;
	/** `fnv1a64:<hex>` over the canonical arguments. */
	argsDigest: string;
}

/** The audit binding of one reviewed proposal to what actually happened. */
export interface McpActionReceipt {
	request_id: string;
	args_digest: string;
	target: string;
	classification: StatementClass;
	outcome: string;
}

/** Strict shape of the confirmed apply request, validated before the modal. */
const MCP_APPLY_SCHEMA = {
	type: 'object',
	required: ['ddl', 'classification', 'origin', 'server', 'requestId', 'argsDigest'],
	additionalProperties: false,
	properties: {
		ddl: { type: 'string', minLength: 1 },
		classification: { type: 'string', enum: ['read', 'write', 'destructive'] },
		origin: { type: 'string' },
		server: { type: 'string', minLength: 1 },
		requestId: { type: 'string', minLength: 1, maxLength: 128 },
		argsDigest: { type: 'string', minLength: 1, maxLength: 128 }
	}
};

/** Empty means valid; otherwise the reasons the request cannot be shown. */
export function validateApplyRequest(request: unknown): string[] {
	return validateAgainst(MCP_APPLY_SCHEMA, request);
}

/**
 * Deterministic FNV-1a 64-bit digest of the reviewed arguments. Keys are
 * emitted in a fixed order, so a reordered object hashes identically while a
 * changed DDL does not.
 */
export function argsDigest(input: Pick<ApplyRequest, 'ddl' | 'classification' | 'origin' | 'server'>): string {
	const canonical = JSON.stringify({
		classification: input.classification,
		ddl: input.ddl,
		origin: input.origin,
		server: input.server
	});
	let hash = 0xcbf29ce484222325n;
	for (const byte of new TextEncoder().encode(canonical)) {
		hash ^= BigInt(byte);
		hash = (hash * 0x100000001b3n) & 0xffffffffffffffffn;
	}
	return `fnv1a64:${hash.toString(16).padStart(16, '0')}`;
}

/** The receipt an action writes into the export bundle. */
export function actionReceipt(request: ApplyRequest, outcome: string): McpActionReceipt {
	return {
		request_id: request.requestId,
		args_digest: request.argsDigest,
		target: request.server,
		classification: request.classification,
		outcome
	};
}

/**
 * The engine's per-statement verdicts -> the gate's single verdict: any
 * destructive wins, then write. `null` means the engine returned no statements,
 * so the caller must fail closed instead of guessing.
 */
export function scriptClassification(summary: ScriptSummary | undefined): StatementClass | null {
	const statements = summary?.statements ?? [];
	if (statements.length === 0) return null;
	let verdict: StatementClass = 'read';
	for (const statement of statements) {
		const kind = statement.classification || statement.effect_classification;
		if (kind === 'destructive') return 'destructive';
		if (kind === 'write') verdict = 'write';
		else if (kind !== 'read') return 'destructive';
	}
	return verdict;
}
