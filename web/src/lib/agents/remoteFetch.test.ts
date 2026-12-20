import { describe, expect, it, vi } from 'vitest';
import { fetchLimited, MAX_REMOTE_BYTES, RemoteTimeoutError } from './remoteFetch';

describe('bounded remote fetch', () => {
	it('rejects a response larger than the 1 MB cap', async () => {
		const fetchImpl = vi.fn(async () => new Response('x'.repeat(MAX_REMOTE_BYTES + 1))) as unknown as typeof fetch;
		await expect(fetchLimited('https://peer.test/a.json', {}, fetchImpl)).rejects.toThrow(/exceeds/);
	});

	it('times out a stalled request', async () => {
		const fetchImpl = vi.fn(
			(_input: string | URL | Request, init?: RequestInit) =>
				new Promise<Response>((_resolve, reject) => {
					init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
				})
		) as unknown as typeof fetch;
		await expect(fetchLimited('https://peer.test/a.json', {}, fetchImpl, 5)).rejects.toBeInstanceOf(RemoteTimeoutError);
	});
});
