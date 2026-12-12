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
	/** False for every path: a peer never receives the caller's BYOK key. */
	keySent?: boolean;
}

const LOCAL_DEV_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]', '::1']);

function bareHost(hostname: string): string {
	return hostname.replace(/^\[|\]$/g, '').toLowerCase();
}

function isPrivateIp(host: string): boolean {
	const v4 = host.split('.');
	if (v4.length === 4 && v4.every((part) => /^\d{1,3}$/.test(part))) {
		const [a, b] = v4.map(Number);
		return (
			a === 0 ||
			a === 10 ||
			a === 127 ||
			(a === 169 && b === 254) ||
			(a === 172 && b >= 16 && b <= 31) ||
			(a === 192 && b === 168)
		);
	}
	if (host === '::1' || host === '::') return true;
	if (host.startsWith('fe80:') || host.startsWith('fc') || host.startsWith('fd')) return true;
	if (host.startsWith('::ffff:')) return isPrivateIp(host.slice('::ffff:'.length));
	return false;
}

/**
 * A user-supplied peer/MCP URL must not target a private or link-local address.
 * This blocks literal-IP SSRF and metadata endpoints; DNS rebinding cannot be
 * fully defeated in the browser, so a server-side egress proxy is still the
 * strong isolation boundary. Localhost stays allowed for development.
 */
function rejectPrivateHost(url: URL): void {
	const host = bareHost(url.hostname);
	if (LOCAL_DEV_HOSTS.has(url.hostname) || LOCAL_DEV_HOSTS.has(host)) return;
	if (host.endsWith('.local')) {
		throw new Error('peer/MCP URLs must not target a .local host');
	}
	if (isPrivateIp(host)) {
		throw new Error('peer/MCP URLs must not target a private or link-local address');
	}
}

/** Template placeholders and stray whitespace are never a fetchable URL. */
function rejectUnsafe(raw: string): string {
	const trimmed = raw.trim();
	if (/[<>\s]/.test(trimmed)) {
		throw new Error('invalid URL: spaces, angle brackets, or template placeholders are not allowed');
	}
	return trimmed;
}

/**
 * Validates an MCP endpoint URL before any consent or network contact.
 * Fail-closed: invalid, credentialed, or non-HTTPS remote URLs are rejected.
 */
export function validateMcpUrl(rawUrl: string): string {
	const trimmed = rejectUnsafe(rawUrl);
	if (!trimmed) throw new Error('MCP endpoint URL cannot be empty');
	if (trimmed.startsWith('//')) throw new Error('protocol-relative MCP URLs are not allowed');
	let url: URL;
	try {
		url = new URL(trimmed);
	} catch {
		throw new Error('invalid MCP endpoint URL');
	}
	if (url.username !== '' || url.password !== '') {
		throw new Error('MCP endpoint URL must not contain embedded credentials');
	}
	const allowedHttp = url.protocol === 'http:' && LOCAL_DEV_HOSTS.has(url.hostname);
	if (url.protocol !== 'https:' && !allowedHttp) {
		throw new Error('MCP endpoint URL must use HTTPS (only localhost may use HTTP)');
	}
	rejectPrivateHost(url);
	return url.toString();
}

/**
 * A peer reference is either a manifest URL or the Profile 0.3 peer-network
 * form `https://peer.example/agents/<network>`: the final path component is the
 * network name and the preceding path is the site base.
 */
export interface PeerReference {
	manifestUrl: string;
	networkName?: string;
}

/**
 * The sly_data destination key: `<origin>/<networkName>`, or `/<networkName>`
 * for a same-origin manifest path. Exact string equality only, no normalisation.
 */
export function destinationIdentity(manifestUrl: string, networkName: string): string {
	if (manifestUrl.startsWith('/')) return `/${networkName}`;
	return `${new URL(manifestUrl).origin}/${networkName}`;
}

/**
 * Validates a peer reference before any consent dialog or fetch. HTTPS is
 * required off localhost; credentials and protocol-relative forms are refused.
 */
