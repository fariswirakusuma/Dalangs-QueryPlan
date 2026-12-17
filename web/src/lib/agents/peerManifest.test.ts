import { describe, expect, it } from 'vitest';
import { originProblem, selectPeerNetwork } from './peerManifest';

describe('selectPeerNetwork', () => {
	it('selects the exact entry from a Profile 0.3 networks array', () => {
		const manifest = {
			networks: [
				{ name: 'transit', front_agent: 'guide', hocon: '/networks/transit.json' },
				{ name: 'lodging', front_agent: 'stay', hocon: '/networks/lodging.json' }
			]
		};
		expect(selectPeerNetwork(manifest, 'transit')).toEqual({
			definitionRef: '/networks/transit.json',
			declaredFront: 'guide',
			peerId: 'transit',
			networkName: 'transit'
		});
	});

	it('fails closed when the requested name is absent', () => {
		const manifest = { networks: [{ name: 'transit', hocon: '/transit.json' }] };
		expect(selectPeerNetwork(manifest, 'other')).toEqual({
			error: 'Network "other" not found in peer manifest'
		});
	});

	it('accepts a networks map and a string hocon value', () => {
		const manifest = { networks: { transit: 'https://peer.example/transit.json' } };
		expect(selectPeerNetwork(manifest, 'transit')).toEqual({
			definitionRef: 'https://peer.example/transit.json',
			declaredFront: undefined,
			peerId: 'transit',
			networkName: 'transit'
		});
	});

	it('reads the project single-network manifest by exact id', () => {
		const manifest = {
			network: {
				id: 'dalangs_queryplan',
				front_agent: 'query_orchestrator',
				network_definition: '/dalangs_network.json'
			}
		};
		expect(selectPeerNetwork(manifest, 'dalangs_queryplan')).toEqual({
			definitionRef: '/dalangs_network.json',
			declaredFront: 'query_orchestrator',
			peerId: 'dalangs_queryplan',
			networkName: 'dalangs_queryplan'
		});
		expect(selectPeerNetwork(manifest, 'other')).toHaveProperty('error');
	});

	it('requires a network name when several are published', () => {
		const manifest = { networks: [{ name: 'a', hocon: '/a.json' }, { name: 'b', hocon: '/b.json' }] };
		expect(selectPeerNetwork(manifest)).toEqual({
			error: 'peer manifest publishes multiple networks; use <base>/<network>'
		});
	});

	it('prefers the published network name over the requested alias', () => {
		const manifest = { network: { id: 'peer', name: 'canonical', hocon: '/n.json' } };
		const selected = selectPeerNetwork(manifest, 'peer');
		expect('networkName' in selected ? selected.networkName : null).toBe('canonical');
	});
});

describe('originProblem', () => {
	it('exempts the same-origin relative demo bundle', () => {
		expect(originProblem({}, '/peers/dba-policy/agent-manifest.json')).toBeNull();
	});

	it('fails a cross-origin manifest that declares no origin', () => {
		const manifest = { network: { id: 'peer', hocon: '/n.json' } };
		expect(originProblem(manifest, 'https://peer.example/agent-manifest.json')).toBe(
			'peer agent-manifest.json declares no network.origin; a cross-origin peer must name the origin it is served from'
		);
	});

	it('accepts the origin it was served from, trailing slash included', () => {
		const manifest = { network: { origin: 'https://peer.example/' } };
		expect(originProblem(manifest, 'https://peer.example/agent-manifest.json')).toBeNull();
	});

	it('fails a manifest that claims another origin', () => {
		const manifest = { network: { origin: 'https://cdn.example' } };
		expect(originProblem(manifest, 'https://peer.example/agent-manifest.json')).toBe(
			'peer agent-manifest.json declares network.origin https://cdn.example, but it was fetched from https://peer.example'
		);
	});
});
