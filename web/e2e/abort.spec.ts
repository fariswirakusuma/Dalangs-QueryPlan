import { expect, test } from '@playwright/test';
import { ready } from './support';

// Proves the inference path is cancellable: the proxy is pointed at a stub that
// streams one frame and then hangs, so the visitor can abort mid-stream. The
// runtime must report "cancelled" (not "failed") and must not retry.
test.skip(() => !process.env.DALANGS_E2E_ABORT, 'needs the slow stub router');

test('aborts an inference run mid-stream', async ({ page }) => {
	await ready(page);
	await expect(page.getByText('inference · router')).toBeVisible();

	await page.getByRole('button', { name: 'Run Agent Optimization' }).click();
	await expect(page.getByRole('button', { name: 'Stop' })).toBeVisible();

	await page.getByRole('button', { name: 'Stop' }).click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);

	const alert = page.getByRole('alert');
	await expect(alert).toBeVisible();
	await expect(alert).toContainText('Run cancelled');
});
