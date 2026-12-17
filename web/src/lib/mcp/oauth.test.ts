import { describe, expect, it, vi } from 'vitest';
import {
	McpOAuthStore,
	buildAuthorizeUrl,
	createPkce,
	discoverOAuth,
	exchangeCode,
	pkceChallenge,
	refreshAccessToken,
	registerClient,
	type OAuthMetadata
} from './oauth';

function json(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'content-type': 'application/json' }
	});
}

const AS_METADATA = {
	authorization_endpoint: 'https://auth.test/authorize',
	token_endpoint: 'https://auth.test/token',
	registration_endpoint: 'https://auth.test/register',
	code_challenge_methods_supported: ['S256'],
	scopes_supported: ['mcp:read']
};

function discoveryFetch(
	protectedResource: (url: string) => Response = () =>
		json({ authorization_servers: ['https://auth.test'] }),
	asMetadata: (url: string) => Response = () => json(AS_METADATA)
): typeof fetch {
	return vi.fn(async (input: string | URL | Request) => {
		const url = String(input);
		if (url.includes('/.well-known/oauth-protected-resource')) return protectedResource(url);
		if (
			url.includes('/.well-known/oauth-authorization-server') ||
			url.includes('/.well-known/openid-configuration')
		) {
			return asMetadata(url);
		}
		return new Response('', { status: 404 });
	}) as unknown as typeof fetch;
}

const META: OAuthMetadata = {
	resource: 'https://mcp.test/mcp',
	issuer: 'https://auth.test',
	authorizationEndpoint: 'https://auth.test/authorize',
	tokenEndpoint: 'https://auth.test/token',
	registrationEndpoint: 'https://auth.test/register',
	scopesSupported: ['mcp:read']
};

describe('OAuth PKCE helpers', () => {
	it('creates an unreserved verifier, RFC 7636 S256 challenge, and unique state', async () => {
		const first = await createPkce();
		expect(first.verifier.length).toBeGreaterThanOrEqual(43);
		expect(first.verifier.length).toBeLessThanOrEqual(128);
		expect(first.verifier).toMatch(/^[A-Za-z0-9\-._~]+$/);
		expect(first.challenge).toMatch(/^[A-Za-z0-9_-]+$/);
		expect(first.challenge).not.toContain('=');
		expect(first.state.length).toBeGreaterThan(0);
		expect(first.challenge).toBe(await pkceChallenge(first.verifier));
		const second = await createPkce();
		expect(second.state).not.toBe(first.state);
		expect(second.verifier).not.toBe(first.verifier);
	});

	it('matches the RFC 7636 S256 test vector', async () => {
		expect(await pkceChallenge('dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk')).toBe(
			'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM'
		);
	});
});

describe('OAuth discovery', () => {
	it('parses protected resource and authorization server metadata', async () => {
		const fetchImpl = discoveryFetch();
		const meta = await discoverOAuth('https://mcp.test/mcp', fetchImpl);
		expect(meta).toEqual({
			resource: 'https://mcp.test/mcp',
			issuer: 'https://auth.test/',
			authorizationEndpoint: 'https://auth.test/authorize',
			tokenEndpoint: 'https://auth.test/token',
			registrationEndpoint: 'https://auth.test/register',
			scopesSupported: ['mcp:read']
		});
	});

	it('falls back to path-suffixed protected resource metadata', async () => {
		const seen: string[] = [];
		const fetchImpl = discoveryFetch((url) => {
			seen.push(url);
			if (url === 'https://mcp.test/.well-known/oauth-protected-resource') {
				return new Response('', { status: 404 });
			}
			if (url === 'https://mcp.test/.well-known/oauth-protected-resource/v1/mcp') {
				return json({ authorization_servers: ['https://auth.test'] });
			}
			return new Response('', { status: 404 });
		});
		const meta = await discoverOAuth('https://mcp.test/v1/mcp', fetchImpl);
		expect(meta.issuer).toBe('https://auth.test/');
		expect(seen).toContain('https://mcp.test/.well-known/oauth-protected-resource');
		expect(seen).toContain('https://mcp.test/.well-known/oauth-protected-resource/v1/mcp');
	});

	it('fails when authorization_servers is missing or empty', async () => {
		await expect(
			discoverOAuth('https://mcp.test/mcp', discoveryFetch(() => json({})))
		).rejects.toThrow(/authorization_servers/);
		await expect(
			discoverOAuth(
				'https://mcp.test/mcp',
				discoveryFetch(() => json({ authorization_servers: [] }))
			)
		).rejects.toThrow(/authorization_servers/);
	});

	it('fails on a non-HTTPS non-localhost issuer', async () => {
		await expect(
			discoverOAuth(
				'https://mcp.test/mcp',
				discoveryFetch(() => json({ authorization_servers: ['http://auth.test'] }))
			)
		).rejects.toThrow(/issuer/i);
	});

	it('fails on missing token_endpoint', async () => {
		const fetchImpl = discoveryFetch(undefined, () =>
			json({ ...AS_METADATA, token_endpoint: undefined })
		);
		await expect(discoverOAuth('https://mcp.test/mcp', fetchImpl)).rejects.toThrow(
			/token_endpoint/
		);
	});

	it('fails closed when S256 is not advertised', async () => {
		for (const methods of [undefined, ['plain']]) {
			const fetchImpl = discoveryFetch(undefined, () =>
				json({
					...AS_METADATA,
					code_challenge_methods_supported: methods
				})
			);
			await expect(discoverOAuth('https://mcp.test/mcp', fetchImpl)).rejects.toThrow(/S256/);
		}
	});

	it('falls back to openid-configuration on a 404', async () => {
		const fetchImpl = discoveryFetch(undefined, (url) => {
			if (url.endsWith('/openid-configuration')) return json(AS_METADATA);
			return new Response('', { status: 404 });
		});
		const meta = await discoverOAuth('https://mcp.test/mcp', fetchImpl);
		expect(meta.tokenEndpoint).toBe('https://auth.test/token');
	});
});

