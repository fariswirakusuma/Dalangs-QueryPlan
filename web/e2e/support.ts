import { expect, type Page } from '@playwright/test';

/**
 * Matches a panel by its heading, not by any text: "Run a query…" in the plan
 * panel would otherwise collide with the Query panel.
 */
export const panel = (page: Page, heading: string) =>
	page.locator('section.panel').filter({ has: page.getByRole('heading', { name: heading, exact: true }) });

/** Waits until the app has loaded the network and the worker is usable. */
export async function ready(page: Page) {
	await page.goto('/');
	await expect(page.getByText('network validated')).toBeVisible();
	// The app opens on Overview; every spec below drives the workbench.
	await page.getByRole('tab', { name: 'Query & Batch Workbench' }).click();
	await expect(page.getByRole('button', { name: 'Compute Plan' })).toBeEnabled();
}

/** Runs the plan and waits for the run to finish (the Stop control disappears). */
export async function runPlan(page: Page) {
	const compute = page.getByRole('button', { name: /Compute Plan/ });
	// A preset change can disable Compute Plan while the dialect re-detects.
	await expect(compute).toBeEnabled();
	await compute.click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);
	await expect(compute).toBeEnabled();
}

/** Switches the workspace tab without losing the in-memory session state. */
export async function openTab(page: Page, name: string) {
	await page.getByRole('tab', { name }).click();
}
