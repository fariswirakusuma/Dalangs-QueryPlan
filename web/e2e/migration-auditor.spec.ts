import { expect, test } from '@playwright/test';
import { ready } from './support';

test('migration safety workspace explains a destructive migration', async ({ page }) => {
	await ready(page);
	await page.getByRole('tab', { name: 'Migration Safety' }).click();
	await expect(page.getByRole('heading', { name: 'Migration safety audit' })).toBeVisible();

	await page.locator('#migration-sql').fill(
		'ALTER TABLE orders ADD COLUMN archived_at timestamptz;\nDROP TABLE old_orders;'
	);
	await page.getByRole('button', { name: 'Audit migration' }).click();

	await expect(page.getByText('DESTRUCTIVE', { exact: true })).toBeVisible();
	await expect(page.getByText(/Nothing was executed/)).toBeVisible();
	await expect(page.getByText(/Destructive — do not run/)).toBeVisible();
});
