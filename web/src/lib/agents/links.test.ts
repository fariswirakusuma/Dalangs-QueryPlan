import { describe, expect, it } from 'vitest';
import links from '../../../static/links.json';
import peerManifest from '../../../static/peers/dba-policy/agent-manifest.json';

describe('links.json', () => {
	it('publishes the Profile 0.3 symbolic link-map shape', () => {
		expect(links.version).toBe(1);
		expect(Array.isArray(links.networks)).toBe(false);
		const networks = links.networks as Record<string, Record<string, string>>;
		// No default cross-origin peer is advertised; deployments may add real
		// bindings later. Every binding that exists must be a peer-network URL,
		// not a manifest file: the runtime derives <base>/agent-manifest.json.
		for (const bindings of Object.values(networks)) {
			for (const url of Object.values(bindings)) {
				expect(url).toMatch(/^https?:\/\/[^/]+\/[^/]+$/);
				expect(url.endsWith('.json')).toBe(false);
			}
		}
	});

	it('publishes the network name a peer-network URL resolves to', () => {
		expect(peerManifest.network.name).toBe('dba_policy');
		expect(peerManifest.network.hocon).toBe(peerManifest.network.network_definition);
	});
});
