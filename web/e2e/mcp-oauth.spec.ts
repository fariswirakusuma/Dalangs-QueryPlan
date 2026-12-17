import { createHash } from 'node:crypto';
import { expect, test, type BrowserContext, type Page, type Route } from '@playwright/test';
import { ready } from './support';

// Browser-mediated MCP OAuth 2.1 Authorization Code + PKCE, proven against
// Playwright route mocks so no extra server is needed. The popup still runs the
// real static callback page on the app origin, and the token/code exchange is
// verified with the same SHA-256 S256 transform the client uses.

const MCP_ENDPOINT = 'https://mcp.test/mcp';
const APP_ORIGIN = (process.env.DALANGS_E2E_BASE ?? 'http://localhost:3030').replace(/\/+$/, '');
const TOOLS = [
	{ name: 'introspect_catalog', description: 'Read catalog metadata', inputSchema: { type: 'object' } },
	{ name: 'explain_plan', description: 'Read plan metadata', inputSchema: { type: 'object' } }
];
const INTROSPECT_PAYLOAD = {
	databases: [
		{
			name: 'shop',
			dialect: 'postgres',
			schemas: [
				{
					name: 'public',
					tables: [
						{
							name: 'orders',
							rows: 1200,
							columns: [
								{ name: 'id', distinct: 1200, indexed: true, type: 'integer' },
								{ name: 'customer_id', distinct: 300, type: 'integer' }
							]
						}
					]
				}
			]
		}
	]
};

interface MockState {
	allRequests: { url: string; authorization?: string }[];
	authorize: URLSearchParams | null;
	registerBody: Record<string, unknown> | null;
	tokenRequests: URLSearchParams[];
	tokenViolations: string[];
	mcpRequests: { method: string; id?: unknown; authorization?: string; session?: string }[];
	mcpCalls: { tool?: string; authorization?: string }[];
	refreshStatus: number;
	refreshAccessToken: string;
	rejectAt1: boolean;
}

