import { afterEach, describe, expect, it, vi } from 'vitest';
import { SlyCredentialStore, SlyData } from '#lib/agents/slydataGuard';
import { Telemetry } from '#lib/state/telemetryStore';
import { streamChat } from '#lib/agents/inference';

const TOKEN = 'mcp-token-do-not-leak-9f3a';
const ENDPOINT = 'https://mcp.test/mcp';

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('MCP credential isolation', () => {
	it('scopes a token to the exact endpoint and serialises to nothing', () => {
		const store = new SlyCredentialStore();
		store.set(ENDPOINT, TOKEN);
		expect(store.get(ENDPOINT)).toBe(TOKEN);
		expect(store.get('https://other.test/mcp')).toBeUndefined();
		expect(store.get('https://mcp.test/other')).toBeUndefined();
		expect(JSON.stringify(store)).toBe('{}');
		store.delete(ENDPOINT);
		expect(store.get(ENDPOINT)).toBeUndefined();
	});

	it('never enters the peer sly_data export', () => {
		const store = new SlyCredentialStore();
		store.set(ENDPOINT, TOKEN);
		const sly = SlyData.fromNetwork([
			{ name: 'query_text', scope: 'peer_allowed' },
			{ name: 'catalog_stats', scope: 'local_only' }
		]);
		sly.put('query_text', 'SELECT 1');
		sly.put('catalog_stats', { orders: 10 });
		const peerPayload = sly.exportForPeer();
		expect(JSON.stringify(peerPayload)).not.toContain(TOKEN);
	});

	it('never enters an outbound LLM router payload', async () => {
		const store = new SlyCredentialStore();
		store.set(ENDPOINT, TOKEN);
		let body = '';
		let headers: Record<string, string> = {};
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				body = String(init?.body ?? '');
				headers = (init?.headers ?? {}) as Record<string, string>;
				return new Response('data: [DONE]\n\n', {
					status: 200,
					headers: { 'content-type': 'text/event-stream' }
				});
			})
		);
		await streamChat({ mode: 'router', endpoint: '/api/chat' }, [{ role: 'user', content: 'hello' }], []);
		expect(body).not.toContain(TOKEN);
		expect(headers.Authorization).toBeUndefined();
		expect(JSON.parse(body)).toMatchObject({ max_tokens: expect.any(Number) });
	});

	it('never enters telemetry values or a snapshot', () => {
		const telemetry = Telemetry.fromFile({
			version: '1',
			sampling: 'per-run',
			rules: {},
			metrics: [
				{ name: 'mcp_calls_count', unit: 'count', emitted_by: 'runtime', phase: 'mcp' },
				{ name: 'operation_outcome_status', unit: 'status', emitted_by: 'runtime', phase: 'audit' }
			]
		});
		telemetry.record('mcp_calls_count', 2);
		telemetry.record('operation_outcome_status', 'success');
		expect(JSON.stringify(telemetry.snapshot())).not.toContain(TOKEN);
		expect(JSON.stringify(telemetry.rows())).not.toContain(TOKEN);
	});
});
