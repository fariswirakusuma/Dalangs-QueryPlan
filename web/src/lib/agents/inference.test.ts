import { afterEach, describe, expect, it, vi } from 'vitest';
import {
	buildApiUrl,
	endpointLabel,
	frameData,
	InferenceError,
	parseJsonAnswer,
	ROUTER_MAX_TOKENS,
	splitSSE,
	streamChat,
	validateInferenceEndpoint,
	type ChatMessage
} from './inference';
import { sha256Hex } from './proxyPayload';

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('buildApiUrl', () => {
	it('normalises trailing slashes and markdown link artifacts', () => {
		expect(buildApiUrl('https://router.test/', '/api/chat')).toBe('https://router.test/api/chat');
		expect(buildApiUrl('https://router.test//', 'api/chat')).toBe('https://router.test/api/chat');
		expect(buildApiUrl('[https://router.test/](https://router.test/)', '/api/chat')).toBe(
			'https://router.test/api/chat'
		);
		expect(buildApiUrl('', '/api/chat')).toBe('/api/chat');
	});
});

describe('endpointLabel', () => {
	it('never returns the deployment URL', () => {
		expect(endpointLabel('router')).toBe('Default proxy (/api/chat, origin-locked)');
		expect(endpointLabel('byok')).toBe('Custom BYOK endpoint');
	});
});

describe('SSE decoding', () => {
	it('splits complete frames and keeps the remainder', () => {
		const { frames, rest } = splitSSE('data: a\n\ndata: b\n\ndata: par');
		expect(frames).toEqual(['data: a', 'data: b']);
		expect(rest).toBe('data: par');
	});

	it('normalises CRLF frames', () => {
		expect(splitSSE('data: a\r\n\r\n').frames).toEqual(['data: a']);
	});

	it('joins multiple data lines and ignores comments', () => {
		expect(frameData(': keep-alive\ndata: one\ndata: two')).toBe('one\ntwo');
		expect(frameData(': keep-alive')).toBeNull();
	});
});

describe('parseJsonAnswer', () => {
	it('reads a fenced JSON block', () => {
		expect(parseJsonAnswer('here:\n```json\n{"a":1}\n```')).toEqual({ a: 1 });
	});

	it('reads JSON embedded in prose', () => {
		expect(parseJsonAnswer('result {"bottleneck":"none"} done')).toEqual({ bottleneck: 'none' });
	});

	it('returns null when there is no JSON', () => {
		expect(parseJsonAnswer('no json here')).toBeNull();
	});
});

