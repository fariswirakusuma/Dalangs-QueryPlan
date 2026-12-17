import { expect, test, type Page } from '@playwright/test';
import { mockAgentStream } from './inference-fixtures';
import { openTab, panel, ready } from './support';

// The telemetry panel used to keep the previous run's numbers until the run
// ended, so a live run looked stale. These two proofs read the panel mid-run:
// one at a stage boundary, one after the provider refused the request.

const healthz = (page: Page) =>
	page.route('**/healthz', (route) =>
		route.fulfill({
			status: 200,
			contentType: 'application/json',
			body: '{"status":"ok","upstream":"configured"}'
		})
	);

/** Clicks the run control and waits for the run to finish (the Stop control goes). */
async function runAgentic(page: Page) {
	const run = page.getByRole('button', { name: 'Run Agentic Reasoning' });
	await expect(run).toBeEnabled();
	await run.click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);
	await expect(run).toBeEnabled();
}

/** The value cell of one metric row in the telemetry table. */
const value = (page: Page, metric: string) =>
	panel(page, 'Wasm & Batch telemetry').getByRole('row', { name: new RegExp(metric) }).locator('td').last();

/** That cell as a number; the panel formats integers with en-US separators. */
const number = async (page: Page, metric: string) =>
	Number(((await value(page, metric).textContent()) ?? '').replace(/,/g, ''));

test.describe('live telemetry', () => {
	test('resets the previous run and updates at each stage boundary', async ({ page }) => {
		await healthz(page);
		const seen = { auth: [] as string[], bodies: [] as string[] };
		let holdDetector = false;
		await mockAgentStream(page, '**/api/chat', seen, async (agent) => {
			if (agent === 'detector' && holdDetector) await new Promise((resolve) => setTimeout(resolve, 5000));
		});
		await ready(page);

		// A complete run fills both rows.
		await runAgentic(page);
		await openTab(page, 'WASM & BATCH TELEMETRY');
		await expect(value(page, 'llm_inference_ms')).not.toHaveText('n/a');
		await expect(value(page, 'agent_loop_total_ms')).not.toHaveText('n/a');

		// The detector turn is held open, so the panel can be read mid-run.
		holdDetector = true;
		await openTab(page, 'Query & Batch Workbench');
		await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();
		await openTab(page, 'WASM & BATCH TELEMETRY');

		// Start-of-run reset: this is not the previous run's total.
		await expect(value(page, 'agent_loop_total_ms')).toHaveText('n/a');
		// The orchestrator finished before the detector was called, so a stage
		// boundary published its LLM time while the run is still open.
		await expect(value(page, 'llm_inference_ms')).not.toHaveText('n/a');
		await expect(value(page, 'agent_loop_total_ms')).toHaveText('n/a');

		// End of the same run publishes the whole-loop total.
		await openTab(page, 'Query & Batch Workbench');
		await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Run Agentic Reasoning' })).toBeEnabled();
		await openTab(page, 'WASM & BATCH TELEMETRY');
		await expect(value(page, 'agent_loop_total_ms')).not.toHaveText('n/a');
	});

	test('a 401 fallback does not leave stale network metrics', async ({ page }) => {
		await healthz(page);
		const seen = { auth: [] as string[], bodies: [] as string[] };
		// Holding the orchestrator's model turns makes the successful run's LLM
		// time unmistakable, so the fallback run cannot reuse it by accident.
		await mockAgentStream(page, '**/api/chat', seen, async (agent) => {
			if (agent === 'orchestrator') await new Promise((resolve) => setTimeout(resolve, 2000));
		});
		await ready(page);

		// First run succeeds, so the panel holds real LLM numbers.
		await runAgentic(page);
		await openTab(page, 'WASM & BATCH TELEMETRY');
		expect(await number(page, 'llm_inference_ms')).toBeGreaterThan(1500);
		await expect(value(page, 'proxy_sse_chunks')).not.toHaveText('0');

		// The same endpoint now refuses the credential: one handler per glob.
		await page.unroute('**/api/chat');
		await page.route('**/api/chat', (route) =>
			route.fulfill({
				status: 401,
				contentType: 'application/json',
				body: '{"error":{"message":"Missing Authentication header","code":401}}'
			})
		);

		await openTab(page, 'Query & Batch Workbench');
		await runAgentic(page);

		const banner = page.getByText(/Deterministic Fallback \(LLM error:/);
		await expect(banner).toBeVisible();
		await expect(banner).toContainText('HTTP 401');

		await openTab(page, 'WASM & BATCH TELEMETRY');
		await expect(value(page, 'wasm_exec_duration_ms')).not.toHaveText('n/a');
		await expect(value(page, 'agent_loop_total_ms')).not.toHaveText('n/a');
		await expect(value(page, 'proxy_sse_chunks')).toHaveText('0');
		// A failed turn records its own short wait (orchestrator #recordLlmFailure),
		// so the previous run's multi-second number must not have survived.
		expect(await number(page, 'llm_inference_ms')).toBeLessThan(1000);
	});
});
