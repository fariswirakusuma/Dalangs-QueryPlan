import { afterEach, describe, expect, it, vi } from 'vitest';
import { AgentRuntime, RUNTIME_METRICS, type ActionClient } from './orchestrator';
import { validatePeerUrl } from './peerUrl';
import { ConsentGate } from './consentGuard';
import type { MetricValue, MetricsSink } from '#lib/types/telemetry';
import type { NetworkDefinition } from '#lib/types/agent';
import type { InferenceConfig } from './inference';
import type { PlanResult } from '#lib/types/plan';
import networkJson from '../../../static/dalangs_network.json';
import telemetryJson from '../../../static/telemetry.json';

const plan: PlanResult = {
	before: {
		root: { op: 'SeqScan', relation: 'orders', rows: 5_000_000, pages: 100_000, cost: 150_000 },
		total: 150_000
	},
	after: {
		root: { op: 'IndexScan', relation: 'orders', index: 'idx_orders_customer', rows: 12, pages: 20, cost: 120 },
		total: 120
	},
	deltaPercent: 99.92,
	recommended: [{ name: 'idx_orders_customer_id', table: 'orders', columns: ['customer_id'] }],
	exportSql: 'CREATE INDEX idx_orders_customer_id ON orders (customer_id);\n',
	spec: { table: 'orders', filterColumn: 'customer_id', selectivity: 0.000004 }
};

class RecordingSink implements MetricsSink {
	values = new Map<string, MetricValue>();
	record(name: string, value: MetricValue): void {
		this.values.set(name, value);
	}
}

function publishedNetwork(): NetworkDefinition {
	return structuredClone(networkJson) as unknown as NetworkDefinition;
}

function harness(
	overrides: {
		actions?: ActionClient;
		network?: NetworkDefinition;
		peerTimeoutMs?: number;
		inference?: InferenceConfig | null;
		agentInference?: Record<string, InferenceConfig>;
	} = {}
) {
	const metrics = new RecordingSink();
	const consent = new ConsentGate(metrics);
	const call = vi.fn(async () => ({
		result: plan,
		meta: {
			wasm_exec_duration_ms: 12.5,
			wasm_linear_memory_pages: 35,
			wasm_heap_alloc_bytes: 1024,
			wasm_gc_pause_ms: 0
		},
		roundTripMs: 15,
		bridgeOverheadMs: 2.5
	}));
	// The real client is generic over the result type; the fake returns one plan.
	const actions: ActionClient = overrides.actions ?? { call: call as unknown as ActionClient['call'] };
	const runtime = new AgentRuntime({
		network: overrides.network ?? publishedNetwork(),
		actions,
		metrics,
		consent,
		peerTimeoutMs: overrides.peerTimeoutMs ?? 20,
		peerFallback: '/peers/dba-policy/agent-manifest.json',
		inference: overrides.inference ?? null,
		agentInference: overrides.agentInference
	});
	return { runtime, metrics, consent, actions, call };
}

const input = { query: 'SELECT * FROM orders WHERE customer_id = 42', catalog: { tables: [] }, preset: 'ecommerce' };