function sseResponse(chunks: string[]): Response {
	const encoder = new TextEncoder();
	const stream = new ReadableStream<Uint8Array>({
		start(controller) {
			for (const chunk of chunks) controller.enqueue(encoder.encode(chunk));
			controller.close();
		}
	});
	return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

describe('sha256Hex', () => {
	it('matches the known SHA-256 test vectors', async () => {
		expect(await sha256Hex('')).toBe('e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855');
		expect(await sha256Hex('abc')).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
	});

	it('fails closed when WebCrypto SubtleCrypto is unavailable', async () => {
		vi.stubGlobal('crypto', {});
		await expect(sha256Hex('abc')).rejects.toThrow(/SubtleCrypto/);
	});
});

describe('validateInferenceEndpoint', () => {
	it('accepts relative paths, https URLs, and localhost http', () => {
		expect(() => validateInferenceEndpoint('/api/chat')).not.toThrow();
		expect(() => validateInferenceEndpoint('https://api.openai.com/v1/chat/completions')).not.toThrow();
		expect(() => validateInferenceEndpoint('http://localhost:9090/api/chat')).not.toThrow();
		expect(() => validateInferenceEndpoint('http://127.0.0.1:11434/v1/chat/completions')).not.toThrow();
	});

	it('fails closed on plaintext remote http, protocol-relative, or embedded credentials', () => {
		expect(() => validateInferenceEndpoint('http://remote.example/v1/chat')).toThrow(/HTTPS/);
		expect(() => validateInferenceEndpoint('//evil.example/v1/chat')).toThrow(/protocol-relative/);
		expect(() => validateInferenceEndpoint('https://user:pass@api.openai.com/v1')).toThrow(/credentials/);
		expect(() => validateInferenceEndpoint('not a url')).toThrow(/invalid/);
		expect(() => validateInferenceEndpoint('https://router.test/a b')).toThrow(/angle brackets|placeholders/);
	});
});

describe('streamChat', () => {
	const messages: ChatMessage[] = [{ role: 'user', content: 'plan this' }];

	it('accumulates text and terminates on [DONE]', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				sseResponse([
					'data: {"choices":[{"delta":{"content":"hello"}}]}\n\n',
					'data: {"choices":[{"delta":{"content":" world"}}]}\n\n',
					'data: [DONE]\n\n'
				])
			)
		);

		const result = await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, []);
		expect(result.text).toBe('hello world');
		expect(result.toolCalls).toEqual([]);
		expect(result.ttftMs).toBeGreaterThanOrEqual(0);
	});

	it('rejects a stream that ends without [DONE] or a finish_reason', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				sseResponse(['data: {"choices":[{"delta":{"content":"half an ans"}}]}\n\n'])
			)
		);

		await expect(
			streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [])
		).rejects.toThrow(/stream ended before \[DONE\]/);
	});

	it('accepts a stream whose final chunk carries a finish_reason but no [DONE]', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				sseResponse([
					'data: {"choices":[{"delta":{"content":"complete"},"finish_reason":"stop"}]}\n\n'
				])
			)
		);

		const result = await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, []);
		expect(result.text).toBe('complete');
	});

	it('reassembles streamed tool-call arguments', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				sseResponse([
					'data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"run_cost_model","arguments":"{\\"params\\":"}}]}}]}\n\n',
					'data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{}}"}}]}}]}\n\n',
					'data: [DONE]\n\n'
				])
			)
		);

		const result = await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, []);
		expect(result.toolCalls).toHaveLength(1);
		expect(result.toolCalls[0].function.name).toBe('run_cost_model');
		expect(JSON.parse(result.toolCalls[0].function.arguments)).toEqual({ params: {} });
	});

	it('signs the exact router request body for CloudFront OAC', async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, []);
		const init = spy.mock.calls[0][1];
		const body = String(init?.body);
		expect(body).toBe('{"model":"m","messages":[{"role":"user","content":"plan this"}],"max_tokens":700}');
		expect((init?.headers as Record<string, string>)['x-amz-content-sha256']).toBe(
			'b3b89e876e893c37acb68e904031836edbff6e468f73a748ae28a81c232c2300'
		);
	});

	it('fails closed instead of sending an unsigned router POST', async () => {
		const spy = vi.fn();
		vi.stubGlobal('fetch', spy);
		vi.stubGlobal('crypto', {});

		await expect(
			streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [])
		).rejects.toBeInstanceOf(InferenceError);
		expect(spy).not.toHaveBeenCalled();
	});

	it('never sends an Authorization header through the default router', async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, []);
		const init = spy.mock.calls[0][1];
		expect((init?.headers as Record<string, string>).Authorization).toBeUndefined();
		// A leftover localhost cookie must not ride along: the proxy's strict
		// header guard would reject it before the model is called.
		expect(init?.credentials).toBe('omit');
	});

	it('sends the router only the fields its contract accepts', async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, []);
		const body = JSON.parse(String(spy.mock.calls[0][1]?.body)) as Record<string, unknown>;
		// The proxy sets stream itself and rejects unknown fields. A model id is
		// accepted but validated against the free tier, so `stream` must not leak.
		expect(Object.keys(body).sort()).toEqual(['max_tokens', 'messages', 'model']);
		expect(body.model).toBe('m');
		expect(body.stream).toBeUndefined();
	});

	it('caps every router turn so a reasoning model cannot run unbounded', async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'router', endpoint: '/api/chat' }, messages, []);
		expect(JSON.parse(String(spy.mock.calls[0][1]?.body)).max_tokens).toBe(ROUTER_MAX_TOKENS);
	});

	it("keeps a caller's own token cap", async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'router', endpoint: '/api/chat' }, messages, [], { maxTokens: 256 });
		expect(JSON.parse(String(spy.mock.calls[0][1]?.body)).max_tokens).toBe(256);
	});

	it('leaves the BYOK payload shape unchanged', async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'byok', endpoint: 'https://example.test/v1', model: 'm', key: 'k' }, messages, []);
		const init = spy.mock.calls[0][1];
		const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
		expect(Object.keys(body).sort()).toEqual(['messages', 'model', 'stream']);
		// CloudFront OAC signing is only for the default proxy; a third-party
		// endpoint would reject the extra CORS-preflight header.
		expect((init?.headers as Record<string, string>)['x-amz-content-sha256']).toBeUndefined();
	});

	it('sends the BYOK key only to the visitor endpoint', async () => {
		const spy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => sseResponse(['data: [DONE]\n\n']));
		vi.stubGlobal('fetch', spy);

		await streamChat({ mode: 'byok', endpoint: 'https://example.test/v1', model: 'm', key: 'sk-test' }, messages, []);
		const init = spy.mock.calls[0][1];
		expect((init?.headers as Record<string, string>).Authorization).toBe('Bearer sk-test');
		expect(JSON.stringify(init?.body)).not.toContain('sk-test');
	});

	it('refuses to send a BYOK key over plaintext remote http', async () => {
		const spy = vi.fn();
		vi.stubGlobal('fetch', spy);
		await expect(
			streamChat({ mode: 'byok', endpoint: 'http://insecure.example/v1', model: 'm', key: 'sk-test' }, messages, [])
		).rejects.toThrow(/HTTPS/);
		expect(spy).not.toHaveBeenCalled();
	});

	it('surfaces the provider status instead of swallowing it', async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"no_inference_credential"}', { status: 503 })));
		await expect(
			streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [])
		).rejects.toThrow(/no_inference_credential/);
	});

	it('gives up on a provider that accepts the request and then stalls', async () => {
		let aborted = false;
		vi.stubGlobal(
			'fetch',
			vi.fn(
				(_input: RequestInfo | URL, init?: RequestInit) =>
					new Promise<Response>((_resolve, reject) => {
						init?.signal?.addEventListener('abort', () => {
							aborted = true;
							reject(new DOMException('aborted', 'AbortError'));
						});
					})
			)
		);

		await expect(
			streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [], {
				ttftTimeoutMs: 10,
				idleTimeoutMs: 10
			})
		).rejects.toThrow(/TTFT timeout after 10 ms/);
		expect(aborted).toBe(true);
	});

	it('classifies a transport failure so the agent loop can open its breaker', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => {
				throw new TypeError('Failed to fetch');
			})
		);

		await expect(
			streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [], {
				ttftTimeoutMs: 1_000,
				idleTimeoutMs: 1_000
			})
		).rejects.toBeInstanceOf(InferenceError);
	});

	it('lets a slow turn finish while it keeps streaming data', async () => {
		const encoder = new TextEncoder();
		const stream = new ReadableStream<Uint8Array>({
			async start(controller) {
				// Five 20 ms gaps: 100 ms total, longer than the 40 ms deadline,
				// but no single silence lasts that long.
				for (let i = 0; i < 5; i++) {
					await new Promise((resolve) => setTimeout(resolve, 20));
					controller.enqueue(encoder.encode('data: {"choices":[{"delta":{"content":"x"}}]}\n\n'));
				}
				controller.enqueue(encoder.encode('data: [DONE]\n\n'));
				controller.close();
			}
		});
		vi.stubGlobal('fetch', vi.fn(async () => new Response(stream, { status: 200 })));

		const result = await streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [], {
			ttftTimeoutMs: 40,
			idleTimeoutMs: 40
		});
		expect(result.text).toBe('xxxxx');
	});

	it('reports a mid-stream stall separately from a slow first chunk', async () => {
		const encoder = new TextEncoder();
		const stream = new ReadableStream<Uint8Array>({
			start(controller) {
				controller.enqueue(encoder.encode('data: {"choices":[{"delta":{"content":"x"}}]}\n\n'));
				// Never close: after the first byte the idle timer must fire.
			}
		});
		vi.stubGlobal('fetch', vi.fn(async () => new Response(stream, { status: 200 })));

		await expect(
			streamChat({ mode: 'router', endpoint: '/api/chat', model: 'm' }, messages, [], {
				ttftTimeoutMs: 1_000,
				idleTimeoutMs: 10
			})
		).rejects.toThrow(/Stream stalled for 10 ms/);
	});

	it('reads the concrete model the proxy resolved', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(
				async () =>
					new Response('data: [DONE]\n\n', {
						status: 200,
						headers: { 'X-Resolved-Model': 'nvidia/nemotron-3.5-lightning:free' }
					})
			)
		);

		const result = await streamChat({ mode: 'router', endpoint: '/api/chat' }, messages, []);
		expect(result.resolvedModel).toBe('nvidia/nemotron-3.5-lightning:free');
	});

	it('prefers the concrete model named inside the stream chunks', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(
				async () =>
					new Response(
						'data: {"model":"nvidia/nemotron-3.5-lightning:free","choices":[{"delta":{"content":"x"}}]}\n\ndata: [DONE]\n\n',
						{ status: 200, headers: { 'X-Resolved-Model': 'openrouter/free' } }
					)
			)
		);

		const result = await streamChat({ mode: 'router', endpoint: '/api/chat' }, messages, []);
		expect(result.resolvedModel).toBe('nvidia/nemotron-3.5-lightning:free');
	});
});
