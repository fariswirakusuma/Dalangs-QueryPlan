// Manifest selection for the Profile 0.3 peer protocol.
//
// A peer manifest may publish one `network` object (this project) or a
// `networks` list / map whose entries carry `name`, `front_agent` and `hocon`.
// The requested network name must match exactly; a miss fails closed.

export interface SelectedPeerNetwork {
	definitionRef: string;
	declaredFront?: string;
	peerId: string;
	/** The published network name; the right half of the destination identity. */
	networkName: string;
}

export interface PeerSelectionError {
	error: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function build(entry: Record<string, unknown>, fallbackName?: string): SelectedPeerNetwork | PeerSelectionError {
	const definition = entry.hocon ?? entry.network_definition;
	if (typeof definition !== 'string' || definition.trim() === '') {
		return { error: 'peer network is missing hocon / network_definition' };
	}
	const declaredFront = typeof entry.front_agent === 'string' ? entry.front_agent : undefined;
	const name = typeof entry.name === 'string' && entry.name ? entry.name : undefined;
	const peerId =
		(typeof entry.id === 'string' && entry.id) || fallbackName || name || 'peer';
	return { definitionRef: definition, declaredFront, peerId, networkName: name ?? fallbackName ?? peerId };
}

/**
 * Selects the exact network the visitor asked for. `requestedName` is set for
 * the `https://peer.example/agents/<network>` form; a manifest URL without a
 * name is accepted only when the manifest publishes exactly one network.
 */
export function selectPeerNetwork(manifest: unknown, requestedName?: string): SelectedPeerNetwork | PeerSelectionError {
	if (!isRecord(manifest)) return { error: 'peer manifest is not a JSON object' };

	const single = isRecord(manifest.network) ? manifest.network : null;
	const entries: { name?: string; entry: Record<string, unknown> }[] = [];
	if (Array.isArray(manifest.networks)) {
		for (const item of manifest.networks) {
			if (!isRecord(item)) continue;
			entries.push({ name: typeof item.name === 'string' ? item.name : undefined, entry: item });
		}
	} else if (isRecord(manifest.networks)) {
		for (const [name, value] of Object.entries(manifest.networks)) {
			if (isRecord(value)) entries.push({ name, entry: value });
			else if (typeof value === 'string') entries.push({ name, entry: { hocon: value } });
		}
	}

	if (requestedName) {
		const found = entries.find((entry) => entry.name === requestedName);
		if (found) return build(found.entry, found.name);
		if (single) {
			const names = [single.name, single.id].filter((value): value is string => typeof value === 'string');
			if (names.includes(requestedName)) return build(single, requestedName);
		}
		return { error: `Network "${requestedName}" not found in peer manifest` };
	}

	if (entries.length === 1) return build(entries[0].entry, entries[0].name);
	if (entries.length > 1) return { error: 'peer manifest publishes multiple networks; use <base>/<network>' };
	if (single) return build(single, typeof single.id === 'string' ? single.id : undefined);
	return { error: 'peer manifest publishes no network' };
}

function originOf(value: string): string | null {
	try {
		return new URL(value).origin;
	} catch {
		return null;
	}
}

/** A cross-origin manifest must declare the origin it was actually served from. */
export function originProblem(manifest: unknown, manifestUrl: string): string | null {
	// A relative URL is the same-origin demo bundle: we serve it, so it cannot
	// claim someone else's origin.
	if (manifestUrl.startsWith('/')) return null;
	const declared = isRecord(manifest) && isRecord(manifest.network) ? manifest.network.origin : undefined;
	if (typeof declared !== 'string' || declared.trim() === '') {
		return 'peer agent-manifest.json declares no network.origin; a cross-origin peer must name the origin it is served from';
	}
	const actual = originOf(manifestUrl);
	const claimed = originOf(declared);
	if (actual !== null && claimed === actual) return null;
	return `peer agent-manifest.json declares network.origin ${declared}, but it was fetched from ${actual ?? manifestUrl}`;
}
