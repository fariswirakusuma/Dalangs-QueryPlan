import { EventEmitter } from 'node:events';
import { afterEach, describe, expect, it, vi } from 'vitest';
import handler, { parseRateLimitRpm } from './[...path].js';

const origin = 'https://dalangs-query-plan.vercel.app';

function mockRes() {
	const res = new EventEmitter();
	res.statusCode = 0;
	res.headers = {};
	res.chunks = [];
	res.writableEnded = false;
	res.setHeader = (name, value) => (res.headers[name.toLowerCase()] = value);
	res.write = (chunk) => res.chunks.push(Buffer.from(chunk).toString());
	res.end = (chunk) => {
		if (chunk) res.write(chunk);
		res.writableEnded = true;
	};
	return res;
}

function request(path, headers = {}, body = '{}', method = 'POST') {
	return { method, url: `/api/${path}`, headers, body };
}

function stubUpstream(text = 'data: {"choices":[]}\n\ndata: [DONE]\n\n') {
	const fetchMock = vi.fn(async () => {
		const body = new ReadableStream({
			start(controller) {
				controller.enqueue(new TextEncoder().encode(text));
				controller.close();
			}
		});
		return new Response(body, { status: 200, headers: { 'content-type': 'text/event-stream' } });
	});
	vi.stubGlobal('fetch', fetchMock);
	return fetchMock;
}

afterEach(() => {
	vi.unstubAllGlobals();
	delete process.env.PROXY_UPSTREAM;
	delete process.env.PROXY_SECRET;
});

describe('Vercel server-side inference proxy', () => {
	it('rejects a foreign Origin before any upstream call', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example';
		process.env.PROXY_SECRET = '0123456789abcdef0123456789abcdef';
		const fetchMock = stubUpstream();
		const res = mockRes();
		await handler(request('chat', { origin: 'https://evil.example', 'content-type': 'application/json' }), res);
		expect(res.statusCode).toBe(403);
		expect(fetchMock).not.toHaveBeenCalled();
	});

	it('injects X-Proxy-Secret and streams the Lambda SSE response', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example/';
		process.env.PROXY_SECRET = '0123456789abcdef0123456789abcdef';
		const fetchMock = stubUpstream();
		const res = mockRes();
		const body = '{"messages":[{"role":"user","content":"hi"}]}';
		await handler(request('chat', { origin, 'content-type': 'application/json' }, body), res);

		expect(res.statusCode).toBe(200);
		expect(fetchMock).toHaveBeenCalledWith(
			'https://lambda.example/api/chat',
			expect.objectContaining({
				method: 'POST',
				headers: expect.objectContaining({
					'x-proxy-secret': process.env.PROXY_SECRET,
					origin
				}),
				body
			})
		);
		expect(res.headers['content-type']).toBe('text/event-stream');
		expect(res.headers['access-control-allow-origin']).toBe(origin);
		expect(res.chunks.join('')).toContain('data: [DONE]');
	});

	it('fails closed when the Lambda secret or upstream is not configured', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example';
		const fetchMock = stubUpstream();
		const res = mockRes();
		await handler(request('chat', { origin, 'content-type': 'application/json' }), res);
		expect(res.statusCode).toBe(503);
		expect(fetchMock).not.toHaveBeenCalled();
	});

	it('proxies /healthz without Origin so the app knows the router is configured', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example';
		process.env.PROXY_SECRET = '0123456789abcdef0123456789abcdef';
		const fetchMock = vi.fn(
			async () =>
				new Response(JSON.stringify({ status: 'ok', upstream: 'configured' }), {
					status: 200,
					headers: { 'content-type': 'application/json' }
				})
		);
		vi.stubGlobal('fetch', fetchMock);
		const res = mockRes();
		await handler(request('healthz', {}, '', 'GET'), res);
		expect(res.statusCode).toBe(200);
		expect(res.headers['content-type']).toContain('application/json');
		expect(res.headers['cache-control']).toBe('no-store');
		expect(res.chunks.join('')).toContain('configured');
		expect(fetchMock).toHaveBeenCalledWith(
			'https://lambda.example/healthz',
			expect.objectContaining({ method: 'GET' })
		);
	});

	it('answers CORS preflight for an allowed origin and refuses others', async () => {
		const fetchMock = stubUpstream();
		const res = mockRes();
		await handler(request('chat', { origin }, '', 'OPTIONS'), res);
		expect(res.statusCode).toBe(204);
		expect(res.headers['access-control-allow-origin']).toBe(origin);
		expect(fetchMock).not.toHaveBeenCalled();

		const foreign = mockRes();
		await handler(request('chat', { origin: 'https://evil.example' }, '', 'OPTIONS'), foreign);
		expect(foreign.statusCode).toBe(403);
	});

	it('forwards /api/mcp with the same secret and origin checks', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example';
		process.env.PROXY_SECRET = '0123456789abcdef0123456789abcdef';
		const fetchMock = stubUpstream('{"jsonrpc":"2.0","id":1,"result":{}}');
		const res = mockRes();
		await handler(request('mcp', { origin, 'content-type': 'application/json' }, '{"jsonrpc":"2.0"}'), res);
		expect(res.statusCode).toBe(200);
		expect(fetchMock).toHaveBeenCalledWith(
			'https://lambda.example/api/mcp',
			expect.objectContaining({
				headers: expect.objectContaining({ 'x-proxy-secret': process.env.PROXY_SECRET, origin })
			})
		);
	});

	it('rejects a body larger than 1 MiB before calling upstream', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example';
		process.env.PROXY_SECRET = '0123456789abcdef0123456789abcdef';
		const fetchMock = stubUpstream();
		const res = mockRes();
		await handler(request('chat', { origin, 'content-type': 'application/json' }, 'x'.repeat(1024 * 1024 + 1)), res);
		expect(res.statusCode).toBe(413);
		expect(fetchMock).not.toHaveBeenCalled();
	});

	it('rate limits one visitor after 30 requests in a minute', async () => {
		process.env.PROXY_UPSTREAM = 'https://lambda.example';
		process.env.PROXY_SECRET = '0123456789abcdef0123456789abcdef';
		const fetchMock = stubUpstream();
		const headers = { origin, 'content-type': 'application/json', 'x-forwarded-for': '203.0.113.9' };
		for (let i = 0; i < 30; i++) {
			const res = mockRes();
			await handler(request('chat', headers, '{}'), res);
			expect(res.statusCode).toBe(200);
		}
		const limited = mockRes();
		await handler(request('chat', headers, '{}'), limited);
		expect(limited.statusCode).toBe(429);
		expect(fetchMock).toHaveBeenCalledTimes(30);
	});

	it('rejects an invalid RATE_LIMIT_RPM instead of silently disabling the limiter', () => {
		expect(parseRateLimitRpm(undefined)).toBe(30);
		expect(parseRateLimitRpm('')).toBe(30);
		expect(parseRateLimitRpm('30')).toBe(30);
		for (const bad of ['abc', '30rpm', '1.5', '0', '-1']) {
			expect(() => parseRateLimitRpm(bad)).toThrow(/RATE_LIMIT_RPM/);
		}
	});
});
