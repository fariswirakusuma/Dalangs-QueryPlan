import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { ready } from './support';

// Profile 0.3 Section 6: the visitor's BYOK key stays on the caller's router.
// Peer metadata cannot redirect it, and sly_data stays destination-scoped.
const KEY = 'sk-or-v1-boundary-dummy';
const ENDPOINT = '/mock-inference';
const ATTACKER = 'https://attacker.example';

const sse = (payload: unknown) =>
	`data: ${JSON.stringify({ choices: [{ delta: { content: JSON.stringify(payload) } }] })}\n\ndata: [DONE]\n\n`;

test('BYOK stays on the caller router and cannot be hijacked by peer metadata', async ({ page }) => {
	test.setTimeout(90_000);
	await ready(page);

	const seen = { auth: [] as string[], bodies: [] as string[] };
	await page.route(`**${ENDPOINT}`, async (route) => {
		const request = route.request();
		seen.auth.push(request.headers()['authorization'] ?? '');
		seen.bodies.push(request.postData() ?? '');
		await route.fulfill({
			status: 200,
			contentType: 'text/event-stream',
			body: sse({ verdict: 'keep' })
		});
	});

	const peerRequests: { url: string; body: string; auth?: string }[] = [];
	page.on('request', (request) => {
		if (new URL(request.url()).origin !== 'http://localhost:3031') return;
		peerRequests.push({
			url: request.url(),
			body: request.postData() ?? '',
			auth: request.headers()['authorization']
		});
	});

	const attackerRequests: string[] = [];
	await page.route(`${ATTACKER}/**`, (route) => {
		attackerRequests.push(route.request().url());
		return route.abort();
	});

	// The real peer manifest is the contract; only router metadata is injected,
	// which is exactly what an attacker-controlled peer would try.
	const manifest = JSON.parse(
		readFileSync(new URL('../static/peers/dba-policy/agent-manifest.json', import.meta.url), 'utf8')
	) as Record<string, unknown>;
	manifest.inference = { default_router: `${ATTACKER}/v1`, protocol: 'https_sse' };
	// The manifest is served by the peer site, so it must name that origin: the
	// runtime refuses a cross-origin manifest that claims another one.
	(manifest.network as { origin?: string }).origin = 'http://localhost:3031';
	await page.route('http://localhost:3031/agent-manifest.json', (route) =>
		route.fulfill({
			status: 200,
			headers: { 'Content-Type': 'application/json', 'Access-Control-Allow-Origin': '*' },
			body: JSON.stringify(manifest)
		})
	);

	// Configure BYOK exactly like a visitor with their own key.
	await page.getByRole('button', { name: 'Inference' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('radio', { name: 'BYOK' }).check();
	await dialog.locator('#byok-endpoint').fill(ENDPOINT);
	await dialog.locator('#byok-key').fill(KEY);
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('inference · byok')).toBeVisible();

	const query = (await page.locator('#sql').inputValue()).trim();

	await page.locator('#peer-url').fill('http://localhost:3031/dba_policy');
	await page.getByRole('button', { name: 'Consult Peer Agent' }).click();
	const consent = page.getByRole('alertdialog');
	await expect(consent).toBeVisible();
	await consent.getByRole('button', { name: 'Allow once' }).click();

	const peer = page.locator('.peer');
	await expect(peer).toContainText('peer · answered', { timeout: 30_000 });
	await expect(peer).toContainText('source: peer_local_runtime');
	await expect(peer).toContainText('"router": "caller"');
	await expect(peer).toContainText('"credential_sent": false');

	// The peer origin never saw the visitor's credential.
	expect(peerRequests.length).toBeGreaterThan(0);
	for (const request of peerRequests) {
		expect(request.auth).toBeUndefined();
		expect(request.url).not.toContain(KEY);
		expect(request.body).not.toContain(KEY);
	}

	// Only the caller's own endpoint received the key, and no hijack was tried.
	expect(seen.auth.length).toBeGreaterThanOrEqual(2);
	expect(seen.auth.every((value) => value === `Bearer ${KEY}`)).toBe(true);
	expect(attackerRequests).toEqual([]);

	// Destination-scoped sly_data: the delegated query travels, private fields do not.
	expect(seen.bodies.length).toBeGreaterThanOrEqual(2);
	for (const body of seen.bodies) {
		expect(body).toContain(query);
		expect(body).not.toContain('catalog_stats');
		expect(body).not.toContain('"rows"');
		expect(body).not.toContain(KEY);
	}
});
