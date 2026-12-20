import { EventEmitter } from 'node:events';
import { afterEach, describe, expect, it, vi } from 'vitest';
import handler from './[...path].js';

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
	return { method, query: { path: [path] }, headers, body };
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
});
