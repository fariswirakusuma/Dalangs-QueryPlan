import type { Page, Route } from '@playwright/test';

// Deterministic agent answers shared by the BYOK and default-router proofs.
// No provider is contacted: every model turn is fulfilled from these values.

export const ORCHESTRATOR = {
	plan_summary: 'Wasm baseline scored; the filter is unindexed.',
	recommendations: ['Add an index on orders(total_cents)'],
	export_sql: 'CREATE INDEX idx_orders_total_cents ON orders (total_cents);',
	executive_diagnosis: 'Sequential scan on orders for an equality filter.',
	tradeoffs: ['Each index adds write overhead'],
	verification_steps: ['Run EXPLAIN (ANALYZE, BUFFERS) before and after'],
	steps: ['Read the Wasm plan', 'Delegated to plan_detector and index_projector']
};

export const DETECTOR = {
	bottleneck: 'missing_index',
	detail: 'orders is scanned sequentially for total_cents.',
	root_cause: 'No index covers the equality predicate.',
	join_and_filter_analysis: 'The join is fine; the filter drives the scan.',
	anti_patterns: ['sequential scan on a large table'],
	steps: ['Inspected the Wasm cost', 'Found no covering index']
};

export const PROJECTOR = {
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

export const TOOL_TURN = `data: ${JSON.stringify({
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

export interface SeenInference {
	auth: string[];
	bodies: string[];
}

/** Answers an OpenAI-compatible SSE endpoint by agent, never a real provider. */
export async function mockAgentStream(
	page: Page,
	endpointGlob: string,
	seen: SeenInference,
	hold?: (agent: 'orchestrator' | 'detector' | 'projector') => Promise<void>
): Promise<void> {
	await page.route(endpointGlob, async (route: Route) => {
		const request = route.request();
		seen.auth.push(request.headers()['authorization'] ?? '');
		const body = request.postData() ?? '{}';
		seen.bodies.push(body);

		const messages = (JSON.parse(body).messages ?? []) as { role: string; content?: string }[];
		const system = String(messages.find((m) => m.role === 'system')?.content ?? '');
		const hasToolResult = messages.some((m) => m.role === 'tool');

		let agent: 'orchestrator' | 'detector' | 'projector';
		let payload: string;
		if (system.includes('"bottleneck"')) {
			agent = 'detector';
			payload = frame(DETECTOR);
		} else if (system.includes('"recommended_indexes"')) {
			agent = 'projector';
			payload = frame(PROJECTOR);
		} else if (hasToolResult) {
			agent = 'orchestrator';
			payload = frame(ORCHESTRATOR);
		} else {
			agent = 'orchestrator';
			payload = TOOL_TURN;
		}

		// A test can hold one agent's turn open to observe a mid-run snapshot.
		await hold?.(agent);

		await route.fulfill({
			status: 200,
			contentType: 'text/event-stream',
			body: `${payload}\n\ndata: [DONE]\n\n`
		});
	});
}
