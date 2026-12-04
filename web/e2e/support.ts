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
	await expect(page.getByRole('button', { name: 'Compute Plan' })).toBeEnabled();
}

/** Runs the plan and waits for the run to finish (the Stop control disappears). */
export async function runPlan(page: Page) {
	await page.getByRole("button", { name: /Compute Plan/ }).click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Compute Plan' })).toBeEnabled();
}

/**
 * Opens the flat table list inside the catalog panel. The 3-level tree is the
 * primary view and the flat list starts collapsed, so a row assertion has to
 * expand it first.
 */
export async function expandTableList(catalog: ReturnType<typeof panel>) {
	const details = catalog.locator('details').filter({ hasText: 'Table list' });
	if (!(await details.evaluate((el) => (el as HTMLDetailsElement).open))) {
		await details.locator('summary').click();
	}
}

/** Switches the workspace tab without losing the in-memory session state. */
export async function openTab(page: Page, name: string) {
	await page.getByRole('tab', { name }).click();
}
