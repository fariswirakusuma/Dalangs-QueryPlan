import { expect, test } from '@playwright/test';
import { ready } from './support';

// Profile 0.3 Section 6: peer loading needs explicit consent. Denying it is a
// fail-closed decision, not a retry: the peer origin is never contacted.
test('denied peer consent contacts no network', async ({ page }) => {
	await ready(page);

	const peerRequests: string[] = [];
	page.on('request', (request) => {
		if (new URL(request.url()).origin === 'http://localhost:3031') peerRequests.push(request.url());
	});

	await page.locator('#peer-url').fill('http://localhost:3031/dba_policy');
	await page.getByRole('button', { name: 'Consult Peer Agent' }).click();

	const consent = page.getByRole('alertdialog');
	await expect(consent).toBeVisible();
	await consent.getByRole('button', { name: 'Deny' }).click();

	const peer = page.locator('.peer');
	await expect(peer).toContainText('peer · refused');
	await expect(peer).toContainText('visitor declined');

	expect(peerRequests).toEqual([]);
	await expect(page.getByRole('button', { name: 'Compute Plan' })).toBeEnabled();
});
