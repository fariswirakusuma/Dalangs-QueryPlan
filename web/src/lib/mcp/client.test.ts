import { afterEach, describe, expect, it, vi } from 'vitest';
import { MetadataMcpClient, type McpServer } from './client';

afterEach(() => {
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

const server: McpServer = { url: 'https://mcp.test/mcp', tools: [] };

function rpc(id: unknown, result: unknown): string {
	return JSON.stringify({ jsonrpc: '2.0', id, result });
}

describe('MetadataMcpClient', () => {
	it('discovers only the allowlisted metadata tools', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
				if (body.method === 'initialize') {
					return new Response(rpc(body.id, { protocolVersion: '2025-06-18', serverInfo: { name: 'demo' } }), {
						status: 200,
						headers: { 'content-type': 'application/json', 'mcp-session-id': 's1' }
					});
				}
				if (body.method === 'notifications/initialized') return new Response('', { status: 202 });
				if (body.method === 'tools/list') {
					return new Response(
						rpc(body.id, {
							tools: [
								{ name: 'introspect_catalog', inputSchema: { type: 'object' } },
								{ name: 'explain_plan', inputSchema: { type: 'object' } },
								{ name: 'drop_everything', inputSchema: { type: 'object' } }
							]
						}),
						{ status: 200, headers: { 'content-type': 'application/json' } }
					);
				}
				return new Response('', { status: 404 });
			})
		);

		const client = new MetadataMcpClient();
		const discovered = await client.discover('https://mcp.test/mcp');
		expect(discovered.name).toBe('demo');
		expect(discovered.tools.map((tool) => tool.name)).toEqual(['introspect_catalog', 'explain_plan']);
		expect(client.requests).toBe(3);
	});

	it('rejects a tool outside the allowlist before any request', async () => {
		const fetchMock = vi.fn();
		vi.stubGlobal('fetch', fetchMock);
		const client = new MetadataMcpClient();
		const result = await client.call(server, 'drop_everything', {});
		expect(result.outcome).toBe('refused');
		expect(result.detail).toContain('allowlist');
		expect(result.requestId).toBeUndefined();
		expect(fetchMock).not.toHaveBeenCalled();
		expect(client.requests).toBe(0);
	});

	it('returns the JSON-RPC id of the dispatched call', async () => {
		let sentId: unknown;
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				sentId = (JSON.parse(String(init?.body)) as { id: unknown }).id;
				return new Response(rpc(sentId, { content: [{ type: 'text', text: '{}' }] }), {
					status: 200,
					headers: { 'content-type': 'application/json' }
				});
			})
		);
		const client = new MetadataMcpClient();
		const result = await client.call(server, 'explain_plan', { sql: 'EXPLAIN SELECT 1' });
		expect(result.outcome).toBe('answered');
		expect(result.requestId).toBe(sentId);
		expect(typeof result.requestId).toBe('number');
	});

	it('sends the destination token only to the exact endpoint', async () => {
		const seen: { headers: Record<string, string>; body: string }[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				seen.push({
					headers: (init?.headers ?? {}) as Record<string, string>,
					body: String(init?.body ?? '')
				});
				return new Response('denied', { status: 401 });
			})
		);
		const token = 'mcp-token-super-secret';
		const client = new MetadataMcpClient({
			tokenFor: (endpoint) => (endpoint === 'https://mcp.test/mcp' ? token : undefined)
		});
		const result = await client.call(server, 'explain_plan', { sql: 'SELECT 1' });
		expect(result.outcome).toBe('refused');
		expect(seen[0].headers.Authorization).toBe(`Bearer ${token}`);
		// No error string or request payload may echo the token.
		expect(JSON.stringify(result)).not.toContain(token);
		expect(seen[0].body).not.toContain(token);
	});

	it('sends the OAC payload hash only when the callback matches the endpoint', async () => {
		const seen: { url: string; headers: Record<string, string>; body: string }[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string | URL | Request, init?: RequestInit) => {
				const body = String(init?.body ?? '');
				seen.push({
					url: String(url),
					headers: (init?.headers ?? {}) as Record<string, string>,
					body
				});
				const parsed = JSON.parse(body) as { id?: number };
				return new Response(rpc(parsed.id, { content: [{ type: 'text', text: '{}' }] }), {
					status: 200,
					headers: { 'content-type': 'application/json' }
				});
			})
		);
		const proxyEndpoint = 'https://site.test/api/mcp';
		const client = new MetadataMcpClient({
			requiresPayloadHash: (endpoint) => endpoint === proxyEndpoint
		});
		await client.call({ url: proxyEndpoint, tools: [] }, 'explain_plan', { sql: 'SELECT 1' });
		expect(seen[0].body).toBe(
			'{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"explain_plan","arguments":{"sql":"SELECT 1"}}}'
		);
		expect(seen[0].headers['x-amz-content-sha256']).toBe(
			'b30b0fef73fdaa937eec8dc7f9d0e213c846920e05ba7e15e924b7b766504fe1'
		);

		await client.call({ url: 'https://mcp.test/mcp', tools: [] }, 'explain_plan', { sql: 'SELECT 1' });
		expect(seen[1].headers['x-amz-content-sha256']).toBeUndefined();
	});

	it('does not send the OAC payload hash when the option is omitted', async () => {
		let headers: Record<string, string> = {};
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				headers = (init?.headers ?? {}) as Record<string, string>;
				const parsed = JSON.parse(String(init?.body)) as { id?: number };
				return new Response(rpc(parsed.id, { content: [{ type: 'text', text: '{}' }] }), {
					status: 200,
					headers: { 'content-type': 'application/json' }
				});
			})
		);
		const client = new MetadataMcpClient();
		await client.call(server, 'explain_plan', { sql: 'SELECT 1' });
		expect(headers['x-amz-content-sha256']).toBeUndefined();
	});

	it('fails closed without dispatching when the payload cannot be hashed', async () => {
		const fetchMock = vi.fn();
		vi.stubGlobal('fetch', fetchMock);
		vi.stubGlobal('crypto', {});
		const client = new MetadataMcpClient({ requiresPayloadHash: () => true });
		const result = await client.call(server, 'explain_plan', { sql: 'SELECT 1' });
		expect(result.outcome).toBe('refused');
		expect(result.code).toBe('hash');
		expect(fetchMock).not.toHaveBeenCalled();
		expect(client.requests).toBe(0);
	});

	it('reports a dispatched call that times out as unknown_outcome without retrying', async () => {
		vi.useFakeTimers();
		const fetchMock = vi.fn(
			(_url: string | URL | Request, init?: RequestInit) =>
				new Promise<Response>((_resolve, reject) => {
					init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
				})
		);
		vi.stubGlobal('fetch', fetchMock);
		const client = new MetadataMcpClient({ timeoutMs: 1_000 });
		const pending = client.call(server, 'explain_plan', { sql: 'SELECT 1' });
		await vi.advanceTimersByTimeAsync(1_000);
		const result = await pending;
		expect(result.outcome).toBe('unknown_outcome');
		expect(result.detail).toContain('timed out');
		expect(result.requestId).toBe(1);
		expect(fetchMock).toHaveBeenCalledTimes(1);
	});

	it('keeps catalog metadata and drops sample row data', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
				const text = JSON.stringify({
					databases: [
						{
							name: 'oltp_pg',
							dialect: 'postgres',
							schemas: [
								{
									name: 'public',
									tables: [
										{
											name: 'orders',
											rows: 100,
											sample_rows: [{ id: 1, total: 99 }],
											columns: [{ name: 'id', distinct: 100, indexed: true }],
											indexes: [{ name: 'orders_pk', columns: ['id'], unique: true }]
										}
									]
								}
							]
						}
					]
				});
				return new Response(
					rpc(body.id, { content: [{ type: 'text', text }] }),
					{ status: 200, headers: { 'content-type': 'application/json' } }
				);
			})
		);
		const client = new MetadataMcpClient();
		const result = await client.introspect(server);
		expect(result.ok).toBe(true);
		expect(result.databases?.[0].schemas[0].tables[0]).toEqual({
			name: 'orders',
			rows: 100,
			columns: [{ name: 'id', distinct: 100, indexed: true }],
			indexes: [{ name: 'orders_pk', columns: ['id'], unique: true }]
		});
		expect(JSON.stringify(result)).not.toContain('sample_rows');
	});

	it('forwards only metadata arguments, never a row-data request', async () => {
		let body = '';
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				body = String(init?.body ?? '');
				const parsed = JSON.parse(body) as Record<string, unknown>;
				return new Response(rpc(parsed.id, { content: [{ type: 'text', text: '{}' }] }), {
					status: 200,
					headers: { 'content-type': 'application/json' }
				});
			})
		);
		const client = new MetadataMcpClient();
		await client.call(server, 'explain_plan', {
			sql: 'EXPLAIN SELECT 1',
			include_rows: true,
			limit: 100,
			dry_run: true
		});
		const sent = JSON.parse(body) as { params: { arguments: Record<string, unknown> } };
		expect(sent.params.arguments).toEqual({ sql: 'EXPLAIN SELECT 1', dry_run: true });
	});

	it('returns explain metadata only, never row payloads', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
				const text = JSON.stringify({
					plan: { node_type: 'Index Scan', total_cost: 12 },
					cost_before: 120,
					cost_after: 12,
					sample_rows: [{ secret: 'row' }]
				});
				return new Response(
					rpc(body.id, { content: [{ type: 'text', text }] }),
					{ status: 200, headers: { 'content-type': 'application/json' } }
				);
			})
		);
		const client = new MetadataMcpClient();
		const result = await client.explain(server, { sql: 'EXPLAIN SELECT 1' });
		expect(result.ok).toBe(true);
		expect(result.plan).toMatchObject({ cost_before: 120, cost_after: 12 });
		expect(JSON.stringify(result)).not.toContain('secret');
	});
});