function base64url(bytes: Buffer): string {
	return bytes.toString('base64').replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

async function installOAuthMocks(
	context: BrowserContext,
	options: { refreshStatus?: number; refreshAccessToken?: string; rejectAt1?: boolean } = {}
): Promise<MockState> {
	const state: MockState = {
		allRequests: [],
		authorize: null,
		registerBody: null,
		tokenRequests: [],
		tokenViolations: [],
		mcpRequests: [],
		mcpCalls: [],
		refreshStatus: options.refreshStatus ?? 200,
		refreshAccessToken: options.refreshAccessToken ?? 'at-2',
		rejectAt1: options.rejectAt1 ?? false
	};

	context.on('request', (request) => {
		state.allRequests.push({
			url: request.url(),
			authorization: request.headers()['authorization']
		});
	});

	await context.route(/^https:\/\/(?:mcp|auth)\.test\//, async (route: Route) => {
		const request = route.request();
		const url = new URL(request.url());
		const origin = request.headers()['origin'] ?? APP_ORIGIN;
		const cors = {
			'Access-Control-Allow-Origin': origin,
			'Access-Control-Allow-Methods': 'GET, POST, OPTIONS',
			'Access-Control-Allow-Headers':
				request.headers()['access-control-request-headers'] ??
				'authorization, content-type, accept, mcp-session-id, mcp-protocol-version',
			'Access-Control-Expose-Headers': 'mcp-session-id',
			Vary: 'Origin'
		};
		if (request.method() === 'OPTIONS') {
			await route.fulfill({ status: 204, headers: cors });
			return;
		}

		if (url.hostname === 'mcp.test' && url.pathname === '/.well-known/oauth-protected-resource') {
			await route.fulfill({
				status: 200,
				headers: { ...cors, 'Content-Type': 'application/json' },
				body: JSON.stringify({ authorization_servers: ['https://auth.test'] })
			});
			return;
		}
		if (url.hostname === 'auth.test' && url.pathname === '/.well-known/oauth-authorization-server') {
			await route.fulfill({
				status: 200,
				headers: { ...cors, 'Content-Type': 'application/json' },
				body: JSON.stringify({
					issuer: 'https://auth.test',
					authorization_endpoint: 'https://auth.test/authorize',
					token_endpoint: 'https://auth.test/token',
					registration_endpoint: 'https://auth.test/register',
					code_challenge_methods_supported: ['S256']
				})
			});
			return;
		}
		if (url.hostname === 'auth.test' && url.pathname === '/register' && request.method() === 'POST') {
			state.registerBody = JSON.parse(request.postData() ?? '{}') as Record<string, unknown>;
			await route.fulfill({
				status: 200,
				headers: { ...cors, 'Content-Type': 'application/json' },
				body: JSON.stringify({ client_id: 'client-e2e' })
			});
			return;
		}
		if (url.hostname === 'auth.test' && url.pathname === '/authorize') {
			state.authorize = url.searchParams;
			const redirectUri = url.searchParams.get('redirect_uri');
			if (!redirectUri) {
				await route.fulfill({ status: 400, headers: cors, body: 'missing redirect_uri' });
				return;
			}
			const target = new URL(redirectUri);
			target.searchParams.set('code', 'code-123');
			target.searchParams.set('state', url.searchParams.get('state') ?? '');
			await route.fulfill({ status: 302, headers: { Location: target.toString() } });
			return;
		}
		if (url.hostname === 'auth.test' && url.pathname === '/token' && request.method() === 'POST') {
			const params = new URLSearchParams(request.postData() ?? '');
			state.tokenRequests.push(params);
			if (params.get('grant_type') === 'authorization_code') {
				if (params.get('code') !== 'code-123') {
					state.tokenViolations.push(`unexpected code: ${params.get('code')}`);
				}
				if (params.get('client_id') !== 'client-e2e') {
					state.tokenViolations.push(`unexpected client_id: ${params.get('client_id')}`);
				}
				if (!(params.get('redirect_uri') ?? '').endsWith('/mcp-oauth-callback.html')) {
					state.tokenViolations.push(`unexpected redirect_uri: ${params.get('redirect_uri')}`);
				}
				const verifier = params.get('code_verifier') ?? '';
				const challenge = state.authorize?.get('code_challenge') ?? '';
				const computed = base64url(createHash('sha256').update(verifier).digest());
				if (!verifier || computed !== challenge) {
					state.tokenViolations.push('PKCE code_verifier does not match authorize code_challenge');
				}
				if (params.get('resource') !== MCP_ENDPOINT) {
					state.tokenViolations.push(`unexpected resource: ${params.get('resource')}`);
				}
				await route.fulfill({
					status: 200,
					headers: { ...cors, 'Content-Type': 'application/json' },
					body: JSON.stringify({
						access_token: 'at-1',
						token_type: 'Bearer',
						expires_in: 3600,
						refresh_token: 'rt-1'
					})
				});
				return;
			}
			if (params.get('grant_type') === 'refresh_token') {
				if (params.get('refresh_token') !== 'rt-1') {
					state.tokenViolations.push(`unexpected refresh_token: ${params.get('refresh_token')}`);
				}
				if (params.get('client_id') !== 'client-e2e') {
					state.tokenViolations.push(`unexpected refresh client_id: ${params.get('client_id')}`);
				}
				if (params.get('resource') !== MCP_ENDPOINT) {
					state.tokenViolations.push(`unexpected refresh resource: ${params.get('resource')}`);
				}
				if (state.refreshStatus !== 200) {
					await route.fulfill({
						status: state.refreshStatus,
						headers: { ...cors, 'Content-Type': 'application/json' },
						body: JSON.stringify({ error: 'invalid_grant' })
					});
					return;
				}
				await route.fulfill({
					status: 200,
					headers: { ...cors, 'Content-Type': 'application/json' },
					body: JSON.stringify({
						access_token: state.refreshAccessToken,
						token_type: 'Bearer',
						expires_in: 3600
					})
				});
				return;
			}
			await route.fulfill({
				status: 400,
				headers: { ...cors, 'Content-Type': 'application/json' },
				body: JSON.stringify({ error: 'unsupported_grant_type' })
			});
			return;
		}
		if (url.hostname === 'mcp.test' && url.pathname === '/mcp' && request.method() === 'POST') {
			let message: { id?: unknown; method?: string; params?: { name?: string; protocolVersion?: string } };
			try {
				message = JSON.parse(request.postData() ?? '{}');
			} catch {
				await route.fulfill({ status: 400, headers: cors, body: '' });
				return;
			}
			const authorization = request.headers()['authorization'];
			state.mcpRequests.push({
				method: message.method ?? '',
				id: message.id,
				authorization,
				session: request.headers()['mcp-session-id']
			});
			if (message.method === 'initialize') {
				await route.fulfill({
					status: 200,
					headers: { ...cors, 'Content-Type': 'application/json', 'Mcp-Session-Id': 'session-1' },
					body: JSON.stringify({
						jsonrpc: '2.0',
						id: message.id,
						result: {
							protocolVersion: message.params?.protocolVersion ?? '2025-06-18',
							capabilities: {},
							serverInfo: { name: 'mock-mcp' }
						}
					})
				});
				return;
			}
			if ((message.method ?? '').startsWith('notifications/')) {
				await route.fulfill({
					status: 202,
					headers: { ...cors, 'Mcp-Session-Id': 'session-1' },
					body: ''
				});
				return;
			}
			if (message.method === 'tools/list') {
				await route.fulfill({
					status: 200,
					headers: { ...cors, 'Content-Type': 'application/json', 'Mcp-Session-Id': 'session-1' },
					body: JSON.stringify({
						jsonrpc: '2.0',
						id: message.id,
						result: { tools: TOOLS }
					})
				});
				return;
			}
			if (message.method === 'tools/call') {
				const tool = message.params?.name;
				state.mcpCalls.push({ tool, authorization });
				if (state.rejectAt1 && authorization === 'Bearer at-1') {
					await route.fulfill({ status: 401, headers: { ...cors, 'WWW-Authenticate': 'Bearer' }, body: '' });
					return;
				}
				if (state.rejectAt1 && authorization !== 'Bearer at-2') {
					await route.fulfill({ status: 401, headers: { ...cors, 'WWW-Authenticate': 'Bearer' }, body: '' });
					return;
				}
				const text =
					tool === 'introspect_catalog'
						? JSON.stringify(INTROSPECT_PAYLOAD)
						: JSON.stringify({ plan: { node_type: 'Index Scan', total_cost: 12.5 } });
				await route.fulfill({
					status: 200,
					headers: { ...cors, 'Content-Type': 'application/json' },
					body: JSON.stringify({
						jsonrpc: '2.0',
						id: message.id,
						result: { content: [{ type: 'text', text }] }
					})
				});
				return;
			}
			await route.fulfill({
				status: 200,
				headers: { ...cors, 'Content-Type': 'application/json' },
				body: JSON.stringify({ jsonrpc: '2.0', id: message.id, result: {} })
			});
			return;
		}
		await route.fulfill({ status: 404, headers: cors, body: '' });
	});

	return state;
}