afterEach(() => {
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

describe('pre-execution validation', () => {
	it('rejects a malformed network before any call', () => {
		const network = publishedNetwork();
		network.front_agent = 'ghost';
		expect(() => harness({ network })).toThrow(/network rejected before execution/);
	});

	it('rejects an input that fails the front agent schema without calling the worker', () => {
		const { runtime, call } = harness();
		// @ts-expect-error deliberately omitting the required query
		return runtime.run({ catalog: { tables: [] } }).then(
			() => expect.fail('should reject'),
			(error: Error) => {
				expect(error.message).toContain('input rejected before execution');
				expect(call).not.toHaveBeenCalled();
			}
		);
	});
});

describe('deterministic agent loop', () => {
	it('runs the three agents, validates every output, and reports bounded depth', async () => {
		const { runtime, metrics } = harness();
		const result = await runtime.run(input);

		expect(result.mode).toBe('deterministic');
		expect(result.trace.map((step) => step.agent)).toEqual([
			'plan_detector',
			'index_projector',
			'query_orchestrator'
		]);
		expect(result.trace.map((step) => step.depth)).toEqual([1, 1, 0]);
		expect(result.metrics.invocations).toBe(3);
		expect(result.metrics.toolCalls).toBe(1);
		expect(result.metrics.depth).toBe(1);

		expect(result.bottleneck.bottleneck).toBe('missing_index');
		expect(result.projection.delta_percent).toBe(99.92);
		expect(result.summary.export_sql).toContain('CREATE INDEX');
		expect(result.summary.recommendations.length).toBeGreaterThan(0);

		expect(metrics.values.get('operation_outcome_status')).toBe('success');
		expect(metrics.values.get('total_agent_invocations')).toBe(3);
		expect(metrics.values.get('delegation_depth')).toBe(1);
		expect(metrics.values.get('tool_call_count')).toBe(1);
		expect(metrics.values.get('wasm_exec_duration_ms')).toBe(12.5);
		expect(metrics.values.get('js_wasm_bridge_overhead_ms')).toBe(2.5);
	});

	it('stops when the visitor cancels', async () => {
		const actions: ActionClient = {
			call: (_method, _params, signal) =>
				new Promise((_resolve, reject) => {
					signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
				})
		};
		const { runtime, metrics } = harness({ actions });
		const run = runtime.run(input);
		expect(runtime.running).toBe(true);
		runtime.cancel();

		await expect(run).rejects.toThrow(/aborted/);
		expect(runtime.running).toBe(false);
		expect(metrics.values.get('operation_outcome_status')).toBe('cancelled');
	});
});

describe('per-agent endpoint slots', () => {
	it("uses the agent's own endpoint instead of the default slot", async () => {
		const urls: string[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (input: RequestInfo | URL) => {
				urls.push(String(input));
				return new Response('data: [DONE]\n\n', {
					status: 200,
					headers: { 'Content-Type': 'text/event-stream' }
				});
			})
		);

		const { runtime } = harness({
			inference: { mode: 'router', endpoint: '/default' },
			agentInference: { query_orchestrator: { mode: 'router', endpoint: '/slot-orchestrator' } }
		});

		// The stub never returns JSON, so the loop runs out of turns — every call
		// it made must have gone to the orchestrator's own slot.
		await expect(runtime.run(input)).rejects.toThrow(/max_turns/);
		expect(urls.length).toBeGreaterThan(0);
		expect(urls.every((url) => url === '/slot-orchestrator')).toBe(true);
	});

	it('falls back to the default slot for an agent without one', async () => {
		const urls: string[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (input: RequestInfo | URL) => {
				urls.push(String(input));
				return new Response('data: [DONE]\n\n', {
					status: 200,
					headers: { 'Content-Type': 'text/event-stream' }
				});
			})
		);

		const { runtime } = harness({
			inference: { mode: 'router', endpoint: '/default' },
			agentInference: { plan_detector: { mode: 'router', endpoint: '/slot-detector' } }
		});

		await expect(runtime.run(input)).rejects.toThrow(/max_turns/);
		expect(urls.every((url) => url === '/default')).toBe(true);
	});
});

