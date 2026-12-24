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

test('workbench handoff audits active SQL and imports schema back', async ({ page }) => {
	await ready(page);
	await page.locator('#sql').fill('CREATE TABLE imported_demo (id int);');
	await page.getByRole('button', { name: 'Audit as migration' }).click();

	await expect(page.getByRole('tab', { name: 'Migration Safety' })).toHaveAttribute('aria-selected', 'true');
	await expect(page.getByRole('heading', { name: 'Migration safety audit' })).toBeVisible();
	await expect(page.locator('#migration-sql')).toHaveValue('CREATE TABLE imported_demo (id int)');
	await expect(page.getByText('REVIEW', { exact: true })).toBeVisible();

	const downloadPromise = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Export audit JSON' }).click();
	const download = await downloadPromise;
	expect(download.suggestedFilename()).toBe('migration-audit.json');

	await page.getByRole('button', { name: 'Import schema to Workbench (merge)' }).click();
	await expect(page.getByRole('tab', { name: 'Query & Batch Workbench' })).toHaveAttribute(
		'aria-selected',
		'true'
	);
	await expect(page.getByText(/imported_demo/).first()).toBeVisible();
});

test('applies additive ALTER TABLE columns when importing schema to Workbench', async ({ page }) => {
	await ready(page);
	await page.getByRole('tab', { name: 'Migration Safety' }).click();
	await page.locator('#migration-sql').fill(
		'CREATE TABLE altered_demo (id int);\nALTER TABLE altered_demo ADD COLUMN IF NOT EXISTS label text;'
	);
	await page.getByRole('button', { name: 'Audit migration' }).click();
	await expect(page.getByText('REVIEW', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Import schema to Workbench (merge)' }).click();
	await expect(page.getByText(/altered_demo/).first()).toBeVisible();
	await expect(page.getByText(/altered_demo[\s\S]*2 cols/).first()).toBeVisible();
});
