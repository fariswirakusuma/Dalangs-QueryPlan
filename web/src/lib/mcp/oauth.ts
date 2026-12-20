// Browser-mediated OAuth 2.1 Authorization Code + PKCE for MCP servers.
//
// All metadata fetches use the caller's fetch implementation and omit
// credentials. Tokens live only in the in-memory McpOAuthStore keyed by the
// exact MCP endpoint; they never enter a URL, an error string, a log, a peer
// payload, sly_data, or telemetry. Discovery is fail closed: an issuer or token
// endpoint that is not HTTPS (localhost excepted), a missing S256 challenge
// method, or missing dynamic client registration throws instead of falling back.

import { parseUntrustedJson } from '#lib/agents/json-safety';
import { validateMcpUrl } from '#lib/agents/peerUrl';
import { fetchLimited } from '#lib/agents/remoteFetch';

export interface Pkce {
	verifier: string;
	challenge: string;
	state: string;
}

export interface OAuthMetadata {
	resource: string;
	issuer: string;
	authorizationEndpoint: string;
	tokenEndpoint: string;
	registrationEndpoint?: string;
	scopesSupported?: string[];
}

export interface McpOAuthTokens {
	accessToken: string;
	refreshToken?: string;
	expiresAt?: number;
}

export interface McpOAuthEntry {
	tokens: McpOAuthTokens;
	clientId: string;
	meta: OAuthMetadata;
}

type FetchImpl = typeof fetch;

function fetchWith(fetchImpl?: FetchImpl): FetchImpl {
	return fetchImpl ?? ((input, init) => fetch(input, init));
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function base64url(bytes: Uint8Array): string {
	let binary = '';
	for (const byte of bytes) binary += String.fromCharCode(byte);
	return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

/** RFC 7636 S256: base64url(SHA-256(ASCII(verifier))). */
export async function pkceChallenge(verifier: string): Promise<string> {
	const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier));
	return base64url(new Uint8Array(digest));
}

export async function createPkce(): Promise<Pkce> {
	const verifierBytes = new Uint8Array(64);
	const stateBytes = new Uint8Array(32);
	crypto.getRandomValues(verifierBytes);
	crypto.getRandomValues(stateBytes);
	const verifier = base64url(verifierBytes);
	return {
		verifier,
		challenge: await pkceChallenge(verifier),
		state: base64url(stateBytes)
	};
}

function validateOAuthUrl(raw: unknown, label: string): string {
	if (typeof raw !== 'string' || raw.trim() === '') {
		throw new Error(`OAuth metadata is missing ${label}`);
	}
	try {
		return validateMcpUrl(raw);
	} catch (error) {
		throw new Error(
			`${label} is not a valid OAuth URL: ${error instanceof Error ? error.message : String(error)}`
		);
	}
}

async function getJson(url: string, fetchImpl: FetchImpl): Promise<{ status: number; ok: boolean; data: unknown }> {
	const { response, text } = await fetchLimited(
		url,
		{
			method: 'GET',
			headers: { Accept: 'application/json' },
			credentials: 'omit'
		},
		fetchImpl
	);
	let data: unknown = null;
	if (response.ok && text.trim() !== '') data = parseUntrustedJson(text);
	return { status: response.status, ok: response.ok, data };
}

async function protectedResourceIssuer(
	resourceUrl: string,
	fetchImpl: FetchImpl
): Promise<string | null> {
	const url = new URL(resourceUrl);
	const path = url.pathname.replace(/\/+$/, '');
	const candidates = [`${url.origin}/.well-known/oauth-protected-resource`];
	if (path !== '' && path !== '/') {
		candidates.push(`${url.origin}/.well-known/oauth-protected-resource${path}`);
	}
	for (const candidate of candidates) {
		try {
			const { ok, data } = await getJson(candidate, fetchImpl);
			if (!ok || !isRecord(data)) continue;
			const servers = Array.isArray(data.authorization_servers)
				? data.authorization_servers.filter(
						(entry): entry is string => typeof entry === 'string' && entry.trim() !== ''
					)
				: [];
			if (servers.length > 0) return servers[0];
		} catch {
			// Try the next documented location, then fail closed below.
		}
	}
	return null;
}