describe('peer boundary', () => {
	it('does not contact the peer when consent is denied', async () => {
		const fetchSpy = vi.fn();
		vi.stubGlobal('fetch', fetchSpy);
		const { runtime, consent, metrics } = harness();

		const pending = runtime.callPeer({ query: 'SELECT 1', planSummary: 'SeqScan' });
		consent.decide('denied');
		const result = await pending;

		expect(result.outcome).toBe('refused');
		expect(fetchSpy).not.toHaveBeenCalled();
		expect(metrics.values.get('consent_decision')).toBe('denied');
	});

	it('falls back to the same-origin demo peer only when the host never opened', async () => {
		const fetchSpy = vi.fn(async (url: string | URL | Request) => {
			if (String(url).startsWith('https://')) throw new TypeError('fetch failed');
			return new Response(
				JSON.stringify({ network: { id: 'dalangs.dba-policy.demo' }, sly_data: { accepts: ['query_text'] } }),
				{ status: 200, headers: { 'Content-Type': 'application/json' } }
			);
		});
		vi.stubGlobal('fetch', fetchSpy);
		const { runtime, consent, metrics } = harness();

		const pending = runtime.callPeer({ query: 'SELECT 1', planSummary: 'SeqScan' });
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('answered');
		expect(result.source).toBe('demo_fallback');
		expect(metrics.values.get('sly_data_filtered_fields_count')).toBe(0);
		expect(fetchSpy).toHaveBeenCalledTimes(2);
	});

	it('reports unknown_outcome and never retries a dispatched call that times out', async () => {
		const fetchSpy = vi.fn(
			(_url: string | URL | Request, init?: RequestInit) =>
				new Promise<Response>((_resolve, reject) => {
					init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
				})
		);
		vi.stubGlobal('fetch', fetchSpy);
		const { runtime, consent, metrics } = harness({ peerTimeoutMs: 5 });

		const pending = runtime.callPeer({ query: 'SELECT 1', planSummary: 'SeqScan' });
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('unknown_outcome');
		expect(fetchSpy).toHaveBeenCalledTimes(1);
		expect(metrics.values.get('operation_outcome_status')).toBe('unknown_outcome');
	});

	it('rejects insecure non-HTTPS remote peer URLs before consent', async () => {
		expect(() => validatePeerUrl('http://peer.example/agents/net')).toThrow(/must use HTTPS/);
		expect(() => validatePeerUrl('https://user:pass@peer.example/agent-manifest.json')).toThrow(/credentials/);
		expect(validatePeerUrl('https://peer.example/agents/sql_advisor')).toBe(
			'https://peer.example/agents/sql_advisor/agent-manifest.json'
		);

		const fetchSpy = vi.fn();
		vi.stubGlobal('fetch', fetchSpy);
		const { runtime } = harness();
		await expect(
			runtime.callPeer({
				query: 'SELECT 1',
				planSummary: 'SeqScan',
				peerUrl: 'http://peer.example/agents/sql_advisor'
			})
		).rejects.toThrow(/must use HTTPS/);
		expect(fetchSpy).not.toHaveBeenCalled();
	});

	it('loads a custom peer via GET without credentials, filters catalog_stats, and runs locally using caller BYOK', async () => {
		const calls: { url: string; method: string; headers?: HeadersInit; body?: string; credentials?: RequestCredentials }[] = [];
		const fetchSpy = vi.fn(async (url: string | URL | Request, init?: RequestInit) => {
			const urlStr = String(url);
			calls.push({
				url: urlStr,
				method: init?.method ?? 'GET',
				headers: init?.headers,
				body: typeof init?.body === 'string' ? init.body : undefined,
				credentials: init?.credentials
			});
			if (urlStr === 'https://peer.example/agents/sql_advisor/agent-manifest.json') {
				return new Response(
					JSON.stringify({
						manifest_version: '1.0',
						network: {
							id: 'peer.sql_advisor',
							front_agent: 'advisor_front',
							network_definition: '/agents/sql_advisor/network.json'
						}
					}),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			if (urlStr === 'https://peer.example/agents/sql_advisor/network.json') {
				return new Response(
					JSON.stringify({
						metadata: { description: 'Neuro SAN peer network' },
						tools: [
							{
								name: 'advisor_front',
								function: { description: 'Front SQL reviewer' },
								instructions: 'Review query_text and plan_summary read-only.',
								tools: []
							}
						]
					}),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			// Caller BYOK inference endpoint
			return new Response(
				'data: {"choices":[{"delta":{"content":"{\\"verdict\\":\\"add_index\\"}"}}]}\n\ndata: [DONE]\n\n',
				{ status: 200, headers: { 'Content-Type': 'text/event-stream' } }
			);
		});
		vi.stubGlobal('fetch', fetchSpy);

		const { runtime, consent, metrics } = harness({
			inference: {
				mode: 'byok',
				endpoint: 'https://api.openai.com/v1/chat/completions',
				model: 'gpt-4o-mini',
				key: 'sk-visitor-secret-123'
			}
		});

		const pending = runtime.callPeer({
			query: 'SELECT * FROM orders',
			planSummary: 'SeqScan on orders',
			peerUrl: 'https://peer.example/agents/sql_advisor',
			catalogStats: { secretRows: 5_000_000 }
		});
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('answered');
		expect(result.source).toBe('peer_local_runtime');
		expect(metrics.values.get('sly_data_filtered_fields_count')).toBe(1);
		expect(calls).toHaveLength(3);
		// Peer fetches never carry credentials or BYOK keys
		expect(calls[0].method).toBe('GET');
		expect(calls[0].credentials).toBe('omit');
		expect(JSON.stringify(calls[0].headers)).not.toContain('sk-visitor-secret-123');
		expect(calls[1].method).toBe('GET');
		expect(calls[1].credentials).toBe('omit');
		// BYOK inference call carries caller's key ONLY to caller's inference endpoint and omits local_only catalog_stats
		expect(calls[2].url).toBe('https://api.openai.com/v1/chat/completions');
		expect(calls[2].body).not.toContain('secretRows');
		expect(calls[2].body).toContain('SeqScan on orders');
	});

	it('fails closed when a cross-origin peer network contains a delegation cycle', async () => {
		const fetchSpy = vi.fn(async (url: string | URL | Request) => {
			const urlStr = String(url);
			if (urlStr.endsWith('agent-manifest.json')) {
				return new Response(
					JSON.stringify({
						network: {
							id: 'peer.cyclic',
							front_agent: 'a',
							network_definition: '/network.json'
						}
					}),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			return new Response(
				JSON.stringify({
					tools: [
						{ name: 'a', instructions: 'A', tools: ['b'] },
						{ name: 'b', instructions: 'B', tools: ['a'] }
					]
				}),
				{ status: 200, headers: { 'Content-Type': 'application/json' } }
			);
		});
		vi.stubGlobal('fetch', fetchSpy);
		const { runtime, consent, metrics } = harness();

		const pending = runtime.callPeer({
			query: 'SELECT 1',
			planSummary: 'SeqScan',
			peerUrl: 'https://peer.example/agent-manifest.json'
		});
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('refused');
		expect(result.source).toBe('peer_validation');
		expect(result.detail).toContain('delegation cycle');
		expect(metrics.values.get('operation_outcome_status')).toBe('failed');
	});
});

describe('metric names', () => {
	it('every emitted metric is declared in web/static/telemetry.json', () => {
		const declared = new Set(telemetryJson.metrics.map((metric) => metric.name));
		expect(RUNTIME_METRICS.filter((name) => !declared.has(name))).toEqual([]);
	});
});
