import { afterEach, describe, expect, it, vi } from 'vitest';
import { McpClient } from './mcpClient';

afterEach(() => {
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

function jsonRpc(id: unknown, result: unknown): string {
	return JSON.stringify({ jsonrpc: '2.0', id, result });
}

describe('McpClient', () => {
	it('discovers tools, carries the session header, and executes a call', async () => {
		const calls: { body: Record<string, unknown>; headers: Record<string, string>; credentials?: RequestCredentials }[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
				calls.push({
					body,
					headers: (init?.headers ?? {}) as Record<string, string>,
					credentials: init?.credentials
				});
				if (body.method === 'initialize') {
					return new Response(`event: message\ndata: ${jsonRpc(body.id, { protocolVersion: '2025-06-18', serverInfo: { name: 'demo' } })}\n\n`, {
						status: 200,
						headers: { 'content-type': 'text/event-stream', 'mcp-session-id': 's1' }
					});
				}
				if (body.method === 'notifications/initialized') return new Response('', { status: 202 });
				if (body.method === 'tools/list') {
					return new Response(
						jsonRpc(body.id, {
							tools: [{ name: 'echo', description: 'Echo text', inputSchema: { type: 'object' } }]
						}),
						{ status: 200, headers: { 'content-type': 'application/json' } }
					);
				}
				if (body.method === 'tools/call') {
					return new Response(jsonRpc(body.id, { content: [{ type: 'text', text: 'ok' }] }), {
						status: 200,
						headers: { 'content-type': 'application/json' }
					});
				}
				return new Response('', { status: 404 });
			})
		);

		const client = new McpClient();
		const server = await client.discover('https://mcp.test/mcp');
		expect(server.name).toBe('demo');
		expect(server.sessionId).toBe('s1');
		expect(server.tools.map((tool) => tool.name)).toEqual(['echo']);

		const result = await client.call(server, 'echo', { text: 'hi' });
		expect(result).toMatchObject({ outcome: 'answered', text: 'ok', isError: false });

		// The notification has no id; the two RPCs after initialize carry the session.
		expect(calls.map((call) => call.body.method)).toEqual([
			'initialize',
			'notifications/initialized',
			'tools/list',
			'tools/call'
		]);
		expect(calls[2].headers['Mcp-Session-Id']).toBe('s1');
		expect(calls[3].headers['Mcp-Session-Id']).toBe('s1');
		expect(calls[2].headers['MCP-Protocol-Version']).toBe('2025-06-18');
		expect(calls[3].headers['MCP-Protocol-Version']).toBe('2025-06-18');
		for (const call of calls) {
			expect(call.credentials).toBe('omit');
			expect(call.headers.Authorization).toBeUndefined();
		}
	});

	it('reports a dispatched call that times out as unknown_outcome', async () => {
		vi.useFakeTimers();
		vi.stubGlobal(
			'fetch',
			vi.fn(
				(_url: string | URL | Request, init?: RequestInit) =>
					new Promise<Response>((_resolve, reject) => {
						init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
					})
			)
		);
		const client = new McpClient();
		const pending = client.call({ url: 'https://mcp.test/mcp', tools: [] }, 'slow', {});
		await vi.advanceTimersByTimeAsync(15_000);
		const result = await pending;
		expect(result.outcome).toBe('unknown_outcome');
		expect(result.detail).toContain('timed out');
	});

	it('fails closed on an HTTP error before tools are listed', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('no', { status: 403 })));
		const client = new McpClient();
		await expect(client.discover('https://mcp.test/mcp')).rejects.toThrow(/HTTP 403/);
	});
});
