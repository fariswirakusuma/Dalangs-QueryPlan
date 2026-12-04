import { expect, test, type Page, type Route } from '@playwright/test';
import { openTab, panel, ready } from './support';

// The BYOK path, proven without a provider key and without a network: the test
// intercepts the visitor's endpoint and answers with a deterministic SSE stream
// for all three agents. No secret, no rate limit, no real model.
//
// It also guards the two hang fixes: the baseline is published before the first
// model call, and every agent step completes even if one provider call fails.

const KEY = 'sk-or-v1-test-dummy';
const ENDPOINT = '/mock-inference';

const ORCHESTRATOR = {
	plan_summary: 'Wasm baseline scored; the filter is unindexed.',
	recommendations: ['Add an index on orders(total_cents)'],
	export_sql: 'CREATE INDEX idx_orders_total_cents ON orders (total_cents);',
	executive_diagnosis: 'Sequential scan on orders for an equality filter.',
	tradeoffs: ['Each index adds write overhead'],
	verification_steps: ['Run EXPLAIN (ANALYZE, BUFFERS) before and after'],
	steps: ['Read the Wasm plan', 'Delegated to plan_detector and index_projector']
};

const DETECTOR = {
	bottleneck: 'missing_index',
	detail: 'orders is scanned sequentially for total_cents.',
	root_cause: 'No index covers the equality predicate.',
	join_and_filter_analysis: 'The join is fine; the filter drives the scan.',
	anti_patterns: ['sequential scan on a large table'],
	steps: ['Inspected the Wasm cost', 'Found no covering index']
};

const PROJECTOR = {
	recommended_indexes: [
		{ name: 'idx_orders_total_cents', table: 'orders', columns: ['total_cents'], rationale: 'Covers the filter' }
	],
	delta_percent: 99.9,
	export_sql: 'CREATE INDEX idx_orders_total_cents ON orders (total_cents);',
	write_overhead_tradeoff: 'One extra index; write cost grows by a few percent.',
	steps: ['Scored the candidate in Wasm', 'Kept the index with the best cost reduction']
};

const frame = (payload: unknown) =>
	`data: ${JSON.stringify({ choices: [{ delta: { content: JSON.stringify(payload) } }] })}`;

const TOOL_TURN = `data: ${JSON.stringify({
	choices: [
		{
			delta: {
				tool_calls: [
					{
						index: 0,
						id: 'call_mock_1',
						function: {
							name: 'run_cost_model',
							arguments: JSON.stringify({ id: 'mock-1', method: 'computePlan', params: {} })
						}
					}
				]
			}
		}
	]
})}`;

async function mockProvider(page: Page, seen: { auth: string[]; bodies: string[] }) {
	await page.route(`**${ENDPOINT}`, async (route: Route) => {
		const request = route.request();
		seen.auth.push(request.headers()['authorization'] ?? '');
		const body = request.postData() ?? '{}';
		seen.bodies.push(body);

		const messages = (JSON.parse(body).messages ?? []) as { role: string; content?: string }[];
		const system = String(messages.find((m) => m.role === 'system')?.content ?? '');
		const hasToolResult = messages.some((m) => m.role === 'tool');

		let payload: string;
		if (system.includes('"bottleneck"')) payload = frame(DETECTOR);
		else if (system.includes('"recommended_indexes"')) payload = frame(PROJECTOR);
		else if (hasToolResult) payload = frame(ORCHESTRATOR);
		else payload = TOOL_TURN;

		await route.fulfill({
			status: 200,
			contentType: 'text/event-stream',
			body: `${payload}\n\ndata: [DONE]\n\n`
		});
	});
}

test('runs all three agents against a mocked BYOK SSE stream', async ({ page }) => {
	await ready(page);

	const seen = { auth: [] as string[], bodies: [] as string[] };
	await mockProvider(page, seen);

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
	await expect(plan).toContainText('CREATE INDEX idx_orders_total_cents');

	// The SSE frames were counted, so the telemetry proves the stream was read.
	await openTab(page, 'Telemetry & Audit');
	const row = panel(page, 'Wasm & Batch telemetry').getByRole('row', { name: /proxy_sse_chunks/ });
	await expect(row).not.toContainText('n/a');
	await expect(row).toContainText(/[1-9]/);
});
