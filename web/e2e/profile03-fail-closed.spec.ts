import { readFileSync } from 'node:fs';
import { expect, test, type Page, type Route } from '@playwright/test';
import { mockAgentStream } from './inference-fixtures';
import { ready } from './support';

// Profile 0.3 Section 6: an invalid network, a composition cycle, and an
// exhausted invocation budget must fail closed with a visible error before a
// plan is presented as a successful run. The denied-origin case is already
// proven in profile03-peer-*.spec.ts; these three lived only in Vitest.
//
// The published documents are same-origin fetches, so page.route can serve a
// mutated copy without a second server. Test C still needs a model turn, which
// the shared SSE stub answers deterministically.

const BASE = (process.env.DALANGS_E2E_BASE ?? 'http://localhost:3030').replace(/\/+$/, '');

// These proofs inject a mutated contract with page.route, and a service worker's
// own fetches bypass route interception. Blocking the worker keeps the published
// document the one the app reads; the PWA spec covers the worker separately.
test.use({ serviceWorkers: 'block' });

const read = (path: string) => JSON.parse(readFileSync(new URL(`../static/${path}`, import.meta.url), 'utf8'));

async function serve(page: Page, path: string, body: unknown): Promise<void> {
	await page.route(`${BASE}${path}`, (route: Route) =>
		route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
	);
}

/** The boot error panel: one visible alert, and the workbench never mounts. */
async function expectFailClosed(page: Page): Promise<void> {
	const alert = page.getByRole('alert');
	await expect(alert).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Fail-closed' })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Plan cost' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: /Compute Plan/ })).toHaveCount(0);
}

test('rejects a network whose front agent is not declared', async ({ page }) => {
	const definition = read('dalangs_network.json');
	definition.front_agent = 'ghost_orchestrator';
	await serve(page, '/dalangs_network.json', definition);

	await page.goto('/');
	await expectFailClosed(page);

	const alert = page.getByRole('alert');
	await expect(alert).toContainText('front_agent');
	await expect(alert).toContainText('ghost_orchestrator');
});

test('rejects a composition cycle', async ({ page }) => {
	const definition = read('dalangs_network.json');
	const detector = definition.tools.find((agent: { name: string }) => agent.name === 'plan_detector');
	// query_orchestrator already lists plan_detector; close the loop back to it.
	detector.allow_delegation = ['query_orchestrator'];
	await serve(page, '/dalangs_network.json', definition);

	await page.goto('/');
	await expectFailClosed(page);

	await expect(page.getByRole('alert')).toContainText(
		'delegation cycle: query_orchestrator -> plan_detector -> query_orchestrator'
	);
});

test('fails closed when the invocation budget is exhausted', async ({ page }) => {
	// One invocation is not enough for the front agent plus its two specialists.
	const doc = read('agent-manifest.json');
	doc.execution.limits.max_agent_invocations = 1;
	await serve(page, '/agent-manifest.json', doc);
	const definition = read('dalangs_network.json');
	definition.limits.max_agent_invocations = 1;
	await serve(page, '/dalangs_network.json', definition);
	// The contract gate requires the manifest and network limits to agree before
	// the run starts, so this reaches the runtime instead of boot rejection.
	await page.route('**/healthz', (route) =>
		route.fulfill({
			status: 200,
			contentType: 'application/json',
			body: JSON.stringify({ status: 'ok', upstream: 'configured' })
		})
	);

	await ready(page);
	await expect(page.getByText('inference · router')).toBeVisible();
	await mockAgentStream(page, '**/api/chat', { auth: [], bodies: [] });

	await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();

	const alert = page.getByRole('alert');
	await expect(alert).toContainText('Run failed');
	await expect(alert).toContainText('max_agent_invocations (1) reached');
	// The run ended failed, not successfully: no Stop control is left behind.
	await expect(page.getByRole('button', { name: 'Stop Run' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Run Agentic Reasoning' })).toBeEnabled();
	const orchestration = page
		.getByRole('list', { name: 'Profile 0.3 run lifecycle' })
		.getByRole('listitem')
		.filter({ hasText: 'orchestration' });
	await expect(orchestration).toHaveAttribute('data-status', 'failed');
});
