// Caller-owned peer links.
//
// web/static/links.json is the published default map and stays read-only. A
// visitor override lives in origin-scoped localStorage and only changes which
// peer URL is loaded; consent and destination identity still run on the result.

import links from '../../../static/links.json';
import type { NetworkDefinition } from '#lib/types/agent';
import { parseUntrustedJson } from './json-safety';
import { parsePeerReference } from './peerUrl';

export const LINK_OVERRIDES_KEY = 'dalangs.links.overrides.v1';

export type LinkMap = Record<string, Record<string, string>>;

const DEFAULT_LINKS = links as { networks: LinkMap };

/** A link is a peer-network URL; a manifest file is refused. */
function validLink(url: unknown): url is string {
	if (typeof url !== 'string' || url.trim().endsWith('.json')) return false;
	try {
		parsePeerReference(url);
		return true;
	} catch {
		return false;
	}
}

export function readLinkOverrides(storage: Pick<Storage, 'getItem'> = localStorage): LinkMap {
	let parsed: unknown;
	try {
		parsed = parseUntrustedJson(storage.getItem(LINK_OVERRIDES_KEY) ?? 'null');
	} catch {
		return {};
	}
	if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return {};
	const out: LinkMap = {};
	for (const [network, bindings] of Object.entries(parsed)) {
		if (typeof bindings !== 'object' || bindings === null || Array.isArray(bindings)) continue;
		for (const [peer, url] of Object.entries(bindings)) {
			if (!validLink(url)) continue;
			(out[network] ??= {})[peer] = url;
		}
	}
	return out;
}

export function setLinkOverride(
	network: string,
	peer: string,
	url: string,
	storage: Pick<Storage, 'getItem' | 'setItem'> = localStorage
): void {
	if (!validLink(url)) {
		throw new Error('link override must be a peer-network URL, not a manifest file');
	}
	const overrides = readLinkOverrides(storage);
	(overrides[network] ??= {})[peer] = url;
	storage.setItem(LINK_OVERRIDES_KEY, JSON.stringify(overrides));
}

export function clearLinkOverrides(storage: Pick<Storage, 'removeItem'> = localStorage): void {
	storage.removeItem(LINK_OVERRIDES_KEY);
}

/** Returns a clone; neither the definition nor the imported JSON is mutated. */
export function applyLinkOverrides(
	network: NetworkDefinition,
	overrides: LinkMap = readLinkOverrides(),
	defaults: { networks: LinkMap } = DEFAULT_LINKS
): NetworkDefinition {
	const cloned = structuredClone(network);
	const name = cloned.network_name;
	cloned.peers = cloned.peers.map((peer) => ({
		...peer,
		manifest: overrides[name]?.[peer.id] ?? defaults.networks[name]?.[peer.id] ?? peer.manifest
	}));
	return cloned;
}
