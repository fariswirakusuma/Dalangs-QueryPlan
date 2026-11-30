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
	await expect(page.getByRole('button', { name: 'Run plan' })).toBeEnabled();
}

/** Runs the plan and waits for the run to finish (Cancel disappears). */
export async function runPlan(page: Page) {
	await page.getByRole('button', { name: 'Run plan' }).click();
	await expect(page.getByRole('button', { name: 'Cancel' })).toHaveCount(0);
}
