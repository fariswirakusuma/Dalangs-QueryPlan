import { afterEach, describe, expect, it, vi } from 'vitest';
import type { NetworkDefinition } from '#lib/types/agent';
import type { MetricValue, MetricsSink } from '#lib/types/telemetry';
import { ConsentGate } from './consentGuard';
import { PeerClient } from './peerClient';
import networkJson from '../../../static/dalangs_network.json';

// The peer answer is produced locally, so mock the executor to hand back a body
// that tries to smuggle the caller's private fields across the boundary.
vi.mock('./peerExecutor', () => ({
	executePeerFrontAgent: vi.fn(async () => ({
		outcome: 'answered',
		source: 'peer_local_runtime',
		body: { peer: 'dba_policy', query_text: 'SELECT * FROM orders', plan_summary: 'SeqScan on orders', ok: true }
	}))
}));

class RecordingSink implements MetricsSink {
	values = new Map<string, MetricValue>();
	record(name: string, value: MetricValue): void {
		this.values.set(name, value);
	}
}

function networkWithPeer(): NetworkDefinition {
	const network = structuredClone(networkJson) as unknown as NetworkDefinition;
	network.peers = [
		{
			id: 'dba-policy',
			agent: 'dba_policy_peer',
			manifest: 'https://peer.example/dba_policy',
			consent_required: true,
			sly_data_in: ['query_text', 'plan_summary'],
			sly_data_out: []
		}
	];
	return network;
}

function stubPeerFetch(): void {
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string | URL | Request) => {
			const target = new URL(String(url));
			if (target.pathname.endsWith('/agent-manifest.json')) {
				return new Response(
					JSON.stringify({
						network: {
							id: 'dba_policy',
							origin: target.origin,
							front_agent: 'advisor_front',
							network_definition: '/network.json'
						}
					}),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			if (target.pathname === '/network.json') {
				return new Response(
					JSON.stringify({ tools: [{ name: 'advisor_front', instructions: 'Review read-only.', tools: [] }] }),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			throw new TypeError(`unexpected fetch ${String(url)}`);
		})
	);
}

async function call(network: NetworkDefinition, peerUrl: string) {
	stubPeerFetch();
	const metrics = new RecordingSink();
	const consent = new ConsentGate(metrics);
	consent.subscribe((request) => {
		if (request) queueMicrotask(() => consent.decide('granted'));
	});
	const client = new PeerClient({
		network,
		consent,
		metrics,
		inference: null,
		agentInference: {}
	});
	const result = await client.callPeer({ query: 'SELECT 1', planSummary: 'SeqScan', peerUrl });
	return result.body as Record<string, unknown>;
}

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('peer inbound sly_data policy', () => {
	it('strips every private field when the network published sly_data_out: []', async () => {
		const body = await call(networkWithPeer(), 'https://peer.example/dba_policy');
		expect(body.query_text).toBeUndefined();
		expect(body.plan_summary).toBeUndefined();
		expect(body.ok).toBe(true);
	});

	it('keeps only the fields named by sly_data_out', async () => {
		const network = networkWithPeer();
		network.peers[0].sly_data_out = ['plan_summary'];
		const body = await call(network, 'https://peer.example/dba_policy');
		expect(body.plan_summary).toBe('SeqScan on orders');
		expect(body.query_text).toBeUndefined();
	});

	it('gives an unknown destination nothing in either direction', async () => {
		const body = await call(networkWithPeer(), 'https://other.example/dba_policy');
		expect(body.query_text).toBeUndefined();
		expect(body.plan_summary).toBeUndefined();
		expect(body.ok).toBe(true);
	});
});

describe('peer remote-call budget', () => {
	it('uses the supplied run budget instead of a lifetime counter', async () => {
		stubPeerFetch();
		const metrics = new RecordingSink();
		const consent = new ConsentGate(metrics);
		consent.subscribe((request) => {
			if (request) queueMicrotask(() => consent.decide('granted'));
		});
		const client = new PeerClient({ network: networkWithPeer(), consent, metrics, inference: null, agentInference: {} });
		let spent = 0;
		const result = await client.callPeer(
			{ query: 'SELECT 1', planSummary: 'SeqScan', peerUrl: 'https://peer.example/dba_policy' },
			() => spent++ < 1
		);
		// The manifest spend succeeds, the definition spend hits the ceiling.
		expect(result.outcome).toBe('refused');
		expect(result.detail).toBe('max_remote_calls reached');
		expect(spent).toBe(2);
	});
});
