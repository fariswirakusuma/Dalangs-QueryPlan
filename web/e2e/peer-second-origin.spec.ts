import { expect, test } from '@playwright/test';
import { ready, runPlan } from './support';

// The peer bundle in web/static/peers/dba-policy is served on a second origin
// (localhost:3031) by scripts/peer_site.cjs with CORS. This proves the Profile
// 0.3 flow: consent, manifest + definition fetch, local graph run, and no BYOK
// credential leaving the caller.
test('loads a peer from a second origin, runs its graph, and never sends the key', async ({ page }) => {
	test.setTimeout(90_000);
	await ready(page);
	await runPlan(page);

	// Keep the peer's model turns fast and deterministic; the app may have a
	// default router configured, but the graph execution is what is under test.
	await page.route('**/api/chat', (route) =>
		route.fulfill({
			status: 200,
			headers: { 'Content-Type': 'text/event-stream' },
			body: 'data: {"choices":[{"delta":{"content":"{\\"ok\\":true}"}}]}\n\ndata: [DONE]\n\n'
		})
	);

	// Profile 0.3 form: the final path component is the network name and the
	// runtime derives http://localhost:3031/agent-manifest.json from the base.
	await page.locator('#peer-url').fill('http://localhost:3031/dba_policy');
	await page.getByRole('button', { name: 'Consult Peer Agent' }).click();

	const consent = page.getByRole('alertdialog');
	await expect(consent).toBeVisible();
	await expect(consent).toContainText('localhost:3031');
	await consent.getByRole('button', { name: 'Allow once' }).click();

	const peer = page.locator('.peer');
	await expect(peer).toContainText('peer · answered', { timeout: 30_000 });
	await expect(peer).toContainText('peer_local_runtime');
	await expect(peer).toContainText('BYOK key not sent');
	await expect(peer).toContainText('No BYOK credential was sent');
	const body = peer.locator('pre');
	await expect(body).toContainText('dba_policy_peer');
	await expect(body).toContainText('index_auditor');
	await expect(body).toContainText('"credential_sent": false');
});
