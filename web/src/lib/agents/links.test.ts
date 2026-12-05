import { describe, expect, it } from 'vitest';
import links from '../../../static/links.json';
import peerManifest from '../../../static/peers/dba-policy/agent-manifest.json';
import networkJson from '../../../static/dalangs_network.json';
import type { NetworkDefinition } from '#lib/types/agent';
import {
	applyLinkOverrides,
	clearLinkOverrides,
	LINK_OVERRIDES_KEY,
	readLinkOverrides,
	setLinkOverride
} from './links';

const network = networkJson as unknown as NetworkDefinition;
const DEFAULT_LINK = 'https://fariswirakusuma.github.io/dalangs-dba-policy/dba_policy';

function memoryStorage(initial: Record<string, string> = {}) {
	const data = new Map(Object.entries(initial));
	return {
		getItem: (key: string) => data.get(key) ?? null,
		setItem: (key: string, value: string) => void data.set(key, value),
		removeItem: (key: string) => void data.delete(key)
	};
}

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
				expect(url).toMatch(/^https?:\/\/[^/]+\/.+$/);
				expect(url.endsWith('.json')).toBe(false);
			}
		}
	});

	it('publishes the network name a peer-network URL resolves to', () => {
		expect(peerManifest.network.name).toBe('dba_policy');
		expect(peerManifest.network.hocon).toBe(peerManifest.network.network_definition);
	});
});

describe('link overrides', () => {
	it('uses the published default when the visitor has no override', () => {
		const applied = applyLinkOverrides(network, {}, { networks: links.networks });
		expect(applied.peers[0].manifest).toBe(DEFAULT_LINK);
	});

	it('lets a stored override win without mutating the input or static JSON', () => {
		const before = JSON.stringify(links);
		const storage = memoryStorage();
		setLinkOverride('dalangs_queryplan', 'dba-policy', 'https://override.example/agents/dba_policy', storage);

		const applied = applyLinkOverrides(network, readLinkOverrides(storage), { networks: links.networks });
		expect(applied.peers[0].manifest).toBe('https://override.example/agents/dba_policy');
		expect(applied).not.toBe(network);
		expect(network.peers[0].manifest).toBe(DEFAULT_LINK);
		expect(JSON.stringify(links)).toBe(before);
	});

	it('drops an invalid or manifest-file override', () => {
		const storage = memoryStorage({
			[LINK_OVERRIDES_KEY]: JSON.stringify({
				dalangs_queryplan: {
					'dba-policy': 'https://override.example/agent-manifest.json',
					other: 'javascript:alert(1)'
				}
			})
		});
		expect(readLinkOverrides(storage)).toEqual({});
		expect(() =>
			setLinkOverride('dalangs_queryplan', 'dba-policy', 'https://x.example/agent-manifest.json', storage)
		).toThrow(/peer-network URL/);
	});

	it('clears the overrides and falls back to the default', () => {
		const storage = memoryStorage();
		setLinkOverride('dalangs_queryplan', 'dba-policy', 'https://override.example/agents/dba_policy', storage);
		expect(Object.keys(readLinkOverrides(storage))).toHaveLength(1);
		clearLinkOverrides(storage);
		expect(readLinkOverrides(storage)).toEqual({});
		expect(applyLinkOverrides(network, {}, { networks: links.networks }).peers[0].manifest).toBe(DEFAULT_LINK);
	});
});