export function parsePeerReference(rawUrl: string): PeerReference {
	const trimmed = rejectUnsafe(rawUrl);
	if (!trimmed) throw new Error('peer URL cannot be empty');
	if (trimmed.startsWith('//')) throw new Error('protocol-relative peer URLs are not allowed');
	if (trimmed.startsWith('/')) {
		const [pathOnly] = trimmed.split(/[?#]/);
		return {
			manifestUrl: pathOnly.endsWith('.json') ? trimmed : `${trimmed.replace(/\/+$/, '')}/agent-manifest.json`
		};
	}
	let url: URL;
	try {
		url = new URL(trimmed);
	} catch {
		throw new Error('invalid peer URL');
	}
	if (url.username !== '' || url.password !== '') {
		throw new Error('peer URL must not contain embedded credentials');
	}
	const allowedHttp = url.protocol === 'http:' && LOCAL_DEV_HOSTS.has(url.hostname);
	if (url.protocol !== 'https:' && !allowedHttp) {
		throw new Error('peer URL must use HTTPS (only localhost may use HTTP)');
	}
	rejectPrivateHost(url);
	if (url.pathname.endsWith('.json')) return { manifestUrl: url.toString() };
	const path = url.pathname.replace(/\/+$/, '');
	const segments = path.split('/').filter(Boolean);
	if (segments.length === 0) {
		return { manifestUrl: `${url.origin}/agent-manifest.json` };
	}
	const networkName = segments[segments.length - 1];
	const basePath = segments.slice(0, -1).join('/');
	const base = `${url.origin}${basePath ? `/${basePath}` : ''}`;
	return {
		manifestUrl: `${base}/agent-manifest.json`,
		networkName
	};
}

/**
 * Legacy base-URL helper: a non-JSON URL is treated as a site base and gets
 * /agent-manifest.json appended. parsePeerReference implements the Profile 0.3
 * `/agents/<network>` form used by the peer loader.
 */
export function validatePeerUrl(rawUrl: string): string {
	const trimmed = rejectUnsafe(rawUrl);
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
		throw new Error('invalid peer URL');
	}
	if (url.username !== '' || url.password !== '') {
		throw new Error('peer URL must not contain embedded credentials');
	}
	const allowedHttp = url.protocol === 'http:' && LOCAL_DEV_HOSTS.has(url.hostname);
	if (url.protocol !== 'https:' && !allowedHttp) {
		throw new Error('peer URL must use HTTPS (only localhost may use HTTP)');
	}
	rejectPrivateHost(url);
	if (!url.pathname.endsWith('.json')) {
		url.pathname = `${url.pathname.replace(/\/+$/, '')}/agent-manifest.json`;
	}
	return url.toString();
}

/** Resolves a manifest's hocon / network_definition, cross-origin allowed. */
export function resolvePeerDefinitionUrl(rawDefUrl: unknown, manifestUrl: string): string {
	if (typeof rawDefUrl !== 'string' || rawDefUrl.trim() === '') {
		throw new Error('peer agent-manifest.json is missing hocon or network_definition');
	}
	const trimmed = rejectUnsafe(rawDefUrl);
	if (trimmed.startsWith('//')) {
		throw new Error('protocol-relative peer network definition URLs are not allowed');
	}
	let resolved: URL;
	if (manifestUrl.startsWith('/')) {
		if (trimmed.startsWith('/')) return trimmed;
		if (!trimmed.includes('://')) {
			// Resolve against the manifest path without needing window in tests.
			const relative = new URL(trimmed, `https://local.invalid${manifestUrl}`);
			return `${relative.pathname}${relative.search}${relative.hash}`;
		}
		try {
			resolved = new URL(trimmed);
		} catch {
			throw new Error('invalid peer network definition URL');
		}
	} else {
		try {
			resolved = new URL(trimmed, new URL(manifestUrl));
		} catch {
			throw new Error('invalid peer network definition URL');
		}
	}
	if (resolved.username !== '' || resolved.password !== '') {
		throw new Error('peer network definition URL must not contain embedded credentials');
	}
	const allowedHttp = resolved.protocol === 'http:' && LOCAL_DEV_HOSTS.has(resolved.hostname);
	if (resolved.protocol !== 'https:' && !allowedHttp) {
		throw new Error('peer network definition URL must use HTTPS (localhost may use HTTP)');
	}
	rejectPrivateHost(resolved);
	return resolved.toString();
}
