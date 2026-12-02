// Peer addressing and the vocabulary a peer call answers with.
//
// A peer URL is validated before any consent dialog or fetch: HTTPS only off
// localhost, no embedded credentials, no protocol-relative form. A peer network
// definition must stay on the origin of the manifest the visitor consented to.

export type PeerOutcome = 'answered' | 'unknown_outcome' | 'refused' | 'unreachable';

export interface PeerResult {
	outcome: PeerOutcome;
	source: string;
	body?: unknown;
	detail?: string;
}

const LOCAL_DEV_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]', '::1']);

/**
 * Validates an MCP endpoint URL before any consent or network contact.
 * Fail-closed: invalid, credentialed, or non-HTTPS remote URLs are rejected.
 */
export function validateMcpUrl(rawUrl: string): string {
	const trimmed = rawUrl.trim();
	if (!trimmed) throw new Error('MCP endpoint URL cannot be empty');
	if (trimmed.startsWith('//')) throw new Error('protocol-relative MCP URLs are not allowed');
	let url: URL;
	try {
		url = new URL(trimmed);
	} catch {
		throw new Error(`invalid MCP endpoint URL: ${rawUrl}`);
	}
	if (url.username !== '' || url.password !== '') {
		throw new Error('MCP endpoint URL must not contain embedded credentials');
	}
	const allowedHttp = url.protocol === 'http:' && LOCAL_DEV_HOSTS.has(url.hostname);
	if (url.protocol !== 'https:' && !allowedHttp) {
		throw new Error('MCP endpoint URL must use HTTPS (only localhost may use HTTP)');
	}
	return url.toString();
}

/**
 * Validates and normalizes a peer URL before any consent dialog or fetch.
 * Enforces HTTPS for remote origins, blocks embedded URL credentials and
 * protocol-relative URLs, and maps a base network URL to agent-manifest.json.
 */
export function validatePeerUrl(rawUrl: string): string {
	const trimmed = rawUrl.trim();
	if (!trimmed) throw new Error('peer URL cannot be empty');
	if (trimmed.startsWith('//')) throw new Error('protocol-relative peer URLs are not allowed');
	if (trimmed.startsWith('/')) {
		const [pathOnly] = trimmed.split(/[?#]/);
		return pathOnly.endsWith('.json') ? trimmed : `${trimmed.replace(/\/+$/, '')}/agent-manifest.json`;
	}
	let url: URL;
	try {
		url = new URL(trimmed);
	} catch {
		throw new Error(`invalid peer URL: ${rawUrl}`);
	}
	if (url.username !== '' || url.password !== '') {
		throw new Error('peer URL must not contain embedded credentials');
	}
	const allowedHttp = url.protocol === 'http:' && LOCAL_DEV_HOSTS.has(url.hostname);
	if (url.protocol !== 'https:' && !allowedHttp) {
		throw new Error('peer URL must use HTTPS (only localhost may use HTTP)');
	}
	if (!url.pathname.endsWith('.json')) {
		url.pathname = `${url.pathname.replace(/\/+$/, '')}/agent-manifest.json`;
	}
	return url.toString();
}

/** Resolves network.network_definition from a consented manifest, same origin only. */
export function resolvePeerDefinitionUrl(rawDefUrl: unknown, manifestUrl: string): string {
	if (typeof rawDefUrl !== 'string' || rawDefUrl.trim() === '') {
		throw new Error('peer agent-manifest.json is missing network.network_definition');
	}
	const trimmed = rawDefUrl.trim();
	if (trimmed.startsWith('//')) {
		throw new Error('protocol-relative peer network_definition URLs are not allowed');
	}
	if (manifestUrl.startsWith('/')) {
		if (!trimmed.startsWith('/')) {
			throw new Error('relative peer manifest requires a same-origin / path for network_definition');
		}
		return trimmed;
	}
	const manifestParsed = new URL(manifestUrl);
	let resolved: URL;
	try {
		resolved = new URL(trimmed, manifestParsed);
	} catch {
		throw new Error(`invalid peer network_definition URL: ${trimmed}`);
	}
	if (resolved.username !== '' || resolved.password !== '') {
		throw new Error('peer network_definition URL must not contain embedded credentials');
	}
	if (resolved.origin !== manifestParsed.origin) {
		throw new Error(
			`peer network_definition origin (${resolved.origin}) does not match consented manifest origin (${manifestParsed.origin})`
		);
	}
	return resolved.toString();
}
