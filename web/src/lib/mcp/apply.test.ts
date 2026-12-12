import { describe, expect, it } from 'vitest';
import { actionReceipt, argsDigest, scriptClassification, validateApplyRequest } from './apply';
import type { ScriptSummary } from '#lib/types/plan';

const summary = (
	...kinds: ScriptSummary['statements'][number]['effect_classification'][]
): ScriptSummary => ({
	statements: kinds.map((kind, index) => ({ statement_index: index, kind: '', effect_classification: kind })),
	read: kinds.filter((kind) => kind === 'read').length,
	write: kinds.filter((kind) => kind === 'write').length,
	destructive: kinds.filter((kind) => kind === 'destructive').length,
	ignored: 0
});

describe('MCP statement classification', () => {
	it('reads the engine verdicts instead of re-classifying in TypeScript', () => {
		expect(scriptClassification(summary('read', 'read'))).toBe('read');
		expect(scriptClassification(summary('read', 'write'))).toBe('write');
		expect(scriptClassification(summary('write', 'destructive'))).toBe('destructive');
	});

	it('fails closed when the engine returned no statements', () => {
		expect(scriptClassification(summary())).toBeNull();
		expect(scriptClassification(undefined)).toBeNull();
	});

	it('treats an unknown engine verdict as destructive', () => {
		expect(scriptClassification(summary('write', ''))).toBe('destructive');
	});
});

describe('MCP apply request validation', () => {
	const args = {
		server: 'https://db.example/mcp',
		origin: 'https://db.example',
		ddl: 'CREATE INDEX idx ON orders (id)',
		classification: 'write' as const
	};
	const valid = {
		...args,
		requestId: 'b7f6f3b3-6f2f-4f3e-9f2b-2a1c3d4e5f60',
		argsDigest: argsDigest(args)
	};

	it('accepts a complete apply request', () => {
		expect(validateApplyRequest(valid)).toEqual([]);
	});

	it('fails closed on a missing or empty ddl, origin, or server', () => {
		expect(validateApplyRequest({ ...valid, ddl: '' })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, ddl: undefined })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, origin: undefined })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, server: '' })).not.toEqual([]);
	});

	it('rejects a proposal without a requestId', () => {
		const missing: Record<string, unknown> = { ...valid };
		delete missing.requestId;
		expect(validateApplyRequest(missing)).not.toEqual([]);
	});

	it('rejects an unknown classification and extra properties', () => {
		expect(validateApplyRequest({ ...valid, classification: 'drop' })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, extra: true })).not.toEqual([]);
	});
});

describe('MCP apply argument digest', () => {
	const base = {
		server: 'https://db.example/mcp',
		origin: 'https://db.example',
		ddl: 'CREATE INDEX idx ON orders (id)',
		classification: 'write' as const
	};

	it('is stable when the same fields are written in another order', () => {
		const reordered = {
			classification: base.classification,
			ddl: base.ddl,
			origin: base.origin,
			server: base.server
		};
		expect(argsDigest(reordered)).toBe(argsDigest(base));
		expect(argsDigest(base)).toMatch(/^fnv1a64:[0-9a-f]{16}$/);
	});

	it('changes when the reviewed DDL changes', () => {
		expect(argsDigest({ ...base, ddl: 'CREATE INDEX other ON orders (id)' })).not.toBe(argsDigest(base));
	});

	it('carries the proposal requestId into its action receipt', () => {
		const requestId = 'b7f6f3b3-6f2f-4f3e-9f2b-2a1c3d4e5f60';
		const receipt = actionReceipt({ ...base, requestId, argsDigest: argsDigest(base) }, 'answered');
		expect(receipt).toEqual({
			request_id: requestId,
			args_digest: argsDigest(base),
			target: base.server,
			classification: 'write',
			outcome: 'answered'
		});
	});
});
