import { describe, expect, it } from 'vitest';
import { selectPeerNetwork } from './peerManifest';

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
