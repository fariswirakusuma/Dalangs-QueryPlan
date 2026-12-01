import { expect, test } from '@playwright/test';
import { panel, ready } from './support';

// Proves the inference path is real, not a dialog: the proxy is pointed at
// scripts/mock_sse.cjs running in orchestrator mode, so the model's turn asks
// for run_cost_model, the browser executes it in the worker, and the second turn
// returns the JSON the orchestrator schema requires.
//
// Requires the stub stack, so it is skipped unless scripts/e2e-inference.sh sets
// the flag; CI runs that script in the containers job.
test.skip(() => !process.env.DALANGS_E2E_INFERENCE, 'needs the stub router stack');

test('completes an inference-mode run through the router', async ({ page }) => {
	await ready(page);

	// The proxy reports upstream=configured, so the badge must say so instead of
	// silently running deterministically.
	await expect(page.getByText('inference · router')).toBeVisible();

	await page.getByRole('button', { name: 'Run Agentic Optimizer' }).click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Run Agentic Optimizer' })).toBeEnabled();

	const plan = panel(page, 'Plan cost');
	await expect(plan).toContainText('IndexScan');
	await expect(plan).toContainText('cheaper');
	// The numbers come from the tool result, not from the model's prose.
	await expect(plan).toContainText('filterColumn');

	const trace = panel(page, 'Agent loop');
	await expect(trace).toContainText('query_orchestrator');
	await expect(trace).toContainText('LLM Reasoned');
	await expect(trace).toContainText('stub router');

	// A model output that failed its schema would surface here.
	await expect(page.getByRole('alert')).toHaveCount(0);
});