describe('OAuth client registration', () => {
	it('POSTs the public client shape and reads client_id', async () => {
		let seenUrl = '';
		let seenInit: RequestInit | undefined;
		const fetchImpl = vi.fn(async (input: string | URL | Request, init?: RequestInit) => {
			seenUrl = String(input);
			seenInit = init;
			return json({ client_id: 'client-123' }, 201);
		}) as unknown as typeof fetch;
		const clientId = await registerClient(
			META,
			'https://app.test/mcp-oauth-callback.html',
			fetchImpl
		);
		expect(clientId).toBe('client-123');
		expect(seenUrl).toBe('https://auth.test/register');
		expect(seenInit?.method).toBe('POST');
		expect((seenInit?.headers as Record<string, string>)['Content-Type']).toBe('application/json');
		expect(JSON.parse(String(seenInit?.body))).toEqual({
			client_name: 'Dalangs QueryPlan',
			redirect_uris: ['https://app.test/mcp-oauth-callback.html'],
			grant_types: ['authorization_code', 'refresh_token'],
			response_types: ['code'],
			token_endpoint_auth_method: 'none'
		});
	});

	it('fails closed when dynamic registration is unsupported', async () => {
		const { registrationEndpoint: _omitted, ...metaWithout } = META;
		void _omitted;
		await expect(
			registerClient(metaWithout, 'https://app.test/mcp-oauth-callback.html')
		).rejects.toThrow(/dynamic client registration.*manual token/i);
	});

	it('fails on a non-2xx response or missing client_id', async () => {
		const badStatus = vi.fn(async () => new Response('no', { status: 400 })) as unknown as typeof fetch;
		await expect(registerClient(META, 'https://app.test/cb', badStatus)).rejects.toThrow(/400/);
		const noId = vi.fn(async () => json({})) as unknown as typeof fetch;
		await expect(registerClient(META, 'https://app.test/cb', noId)).rejects.toThrow(/client_id/);
	});
});

describe('OAuth authorize URL', () => {
	const pkce = { verifier: 'v', challenge: 'chal', state: 'state-1' };

	it('sets every required parameter and preserves existing query', () => {
		const url = new URL(
			buildAuthorizeUrl(
				{ ...META, authorizationEndpoint: 'https://auth.test/authorize?prompt=consent' },
				'client-123',
				'https://app.test/mcp-oauth-callback.html',
				pkce
			)
		);
		expect(url.origin + url.pathname).toBe('https://auth.test/authorize');
		expect(url.searchParams.get('prompt')).toBe('consent');
		expect(url.searchParams.get('response_type')).toBe('code');
		expect(url.searchParams.get('client_id')).toBe('client-123');
		expect(url.searchParams.get('redirect_uri')).toBe('https://app.test/mcp-oauth-callback.html');
		expect(url.searchParams.get('code_challenge')).toBe('chal');
		expect(url.searchParams.get('code_challenge_method')).toBe('S256');
		expect(url.searchParams.get('state')).toBe('state-1');
		expect(url.searchParams.get('resource')).toBe('https://mcp.test/mcp');
		expect(url.searchParams.get('scope')).toBe('mcp:read');
	});

	it('omits scope when scopesSupported is empty', () => {
		const url = new URL(
			buildAuthorizeUrl(
				{ ...META, scopesSupported: [] },
				'client-123',
				'https://app.test/cb',
				pkce
			)
		);
		expect(url.searchParams.has('scope')).toBe(false);
	});
});