function parseAuthorizationServerMetadata(data: unknown): Omit<OAuthMetadata, 'resource' | 'issuer'> {
	if (!isRecord(data)) throw new Error('OAuth authorization server metadata is not a JSON object');
	const authorizationEndpoint = validateOAuthUrl(data.authorization_endpoint, 'authorization_endpoint');
	const tokenEndpoint = validateOAuthUrl(data.token_endpoint, 'token_endpoint');
	let registrationEndpoint: string | undefined;
	if (data.registration_endpoint !== undefined) {
		registrationEndpoint = validateOAuthUrl(data.registration_endpoint, 'registration_endpoint');
	}
	const methods = Array.isArray(data.code_challenge_methods_supported)
		? data.code_challenge_methods_supported
		: [];
	if (!methods.includes('S256')) {
		throw new Error(
			'OAuth authorization server does not advertise PKCE S256 (code_challenge_methods_supported); refusing sign-in'
		);
	}
	const scopes = Array.isArray(data.scopes_supported)
		? data.scopes_supported.filter((scope): scope is string => typeof scope === 'string' && scope.trim() !== '')
		: [];
	return {
		authorizationEndpoint,
		tokenEndpoint,
		...(registrationEndpoint ? { registrationEndpoint } : {}),
		...(scopes.length > 0 ? { scopesSupported: scopes } : {})
	};
}

export async function discoverOAuth(serverUrl: string, fetchImpl?: FetchImpl): Promise<OAuthMetadata> {
	const impl = fetchWith(fetchImpl);
	const resource = validateMcpUrl(serverUrl);
	const issuerRaw = await protectedResourceIssuer(resource, impl);
	if (!issuerRaw) {
		throw new Error(
			'OAuth protected resource metadata is unavailable or declares no authorization_servers; refusing sign-in'
		);
	}
	let issuer: string;
	try {
		issuer = validateMcpUrl(issuerRaw);
	} catch (error) {
		throw new Error(
			`OAuth issuer is not a valid URL: ${error instanceof Error ? error.message : String(error)}`
		);
	}
	const issuerBase = issuer.replace(/\/+$/, '');
	const primary = `${issuerBase}/.well-known/oauth-authorization-server`;
	let metadata: unknown;
	try {
		let response = await getJson(primary, impl);
		if (response.status === 404) {
			response = await getJson(`${issuerBase}/.well-known/openid-configuration`, impl);
		}
		if (!response.ok) {
			throw new Error(`OAuth authorization server metadata answered HTTP ${response.status}`);
		}
		metadata = response.data;
	} catch (error) {
		if (error instanceof Error && error.message.startsWith('OAuth authorization server metadata')) throw error;
		throw new Error(
			`OAuth authorization server metadata unavailable (${error instanceof Error ? error.message : String(error)})`
		);
	}
	return { resource, issuer, ...parseAuthorizationServerMetadata(metadata) };
}

export async function registerClient(
	meta: OAuthMetadata,
	redirectUri: string,
	fetchImpl?: FetchImpl
): Promise<string> {
	if (!meta.registrationEndpoint) {
		throw new Error(
			'authorization server does not support dynamic client registration; use a manual token'
		);
	}
	const impl = fetchWith(fetchImpl);
	const { response, text } = await fetchLimited(
		meta.registrationEndpoint,
		{
			method: 'POST',
			headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
			credentials: 'omit',
			body: JSON.stringify({
				client_name: 'Dalangs QueryPlan',
				redirect_uris: [redirectUri],
				grant_types: ['authorization_code', 'refresh_token'],
				response_types: ['code'],
				token_endpoint_auth_method: 'none'
			})
		},
		impl
	);
	if (!response.ok) {
		throw new Error(`OAuth client registration failed (HTTP ${response.status})`);
	}
	let data: unknown;
	try {
		data = parseUntrustedJson(text);
	} catch {
		throw new Error('OAuth client registration returned invalid JSON');
	}
	if (!isRecord(data) || typeof data.client_id !== 'string' || data.client_id.trim() === '') {
		throw new Error('OAuth client registration response is missing client_id');
	}
	return data.client_id;
}

export function buildAuthorizeUrl(
	meta: OAuthMetadata,
	clientId: string,
	redirectUri: string,
	pkce: Pick<Pkce, 'challenge' | 'state'>
): string {
	const url = new URL(meta.authorizationEndpoint);
	url.searchParams.set('response_type', 'code');
	url.searchParams.set('client_id', clientId);
	url.searchParams.set('redirect_uri', redirectUri);
	url.searchParams.set('code_challenge', pkce.challenge);
	url.searchParams.set('code_challenge_method', 'S256');
	url.searchParams.set('state', pkce.state);
	url.searchParams.set('resource', meta.resource);
	if (meta.scopesSupported && meta.scopesSupported.length > 0) {
		url.searchParams.set('scope', meta.scopesSupported.join(' '));
	}
	return url.toString();
}

