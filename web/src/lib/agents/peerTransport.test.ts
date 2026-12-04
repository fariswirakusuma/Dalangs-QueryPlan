import { afterEach, describe, expect, it, vi } from 'vitest';
import { PeerTransport } from './peerTransport';
import type { MetricValue, MetricsSink } from '#lib/types/telemetry';

class Sink implements MetricsSink {
	values = new Map<string, MetricValue>();
	record(name: string, value: MetricValue): void {
		this.values.set(name, value);
	}
}

afterEach(() => vi.unstubAllGlobals());

describe('PeerTransport redirects', () => {
	it('returns a cross-origin redirect for the consent gate instead of following it', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => new Response(null, { status: 302, headers: { Location: 'https://evil.test/mcp' } }))
		);
		const metrics = new Sink();
		const transport = new PeerTransport({ metrics });
		const result = await transport.fetchJson('https://peer.test/agent-manifest.json');
		expect('redirect' in result).toBe(true);
		if ('redirect' in result) expect(result.redirect).toBe('https://evil.test/mcp');
	});

	it('follows a same-origin redirect without another consent', async () => {
		let calls = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => {
				calls++;
				if (calls === 1) return new Response(null, { status: 302, headers: { Location: '/network.json' } });
				return new Response(JSON.stringify({ ok: true }), {
					status: 200,
					headers: { 'Content-Type': 'application/json' }
				});
			})
		);
		const transport = new PeerTransport({ metrics: new Sink() });
		const result = await transport.fetchJson('https://peer.test/agent-manifest.json');
		expect('data' in result).toBe(true);
		if ('data' in result) expect(result.data).toEqual({ ok: true });
	});
});