describe('OAuth token exchange and refresh', () => {
	it('exchanges a code with form-encoded PKCE fields and parses expiry/refresh', async () => {
		let seenInit: RequestInit | undefined;
		let seenUrl = '';
		const fetchImpl = vi.fn(async (input: string | URL | Request, init?: RequestInit) => {
			seenUrl = String(input);
			seenInit = init;
			return json({
				access_token: 'access-secret',
				token_type: 'Bearer',
				expires_in: 3600,
				refresh_token: 'refresh-secret'
			});
		}) as unknown as typeof fetch;
		const before = Date.now();
		const tokens = await exchangeCode({
			meta: META,
			clientId: 'client-123',
			redirectUri: 'https://app.test/cb',
			code: 'auth-code-secret',
			verifier: 'verifier-secret',
			fetchImpl
		});
		expect(seenUrl).toBe('https://auth.test/token');
		expect(seenInit?.method).toBe('POST');
		expect((seenInit?.headers as Record<string, string>)['Content-Type']).toBe(
			'application/x-www-form-urlencoded'
		);
		expect(seenInit?.credentials).toBe('omit');
		const body = new URLSearchParams(String(seenInit?.body));
		expect(body.get('grant_type')).toBe('authorization_code');
		expect(body.get('code')).toBe('auth-code-secret');
		expect(body.get('redirect_uri')).toBe('https://app.test/cb');
		expect(body.get('client_id')).toBe('client-123');
		expect(body.get('code_verifier')).toBe('verifier-secret');
		expect(body.get('resource')).toBe('https://mcp.test/mcp');
		expect(tokens.accessToken).toBe('access-secret');
		expect(tokens.refreshToken).toBe('refresh-secret');
		expect(tokens.expiresAt).toBeGreaterThanOrEqual(before + 3_600_000);
		expect(tokens.expiresAt).toBeLessThanOrEqual(Date.now() + 3_600_000);
	});

	it('fails on non-2xx without echoing token, code, or verifier values', async () => {
		const fetchImpl = vi.fn(async () =>
			json({ error: 'invalid_grant', access_token: 'leak-access' }, 400)
		) as unknown as typeof fetch;
		const failure = exchangeCode({
			meta: META,
			clientId: 'client-123',
			redirectUri: 'https://app.test/cb',
			code: 'auth-code-secret',
			verifier: 'verifier-secret',
			fetchImpl
		});
		await expect(failure).rejects.toThrow(/400.*invalid_grant/);
		await failure.catch((error: Error) => {
			expect(error.message).not.toContain('leak-access');
			expect(error.message).not.toContain('auth-code-secret');
			expect(error.message).not.toContain('verifier-secret');
		});
	});

	it('fails when access_token is missing', async () => {
		const fetchImpl = vi.fn(async () => json({ token_type: 'Bearer' })) as unknown as typeof fetch;
		await expect(
			exchangeCode({
				meta: META,
				clientId: 'c',
				redirectUri: 'https://app.test/cb',
				code: 'code',
				verifier: 'verifier',
				fetchImpl
			})
		).rejects.toThrow(/access_token/);
	});

	it('rotates the refresh token and updates expiry', async () => {
		let body: URLSearchParams | undefined;
		const fetchImpl = vi.fn(async (_input: string | URL | Request, init?: RequestInit) => {
			body = new URLSearchParams(String(init?.body));
			return json({
				access_token: 'access-2',
				token_type: 'bearer',
				expires_in: 120,
				refresh_token: 'refresh-2'
			});
		}) as unknown as typeof fetch;
		const before = Date.now();
		const tokens = await refreshAccessToken({
			meta: META,
			clientId: 'client-123',
			refreshToken: 'refresh-1',
			fetchImpl
		});
		expect(body?.get('grant_type')).toBe('refresh_token');
		expect(body?.get('refresh_token')).toBe('refresh-1');
		expect(body?.get('client_id')).toBe('client-123');
		expect(tokens.accessToken).toBe('access-2');
		expect(tokens.refreshToken).toBe('refresh-2');
		expect(tokens.expiresAt).toBeGreaterThanOrEqual(before + 120_000);
	});
});

describe('McpOAuthStore', () => {
	it('scopes entries to the exact endpoint, flags refresh, and clears', () => {
		const store = new McpOAuthStore();
		store.set('https://mcp.test/mcp', {
			tokens: { accessToken: 'a', refreshToken: 'r', expiresAt: 10_000 },
			clientId: 'c',
			meta: META
		});
		expect(store.get('https://mcp.test/mcp')?.tokens.accessToken).toBe('a');
		expect(store.get('https://mcp.test/other')).toBeUndefined();
		expect(store.get('https://other.test/mcp')).toBeUndefined();
		expect(store.needsRefresh('https://mcp.test/mcp', 5_000, 1_000)).toBe(false);
		expect(store.needsRefresh('https://mcp.test/mcp', 9_000, 1_000)).toBe(true);
		expect(store.needsRefresh('https://mcp.test/other', 9_000, 1_000)).toBe(false);
		expect(JSON.stringify(store)).toBe('{}');
		store.set('https://mcp.test/forever', {
			tokens: { accessToken: 'b' },
			clientId: 'c',
			meta: META
		});
		expect(store.needsRefresh('https://mcp.test/forever', 2_000_000_000_000)).toBe(false);
		store.clear('https://mcp.test/mcp');
		expect(store.get('https://mcp.test/mcp')).toBeUndefined();
	});
});
