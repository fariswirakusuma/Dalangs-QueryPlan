import { describe, expect, it } from 'vitest';
import { argsDigest, type ApplyRequest } from '#lib/mcp/apply';
import { PlaygroundSession } from './session.svelte';

describe('MCP apply receipt binding', () => {
	it('carries the proposal requestId into a confirmed dry-run receipt', async () => {
		const session = new PlaygroundSession();
		session.mcpServers = [
			{ url: 'https://db.example/mcp', tools: [{ name: 'explain_plan', inputSchema: { type: 'object' } }] }
		];
		const base = {
			server: 'https://db.example/mcp',
			origin: 'https://db.example',
			ddl: 'CREATE INDEX idx ON orders (id)',
			classification: 'write' as const
		};
		const request: ApplyRequest = {
			...base,
			requestId: 'b7f6f3b3-6f2f-4f3e-9f2b-2a1c3d4e5f60',
			argsDigest: argsDigest(base)
		};
		session.mcpApply = request;

		// Without a booted consent gate the call is refused locally, but the
		// proposal -> receipt binding must still record the reviewed request.
		await session.confirmMcpApply('dry-run');

		expect(session.mcpApplyReceipt).toMatchObject({
			request_id: request.requestId,
			args_digest: request.argsDigest,
			target: base.server,
			classification: 'write',
			outcome: 'refused'
		});
		expect(session.consentLog[0]).toMatchObject({
			kind: 'write_local_site_action',
			decision: 'granted',
			requestId: request.requestId
		});
	});
});
