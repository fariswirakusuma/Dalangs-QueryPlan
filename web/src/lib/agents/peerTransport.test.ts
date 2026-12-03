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
	it('fails closed instead of silently following a cross-origin redirect', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => new Response(null, { status: 302, headers: { Location: 'https://evil.test/mcp' } }))
		);
		const metrics = new Sink();
		const transport = new PeerTransport({ metrics });
		const result = await transport.fetchJson('https://peer.test/agent-manifest.json');
		expect('result' in result).toBe(true);
		if ('result' in result) {
			expect(result.result.outcome).toBe('refused');
			expect(result.result.detail).toContain('redirected');
		}
	});
});
