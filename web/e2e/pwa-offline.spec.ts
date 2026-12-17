import { expect, test, type Page } from '@playwright/test';
import { panel, ready, runPlan } from './support';

// The offline shell is only registered in the built stack (dev skips it), so
// these proofs run against the nginx image. They cover the three promises that
// are easy to break silently: the worker installs and is served uncached, the
// workbench still computes a plan with no network, and /healthz + SSE are never
// answered from the cache (a cached healthz would claim the router is up).

test.describe('pwa offline', () => {
	/** Waits for activation, reloads, then proves the page is controlled. */
	async function controlled(page: Page) {
		await page.waitForFunction(async () => {
			const registration = await navigator.serviceWorker.getRegistration();
			return registration?.active?.state === 'activated';
		});
		// A fresh profile has no controller on the very first load; only a
		// navigation after activation is guaranteed to go through the worker.
		// Firefox can land the first reload while activation is still settling,
		// so retry the reload instead of waiting on a document that will never
		// gain a controller.
		for (let attempt = 0; attempt < 3; attempt++) {
			await page.reload();
			if (await page.evaluate(() => Boolean(navigator.serviceWorker.controller))) return;
		}
		expect(await page.evaluate(() => navigator.serviceWorker.controller !== null)).toBe(true);
	}

	test('installs the worker and serves the manifest with the right headers', async ({ page }) => {
		await page.goto('/');
		await controlled(page);

		const manifest = await page.request.get('/manifest.webmanifest');
		expect(manifest.status()).toBe(200);
		expect(manifest.headers()['content-type']).toContain('manifest+json');
		// The manifest names the icons and the worker URL, so a stale copy pins
		// the installable identity; it must revalidate.
		expect(manifest.headers()['cache-control']).toContain('no-cache');

		const body = await manifest.json();
		expect(body.display).toBe('standalone');
		const sizes = (body.icons as { sizes: string }[]).map((icon) => icon.sizes);
		expect(sizes).toContain('192x192');
		expect(sizes).toContain('512x512');

		// The worker script is the update mechanism: caching it freezes the site.
		const worker = await page.request.get('/service-worker.js');
		expect(worker.status()).toBe(200);
		expect(worker.headers()['cache-control']).toContain('no-cache');
	});

	test('computes a plan with the network offline', async ({ page, context }) => {
		// Online first: install precaches the shell, and one real run caches the
		// worker's wasm_exec.js and dalangs_cost.wasm, which it only fetches when
		// a plan actually computes.
		await ready(page);
		await controlled(page);
		await page.getByRole('tab', { name: 'Query & Batch Workbench' }).click();
		await runPlan(page);

		await context.setOffline(true);
		try {
			await page.reload();
			// The shell came from the precached '/', not the network.
			await expect(page.getByText('network validated')).toBeVisible();

			// The reload starts on Overview, so reopen the workbench.
			await page.getByRole('tab', { name: 'Query & Batch Workbench' }).click();
			await expect(panel(page, 'Catalog')).toBeVisible();
			await expect(page.getByRole('button', { name: 'Compute Plan' })).toBeEnabled();

			await runPlan(page);

			await expect(page.getByRole('alert')).toHaveCount(0);
			await expect(panel(page, 'Plan cost')).toContainText(/SeqScan|IndexScan|HashJoin|NestedLoop/);
		} finally {
			// A failed assertion must not leave the next test offline.
			await context.setOffline(false);
		}
	});

	test('never answers /healthz or an SSE call from the cache', async ({ page, context }) => {
		await page.goto('/');
		await controlled(page);

		await context.setOffline(true);
		try {
			// A cached healthz would make the app claim the router is up offline.
			expect(await page.evaluate(() => fetch('/healthz').then(() => 'ok').catch(() => 'failed'))).toBe('failed');
			// SSE must stream from the proxy: no synthetic offline answer either.
			expect(
				await page.evaluate(() =>
					fetch('/api/chat', { method: 'POST' }).then(() => 'ok').catch(() => 'failed')
				)
			).toBe('failed');
		} finally {
			await context.setOffline(false);
		}
	});
});
