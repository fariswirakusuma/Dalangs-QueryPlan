import { afterEach, describe, expect, it, vi } from 'vitest';
import { executePeerFrontAgent } from './peerExecutor';
import type { PeerFrontAgent } from './validator';

afterEach(() => {
	vi.unstubAllGlobals();
});

const frontAgent: PeerFrontAgent = {
	name: 'dba_policy_peer',
	instructions: 'Review the shared query and plan read-only.',
	agents: ['dba_policy_peer', 'index_auditor'],
	graph: [
		{ name: 'dba_policy_peer', instructions: 'Review the shared query and plan read-only.', delegates: ['index_auditor'] },
		{ name: 'index_auditor', instructions: 'Audit the proposed index read-only.', delegates: [] }
	]
};

function sink() {
	return { record: vi.fn() };
}

function sse() {
	return new Response('data: {"choices":[{"delta":{"content":"{\\"ok\\":true}"}}]}\n\ndata: [DONE]\n\n', {
		status: 200,
		headers: { 'Content-Type': 'text/event-stream' }
	});
}

const base = {
	peerId: 'peer',
	frontAgent,
	slyData: { query_text: 'SELECT 1', plan_summary: 'SeqScan' },
	policy: null,
	timeoutMs: 5_000
};

describe('peer graph execution', () => {
	it('runs the front agent and its declared children with the caller slot', async () => {
		const fetchSpy = vi.fn(async () => sse());
		vi.stubGlobal('fetch', fetchSpy);
		const result = await executePeerFrontAgent({
			...base,
			slot: { mode: 'router', endpoint: '/api/chat', model: 'm' },
			metrics: sink()
		});

		expect(fetchSpy).toHaveBeenCalledTimes(2);
		expect(result.outcome).toBe('answered');
		expect(result.keySent).toBe(false);
		const body = result.body as { trace: unknown[]; credential_sent: boolean; router: string };
		expect(body.trace).toHaveLength(2);
		expect(body.credential_sent).toBe(false);
		expect(body.router).toBe('caller');
	});

	it('lists the whole graph without an inference slot', async () => {
		const result = await executePeerFrontAgent({ ...base, slot: null, metrics: sink() });
		const body = result.body as { trace: { agent: string }[]; mode: string };
		expect(result.outcome).toBe('answered');
		expect(body.mode).toBe('deterministic');
		expect(body.trace.map((step) => step.agent)).toEqual(['dba_policy_peer', 'index_auditor']);
	});
});