function parseTokenResponse(data: unknown, status: number): McpOAuthTokens {
	if (!isRecord(data)) throw new Error(`OAuth token response is not a JSON object (HTTP ${status})`);
	if (typeof data.access_token !== 'string' || data.access_token === '') {
		throw new Error('OAuth token response is missing access_token');
	}
	if (
		data.token_type !== undefined &&
		(typeof data.token_type !== 'string' || data.token_type.toLowerCase() !== 'bearer')
	) {
		throw new Error('OAuth token response has an unsupported token_type');
	}
	const expiresIn =
		typeof data.expires_in === 'number' && Number.isFinite(data.expires_in) && data.expires_in > 0
			? data.expires_in
			: undefined;
	const refreshToken =
		typeof data.refresh_token === 'string' && data.refresh_token !== '' ? data.refresh_token : undefined;
	return {
		accessToken: data.access_token,
		...(refreshToken ? { refreshToken } : {}),
		...(expiresIn !== undefined ? { expiresAt: Date.now() + expiresIn * 1000 } : {})
	};
}

async function postToken(
	endpoint: string,
	params: Record<string, string>,
	fetchImpl: FetchImpl
): Promise<McpOAuthTokens> {
	const { response, text } = await fetchLimited(
		endpoint,
		{
			method: 'POST',
			headers: {
				'Content-Type': 'application/x-www-form-urlencoded',
				Accept: 'application/json'
			},
			credentials: 'omit',
			body: new URLSearchParams(params).toString()
		},
		fetchImpl
	);
	let data: unknown = null;
	if (text.trim() !== '') {
		try {
			data = parseUntrustedJson(text);
		} catch {
			data = null;
		}
	}
	if (!response.ok) {
		// Only the HTTP status and a strict OAuth error code are echoed: never a
		// token, authorization code, or verifier from the request or response.
		const oauthError =
			isRecord(data) &&
			typeof data.error === 'string' &&
			/^[A-Za-z0-9._-]{1,64}$/.test(data.error)
				? ` (${data.error})`
				: '';
		throw new Error(`OAuth token request failed: HTTP ${response.status}${oauthError}`);
	}
	return parseTokenResponse(data, response.status);
}

export async function exchangeCode(input: {
	meta: OAuthMetadata;
	clientId: string;
	redirectUri: string;
	code: string;
	verifier: string;
	fetchImpl?: FetchImpl;
}): Promise<McpOAuthTokens> {
	return postToken(
		input.meta.tokenEndpoint,
		{
			grant_type: 'authorization_code',
			code: input.code,
			redirect_uri: input.redirectUri,
			client_id: input.clientId,
			code_verifier: input.verifier,
			resource: input.meta.resource
		},
		fetchWith(input.fetchImpl)
	);
}

export async function refreshAccessToken(input: {
	meta: OAuthMetadata;
	clientId: string;
	refreshToken: string;
	fetchImpl?: FetchImpl;
}): Promise<McpOAuthTokens> {
	return postToken(
		input.meta.tokenEndpoint,
		{
			grant_type: 'refresh_token',
			refresh_token: input.refreshToken,
			client_id: input.clientId,
			resource: input.meta.resource
		},
		fetchWith(input.fetchImpl)
	);
}

/** Tab-memory only, exact-endpoint scoped. Nothing here is serializable storage. */
export class McpOAuthStore {
	#entries = new Map<string, McpOAuthEntry>();

	get(endpoint: string): McpOAuthEntry | undefined {
		return this.#entries.get(endpoint);
	}

	set(endpoint: string, entry: McpOAuthEntry): void {
		this.#entries.set(endpoint, entry);
	}

	clear(endpoint: string): void {
		this.#entries.delete(endpoint);
	}

	needsRefresh(endpoint: string, now = Date.now(), skewMs = 30_000): boolean {
		const expiresAt = this.#entries.get(endpoint)?.tokens.expiresAt;
		return expiresAt !== undefined && now + skewMs >= expiresAt;
	}
}