async function signInWithOAuth(page: Page, context: BrowserContext) {
	await ready(page);
	await page.getByRole('button', { name: 'MCP' }).click();
	const dialog = page.getByRole('dialog', { name: 'Discover MCP service' });
	await expect(dialog).toBeVisible();
	await dialog.getByLabel('MCP endpoint URL').fill(MCP_ENDPOINT);
	await dialog.getByRole('button', { name: 'Sign in with OAuth' }).click();

	const consent = page.getByRole('alertdialog');
	await expect(consent).toBeVisible();
	await expect(consent).toContainText('Sign in to MCP server at https://mcp.test');
	const popupPromise = context.waitForEvent('page');
	await consent.getByRole('button', { name: 'Allow once' }).click();
	const popup = await popupPromise;
	await expect.poll(() => popup.isClosed(), { timeout: 10_000 }).toBe(true);
	await expect(dialog.getByRole('status')).toContainText('MCP mock-mcp: 2 metadata tools discovered.');
	return dialog;
}

test.describe('mcp oauth', () => {
	test('consent denied contacts nothing', async ({ page, context }) => {
		const state = await installOAuthMocks(context);
		await ready(page);
		await page.getByRole('button', { name: 'MCP' }).click();
		const dialog = page.getByRole('dialog', { name: 'Discover MCP service' });
		await expect(dialog).toBeVisible();
		await dialog.getByLabel('MCP endpoint URL').fill(MCP_ENDPOINT);
		await dialog.getByRole('button', { name: 'Sign in with OAuth' }).click();

		const consent = page.getByRole('alertdialog');
		await expect(consent).toBeVisible();
		await expect(consent).toContainText('https://mcp.test');
		await consent.getByRole('button', { name: 'Deny' }).click();
		await expect(consent).toHaveCount(0);

		await expect(dialog.getByRole('status')).toContainText(
			'Fail-closed: MCP OAuth sign-in denied for https://mcp.test.'
		);
		const contacted = state.allRequests.filter((request) => {
			const origin = new URL(request.url).origin;
			return origin === 'https://mcp.test' || origin === 'https://auth.test';
		});
		expect(contacted).toEqual([]);
		expect(context.pages()).toHaveLength(1);
	});

	test('popup callback exchanges code with PKCE then discovers tools with bearer token', async ({ page, context }) => {
		const state = await installOAuthMocks(context);
		const dialog = await signInWithOAuth(page, context);

		const authorize = state.authorize;
		expect(authorize).not.toBeNull();
		expect(authorize!.get('response_type')).toBe('code');
		expect(authorize!.get('client_id')).toBe('client-e2e');
		expect(authorize!.get('code_challenge_method')).toBe('S256');
		expect(authorize!.get('code_challenge') ?? '').not.toBe('');
		expect(authorize!.get('state') ?? '').not.toBe('');
		expect(authorize!.get('redirect_uri')).toBe(`${APP_ORIGIN}/mcp-oauth-callback.html`);
		expect(authorize!.get('resource')).toBe(MCP_ENDPOINT);

		const exchanges = state.tokenRequests.filter((params) => params.get('grant_type') === 'authorization_code');
		expect(exchanges).toHaveLength(1);
		expect(exchanges[0].get('code')).toBe('code-123');
		expect(exchanges[0].get('client_id')).toBe('client-e2e');
		expect(exchanges[0].get('redirect_uri')).toMatch(/\/mcp-oauth-callback\.html$/);
		expect(state.tokenViolations).toEqual([]);
		expect(state.registerBody).toMatchObject({
			client_name: 'Dalangs QueryPlan',
			grant_types: ['authorization_code', 'refresh_token'],
			response_types: ['code'],
			token_endpoint_auth_method: 'none'
		});

		const initialize = state.mcpRequests.find((entry) => entry.method === 'initialize');
		const toolsList = state.mcpRequests.find((entry) => entry.method === 'tools/list');
		expect(initialize?.authorization).toBe('Bearer at-1');
		expect(toolsList?.authorization).toBe('Bearer at-1');
		expect(state.mcpRequests.some((entry) => entry.method === 'notifications/initialized')).toBe(true);

		await expect(dialog).toContainText('mock-mcp');
		await expect(dialog).toContainText(MCP_ENDPOINT);
		await expect(dialog).toContainText('2 tools');
		await expect(dialog.getByLabel('Tool').locator('option')).toHaveText([
			'introspect_catalog',
			'explain_plan'
		]);
		await expect(dialog.getByRole('button', { name: 'Call introspect_catalog' })).toBeVisible();

		const bodyText = await page.locator('body').innerText();
		expect(bodyText).not.toContain('at-1');
		expect(bodyText).not.toContain('rt-1');

		const bearerRequests = state.allRequests.filter((request) => request.authorization === 'Bearer at-1');
		expect(bearerRequests.length).toBeGreaterThanOrEqual(2);
		for (const request of bearerRequests) {
			expect(new URL(request.url).origin).toBe('https://mcp.test');
		}
		const routerRequests = state.allRequests.filter(
			(request) => new URL(request.url).origin === 'http://localhost:9090'
		);
		expect(routerRequests.every((request) => request.authorization !== 'Bearer at-1')).toBe(true);
	});

	test('refreshes once on 401 and retries the tool call with the new token', async ({ page, context }) => {
		const state = await installOAuthMocks(context, { rejectAt1: true, refreshAccessToken: 'at-2' });
		const dialog = await signInWithOAuth(page, context);

		await dialog.getByLabel('Tool').selectOption('introspect_catalog');
		await expect(dialog.getByLabel('Arguments (JSON)')).toHaveValue('{}');
		await dialog.getByRole('button', { name: 'Call introspect_catalog' }).click();
		const consent = page.getByRole('alertdialog');
		await expect(consent).toBeVisible();
		await expect(consent).toContainText('Call MCP tool "introspect_catalog"?');
		await consent.getByRole('button', { name: 'Allow once' }).click();

		await expect(dialog.getByText(/Last result: introspect_catalog · answered/)).toBeVisible();
		await expect(dialog.getByRole('status')).toContainText('MCP catalog adopted: 1 database(s), 1 table(s).');
		await expect(dialog.getByRole('status')).not.toContainText('Fail-closed');

		const refreshes = state.tokenRequests.filter((params) => params.get('grant_type') === 'refresh_token');
		expect(refreshes).toHaveLength(1);
		expect(refreshes[0].get('refresh_token')).toBe('rt-1');
		expect(refreshes[0].get('client_id')).toBe('client-e2e');
		expect(refreshes[0].get('resource')).toBe(MCP_ENDPOINT);
		expect(state.tokenViolations).toEqual([]);
		expect(state.mcpCalls.map((call) => call.authorization)).toEqual(['Bearer at-1', 'Bearer at-2']);
	});

	test('failed refresh fails closed and does not retry the tool call', async ({ page, context }) => {
		const state = await installOAuthMocks(context, { rejectAt1: true, refreshStatus: 400 });
		const dialog = await signInWithOAuth(page, context);

		await dialog.getByLabel('Tool').selectOption('introspect_catalog');
		await dialog.getByRole('button', { name: 'Call introspect_catalog' }).click();
		const consent = page.getByRole('alertdialog');
		await expect(consent).toBeVisible();
		await consent.getByRole('button', { name: 'Allow once' }).click();

		await expect(dialog.getByRole('status')).toContainText('Fail-closed');
		await expect(dialog.getByRole('status')).toContainText('MCP OAuth refresh failed; sign in again');
		await expect(dialog.getByText(/Last result: introspect_catalog · refused/)).toBeVisible();

		const refreshes = state.tokenRequests.filter((params) => params.get('grant_type') === 'refresh_token');
		expect(refreshes).toHaveLength(1);
		expect(state.mcpCalls).toHaveLength(1);
		expect(state.mcpCalls[0].authorization).toBe('Bearer at-1');
	});
});
