import { expect, test } from '@playwright/test';
import { mockAgentStream } from './inference-fixtures';
import { panel, ready } from './support';

// Profile 0.3 Section 6: the default router runs the same three-agent graph
// without a visitor credential. The proxy only reports "configured" when it
// holds a server key, so answer /healthz and every model turn locally.
test('runs the three-agent graph on the default router without a visitor key', async ({ page }) => {
	test.setTimeout(90_000);
	await page.route('**/healthz', (route) =>
		route.fulfill({
			status: 200,
			contentType: 'application/json',
			body: JSON.stringify({ status: 'ok', upstream: 'configured' })
		})
	);
	await ready(page);

	const seen = { auth: [] as string[], bodies: [] as string[] };
	await mockAgentStream(page, '**/api/chat', seen);

	await expect(page.getByText('inference · router')).toBeVisible();
	await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();

	const trace = panel(page, 'Agent loop');
	await expect(trace).toContainText('3 invocations');
	await expect(trace).toContainText('LLM SSE');
	await expect(trace).not.toContainText('Deterministic Fallback');

	// The default router owns the credential; the browser sends none.
	expect(seen.auth.length).toBeGreaterThanOrEqual(3);
	expect(seen.auth.every((value) => value === '')).toBe(true);
});
