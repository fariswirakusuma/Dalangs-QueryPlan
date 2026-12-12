import { expect, test } from '@playwright/test';
import { mockAgentStream } from './inference-fixtures';
import { openTab, panel, ready } from './support';

// The BYOK path, proven without a provider key and without a network: the test
// intercepts the visitor's endpoint and answers with a deterministic SSE stream
// for all three agents. No secret, no rate limit, no real model.
//
// It also guards the two hang fixes: the baseline is published before the first
// model call, and every agent step completes even if one provider call fails.

const KEY = 'sk-or-v1-test-dummy';
const ENDPOINT = '/mock-inference';

test('runs all three agents against a mocked BYOK SSE stream', async ({ page }) => {
	await ready(page);

	const seen = { auth: [] as string[], bodies: [] as string[] };
	await mockAgentStream(page, `**${ENDPOINT}`, seen);

	// Configure BYOK through the dialog, exactly like a visitor with their own key.
	await page.getByRole('button', { name: 'Inference' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('radio', { name: 'BYOK' }).check();
	await dialog.locator('#byok-endpoint').fill(ENDPOINT);
	await dialog.locator('#byok-key').fill(KEY);
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('inference · byok')).toBeVisible();

	await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();

	const trace = panel(page, 'Agent loop');
	// The loop must finish with every agent, not stall at "2 of 3 started".
	await expect(trace).toContainText('3 invocations');
	await expect(trace).toContainText('LLM SSE');
	await expect(trace).not.toContainText('Deterministic Fallback');

	// The key goes in the Authorization header and nowhere else.
	expect(seen.auth.length).toBeGreaterThanOrEqual(3);
	expect(seen.auth.every((value) => value === `Bearer ${KEY}`)).toBe(true);
	expect(seen.bodies.join('\n')).not.toContain(KEY);

	// PLAN COST is numeric, not "—", because the Wasm baseline ran first.
	const plan = panel(page, 'Plan cost');
	await expect(plan).toContainText('% cheaper');
	await expect(plan).toContainText(/CREATE INDEX "?idx_orders_total_cents"?/);

	// The SSE frames were counted, so the telemetry proves the stream was read.
	await openTab(page, 'WASM & BATCH TELEMETRY');
	const row = panel(page, 'Wasm & Batch telemetry').getByRole('row', { name: /proxy_sse_chunks/ });
	await expect(row).not.toContainText('n/a');
	await expect(row).toContainText(/[1-9]/);
});
