import { expect, test } from '@playwright/test';
import { ready } from './support';

// Profile 0.3 Section 6: a named peer is exact. A miss must stop at the
// manifest the visitor consented to, never fall back to another network.
test('fails closed when the named peer network is absent', async ({ page }) => {
	await ready(page);

	const peerRequests: string[] = [];
	page.on('request', (request) => {
		if (new URL(request.url()).origin === 'http://localhost:3031') peerRequests.push(request.url());
	});

	await page.locator('#peer-url').fill('http://localhost:3031/not_a_network');
	await page.getByRole('button', { name: 'Consult Peer Agent' }).click();

	const consent = page.getByRole('alertdialog');
	await expect(consent).toBeVisible();
	await consent.getByRole('button', { name: 'Allow once' }).click();

	const peer = page.locator('.peer');
	await expect(peer).toContainText('peer · refused');
	await expect(peer).toContainText('Network "not_a_network" not found in peer manifest');

	// Only the consented base manifest was fetched; no alternate path was probed.
	expect(peerRequests.map((url) => new URL(url).pathname)).toEqual(['/agent-manifest.json']);
	expect(peerRequests.join('\n')).not.toContain('/not_a_network/');

	// A refusal is visible and clean: the deterministic path still works.
	await expect(page.getByRole('button', { name: 'Compute Plan' })).toBeEnabled();
});
