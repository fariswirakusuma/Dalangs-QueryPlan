import { afterEach, describe, expect, it, vi } from 'vitest';
import {
	AgentRuntime,
	activeCycle,
	parseToolArguments,
	RUNTIME_METRICS,
	type ActionClient,
	type AgentProgress,
	type McpAgentTool
} from './orchestrator';
import type { McpCallResult } from '#lib/mcp/client';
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

/** The published manifest advertises no peer; these tests need one. */
function networkWithPeer(): NetworkDefinition {
	const network = publishedNetwork();
	network.peers = [
		{
			id: 'dba-policy',
			agent: 'dba_policy_peer',
			manifest: 'https://peer.example/dba_policy',
			consent_required: true,
			sly_data_in: ['query_text', 'plan_summary'],
			sly_data_out: []
		}
	];
	return network;
}

function harness(
	overrides: {
		actions?: ActionClient;
		network?: NetworkDefinition;
		peerTimeoutMs?: number;
		maxRunMs?: number;
		inference?: InferenceConfig | null;
		agentInference?: Record<string, InferenceConfig>;
		mcpTools?: McpAgentTool[];
		callMcp?: (server: string, tool: string, args: unknown) => Promise<McpCallResult>;
		onProgress?: (event: AgentProgress) => void;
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
		network: overrides.network ?? networkWithPeer(),
		actions,
		metrics,
		consent,
		peerTimeoutMs: overrides.peerTimeoutMs ?? 20,
		maxRunMs: overrides.maxRunMs,
		peerFallback: '/peers/dba-policy/agent-manifest.json',
		inference: overrides.inference ?? null,
		agentInference: overrides.agentInference,
		mcpTools: overrides.mcpTools,
		callMcp: overrides.callMcp,
		onProgress: overrides.onProgress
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

	it('stops a run that exceeds max_run_ms', async () => {
		const actions = {
			call: vi.fn(
				(_method: string, _params: unknown, signal?: AbortSignal) =>
					new Promise((_resolve, reject) => {
						signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
					})
			)
		} as unknown as ActionClient;
		const { runtime } = harness({ actions, maxRunMs: 10 });
		await expect(runtime.run(input)).rejects.toThrow(/max_run_ms/);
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

	it('keeps the run lock while a cancelled run is still unwinding', async () => {
		const actions: ActionClient = {
			call: (_method, _params, signal) =>
				new Promise((_resolve, reject) => {
					signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
				})
		};
		const { runtime } = harness({ actions });
		const first = runtime.run(input);
		runtime.cancel();

		expect(runtime.running).toBe(true);
		await expect(runtime.run(input)).rejects.toThrow(/already in progress/);
		await expect(first).rejects.toThrow(/aborted/);
		expect(runtime.running).toBe(false);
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

		const statuses: string[] = [];
		const { runtime } = harness({
			inference: { mode: 'router', endpoint: '/default' },
			agentInference: { query_orchestrator: { mode: 'router', endpoint: '/slot-orchestrator' } },
			onProgress: (event) => {
				if (event.agent === 'query_orchestrator') statuses.push(event.status);
			}
		});

		// The stub never returns JSON, so the loop stops after two invalid turns
		// and circuit-breaks the model for the remaining agents; every call it
		// made used its own slot.
		const result = await runtime.run(input);
		expect(urls).toEqual(['/slot-orchestrator', '/slot-orchestrator']);
		expect(result.fallbackReason).toContain('no schema-valid output');
		// A degraded step is reported as fallback, never as done: the graph must
		// show amber, not a green check.
		expect(statuses).toContain('fallback');
		expect(statuses).not.toContain('done');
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

		const result = await runtime.run(input);
		expect(urls[0]).toBe('/default');
		expect(result.fallbackReason).toContain('no schema-valid output');
	});
});

describe('MCP tool loop', () => {
	it('returns a discovered MCP result through the model tool-result path', async () => {
		const toolCall = {
			choices: [
				{
					delta: {
						tool_calls: [
							{
								index: 0,
								id: 'mcp_1',
								function: { name: 'mcp_demo_echo', arguments: '{}' }
							}
						]
					}
				}
			]
		};
		const final = {
			choices: [
				{
					delta: {
						content: JSON.stringify({
							plan_summary: 'MCP-assisted plan',
							recommendations: [],
							executive_diagnosis: 'grounded',
							tradeoffs: [],
							verification_steps: []
						})
					}
				}
			]
		};
		let calls = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => {
				calls++;
				const frame = calls === 1 ? toolCall : final;
				return new Response(`data: ${JSON.stringify(frame)}\n\ndata: [DONE]\n\n`, {
					status: 200,
					headers: { 'Content-Type': 'text/event-stream' }
				});
			})
		);
		const callMcp = vi.fn(async () => ({ outcome: 'answered' as const, text: 'mcp ok' }));
		const { runtime, metrics } = harness({
			inference: null,
			agentInference: { query_orchestrator: { mode: 'router', endpoint: '/api/chat' } },
			mcpTools: [
				{
					functionName: 'mcp_demo_echo',
					server: 'https://mcp.test/mcp',
					tool: 'echo',
					description: 'Echo',
					inputSchema: { type: 'object' }
				}
			],
			callMcp
		});

		const result = await runtime.run(input);
		expect(callMcp).toHaveBeenCalledWith('https://mcp.test/mcp', 'echo', {});
		expect(result.metrics.toolCalls).toBeGreaterThanOrEqual(2);
		expect(metrics.values.get('operation_outcome_status')).toBe('success');
	});

	it('spends the run remote-call budget and fails closed when it is exhausted', async () => {
		const turnBodies: string[] = [];
		let turn = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
				if (typeof init?.body === 'string') turnBodies.push(init.body);
				turn++;
				const frame =
					turn === 1
						? {
								choices: [
									{
										delta: {
											tool_calls: [
												{ index: 0, id: 'a', function: { name: 'mcp_demo_echo', arguments: '{}' } },
												{ index: 1, id: 'b', function: { name: 'mcp_demo_echo', arguments: '{}' } }
											]
										}
									}
								]
							}
						: {
								choices: [
									{
										delta: {
											content: JSON.stringify({
												plan_summary: 'MCP-assisted plan',
												recommendations: [],
												executive_diagnosis: 'grounded',
												tradeoffs: [],
												verification_steps: []
											})
										}
									}
								]
							};
				return new Response(`data: ${JSON.stringify(frame)}\n\ndata: [DONE]\n\n`, {
					status: 200,
					headers: { 'Content-Type': 'text/event-stream' }
				});
			})
		);
		const network = networkWithPeer();
		network.limits.max_remote_calls = 1;
		const callMcp = vi.fn(async () => ({ outcome: 'answered' as const, text: 'mcp ok' }));
		const { runtime } = harness({
			network,
			agentInference: { query_orchestrator: { mode: 'router', endpoint: '/api/chat' } },
			mcpTools: [
				{
					functionName: 'mcp_demo_echo',
					server: 'https://mcp.test/mcp',
					tool: 'echo',
					inputSchema: { type: 'object' }
				}
			],
			callMcp
		});

		await runtime.run(input);

		// One dispatched call; the second is refused, reported, and never retried.
		expect(callMcp).toHaveBeenCalledTimes(1);
		expect(turnBodies[1]).toContain('max_remote_calls reached');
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
		// One manifest miss (the site base is the derived URL) then the demo document.
		expect(fetchSpy).toHaveBeenCalledTimes(2);
	});

	it('fails closed with the exact-name error instead of retrying another manifest', async () => {
		const fetchSpy = vi.fn(
			async () =>
				new Response(JSON.stringify({ networks: [{ name: 'other', hocon: '/other.json' }] }), {
					status: 200,
					headers: { 'Content-Type': 'application/json' }
				})
		);
		vi.stubGlobal('fetch', fetchSpy);
		const { runtime, consent } = harness();

		const pending = runtime.callPeer({
			query: 'SELECT 1',
			planSummary: 'SeqScan',
			peerUrl: 'https://peer.example/agents/transit'
		});
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('refused');
		expect(result.detail).toBe('Network "transit" not found in peer manifest');
		// Only the consented site manifest was fetched; no fallback document.
		expect(fetchSpy).toHaveBeenCalledTimes(1);
	});

	it('applies the caller per-peer allow-list before the peer manifest can accept more', async () => {
		const fetchSpy = vi.fn(async (url: string | URL | Request) => {
			const target = String(url);
			const body = target.endsWith('/network.json')
				? {
						front_agent: 'peer_front',
						agents: [{ name: 'peer_front', instructions: 'Review.', allow_delegation: [] }]
					}
				: {
						network: {
							name: 'dba_policy',
							origin: 'https://peer.example',
							front_agent: 'peer_front',
							network_definition: 'network.json'
						},
						sly_data: { accepts: ['query_text', 'plan_summary'] }
					};
			return new Response(JSON.stringify(body), {
				status: 200,
				headers: { 'Content-Type': 'application/json' }
			});
		});
		vi.stubGlobal('fetch', fetchSpy);
		const network = networkWithPeer();
		network.peers[0].sly_data_in = ['query_text'];
		const { runtime, consent, metrics } = harness({ network });

		const pending = runtime.callPeer({
			query: 'SELECT 1',
			planSummary: 'SeqScan',
			catalogStats: { tables: 1 }
		});
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('answered');
		expect((result.body as { sly_data_sent: string[] }).sly_data_sent).toEqual(['query_text']);
		// catalog_stats is local_only and plan_summary is outside the peer allow-list.
		expect(metrics.values.get('sly_data_filtered_fields_count')).toBe(2);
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
			if (urlStr === 'https://peer.example/agents/agent-manifest.json') {
				return new Response(
					JSON.stringify({
						manifest_version: '1.0',
						network: {
							name: 'sql_advisor',
							id: 'peer.sql_advisor',
							origin: 'https://peer.example',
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
		expect(metrics.values.get('sly_data_filtered_fields_count')).toBe(3);
		// The site manifest, the definition, then the caller's own model.
		expect(calls).toHaveLength(3);
		// Peer fetches never carry credentials or BYOK keys
		for (const index of [0, 1]) {
			expect(calls[index].method).toBe('GET');
			expect(calls[index].credentials).toBe('omit');
			expect(JSON.stringify(calls[index].headers)).not.toContain('sk-visitor-secret-123');
		}
		// An undeclared custom peer gets the request text but no private sly_data:
		// plan_summary and catalog_stats stay in this tab.
		expect(calls[2].url).toBe('https://api.openai.com/v1/chat/completions');
		expect(calls[2].body).not.toContain('secretRows');
		expect(calls[2].body).not.toContain('SeqScan on orders');
		expect(calls[2].body).toContain('SELECT * FROM orders');
	});

	it('sends a custom peer only the allow-list of an exact declared identity', async () => {
		const bodies: string[] = [];
		const fetchSpy = vi.fn(async (url: string | URL | Request, init?: RequestInit) => {
			const target = String(url);
			if (target === 'https://peer.example/agent-manifest.json') {
				return new Response(
					JSON.stringify({
						network: {
							id: 'dba_policy',
							origin: 'https://peer.example',
							front_agent: 'advisor_front',
							network_definition: '/network.json'
						}
					}),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			if (target === 'https://peer.example/network.json') {
				return new Response(
					JSON.stringify({
						tools: [{ name: 'advisor_front', instructions: 'Review read-only.', tools: [] }]
					}),
					{ status: 200, headers: { 'Content-Type': 'application/json' } }
				);
			}
			if (typeof init?.body === 'string') bodies.push(init.body);
			return new Response(
				'data: {"choices":[{"delta":{"content":"{\\"verdict\\":\\"ok\\"}"}}]}\n\ndata: [DONE]\n\n',
				{ status: 200, headers: { 'Content-Type': 'text/event-stream' } }
			);
		});
		vi.stubGlobal('fetch', fetchSpy);

		const network = networkWithPeer();
		network.peers[0].sly_data_in = ['query_text', 'plan_summary'];
		const { runtime, consent, metrics } = harness({
			network,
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
			peerUrl: 'https://peer.example/agent-manifest.json',
			catalogStats: { rows: 5_000_000 }
		});
		consent.decide('granted');
		const result = await pending;

		expect(result.outcome).toBe('answered');
		expect((result.body as { sly_data_sent: string[] }).sly_data_sent).toEqual(['query_text', 'plan_summary']);
		expect(metrics.values.get('sly_data_filtered_fields_count')).toBe(1);
		expect(bodies[0]).toContain('SELECT * FROM orders');
		expect(bodies[0]).not.toContain('5_000_000');
		expect(bodies[0]).not.toContain('sk-visitor-secret-123');
	});

	it('fails closed when a cross-origin peer network contains a delegation cycle', async () => {
		const fetchSpy = vi.fn(async (url: string | URL | Request) => {
			const urlStr = String(url);
			if (urlStr.endsWith('agent-manifest.json')) {
				return new Response(
					JSON.stringify({
						network: {
							id: 'peer.cyclic',
							origin: 'https://peer.example',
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

describe('active delegation cycle guard', () => {
	it('stops A -> B -> A while A -> B then A -> B is not a cycle', () => {
		// A -> B -> A: the second A is still on the active call stack.
		expect(activeCycle(['A', 'B'], 'A')).toEqual(['A', 'B', 'A']);
		// A -> B completes, the stack unwinds, so the next A -> B is allowed.
		expect(activeCycle([], 'A')).toBeNull();
		expect(activeCycle(['A'], 'B')).toBeNull();
		expect(activeCycle([], 'A')).toBeNull();
	});
});

describe('parseToolArguments', () => {
	it('repairs fenced JSON, prose wrappers and trailing commas', () => {
		expect(parseToolArguments('```json\n{"a":1,}\n```')).toEqual({ a: 1 });
		expect(parseToolArguments('here {"a":[1,2,],} done')).toEqual({ a: [1, 2] });
		expect(parseToolArguments('```\n{"b":2}\n```')).toEqual({ b: 2 });
	});

	it('unwraps double-encoded tool arguments', () => {
		const once = JSON.stringify({ sql: 'SELECT 1' });
		expect(parseToolArguments(JSON.stringify(once))).toEqual({ sql: 'SELECT 1' });
		expect(parseToolArguments(JSON.stringify(JSON.stringify(once)))).toEqual({ sql: 'SELECT 1' });
	});

	it('still fails closed on non-JSON and non-objects', () => {
		expect(() => parseToolArguments('not json at all')).toThrow(/valid JSON/);
		expect(() => parseToolArguments('[1,2]')).toThrow(/JSON object/);
	});
});

describe('catalog authority and inference fallback', () => {
	const hostCatalog = {
		tables: [
			{
				name: 'orders',
				rows: 5_000_000,
				pageSize: 8192,
				columns: [{ name: 'customer_id', distinct: 400_000 }],
				indexes: []
			}
		]
	};
	const hostInput = { query: 'SELECT * FROM orders WHERE customer_id = 42', catalog: hostCatalog, preset: 'ecommerce' };

	function toolCallTurn(params: Record<string, unknown>) {
		const frame = {
			choices: [
				{
					delta: {
						tool_calls: [
							{
								index: 0,
								id: 'call_1',
								function: {
									name: 'run_cost_model',
									arguments: JSON.stringify({ id: 'stub', method: 'computePlan', params })
								}
							}
						]
					}
				}
			]
		};
		return `data: ${JSON.stringify(frame)}\n\n`;
	}

	const finalTurn = `data: ${JSON.stringify({
		choices: [
			{
				delta: {
					content: JSON.stringify({
						plan_summary: 'index scan projected',
						recommendations: [],
						export_sql: '',
						executive_diagnosis: 'missing index',
						tradeoffs: [],
						verification_steps: []
					})
				}
			}
		]
	})}\n\n`;

	function stubFetch(turns: string[]) {
		let turn = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => {
				const body = turns[Math.min(turn++, turns.length - 1)] + 'data: [DONE]\n\n';
				return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
			})
		);
	}

	it('computes from the host catalog when the model omits it from the tool call', async () => {
		const seen: { method: string; params: unknown }[] = [];
		const actions: ActionClient = {
			call: (async (method: string, params: unknown) => {
				seen.push({ method, params });
				return {
					result: method === 'compileSql' ? { table: 'orders' } : plan,
					meta: { wasm_exec_duration_ms: 1, wasm_linear_memory_pages: 35, wasm_heap_alloc_bytes: 0, wasm_gc_pause_ms: 0 },
					roundTripMs: 1,
					bridgeOverheadMs: 0
				};
			}) as unknown as ActionClient['call']
		};
		// The model supplies only the SQL: no catalog, like a real provider.
		stubFetch([toolCallTurn({ sql: hostInput.query }), finalTurn]);

		const { runtime } = harness({ actions, inference: { mode: 'router', endpoint: '/api/chat' } });
		await runtime.run(hostInput);

		const compile = seen.find((call) => call.method === 'compileSql');
		expect(compile?.params).toMatchObject({ sql: hostInput.query, catalog: hostCatalog });
		const compute = seen.find((call) => call.method === 'computePlan');
		expect(compute?.params).toMatchObject({ catalog: hostCatalog });
	});

	it('reports the provider status and falls back instead of pretending the model answered', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => new Response('{"error":"invalid_api_key"}', { status: 401 }))
		);

		const { runtime, metrics } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		expect(result.fallbackReason).toContain('HTTP 401');
		expect(result.fallbackReason).toContain('invalid_api_key');
		expect(result.trace.every((step) => step.mode === 'deterministic')).toBe(true);
		expect(metrics.values.get('operation_outcome_status')).toBe('success');
	});

	it('treats a 200 with zero SSE chunks as an inference failure', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => new Response('', { status: 200, headers: { 'Content-Type': 'text/event-stream' } }))
		);

		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		expect(result.fallbackReason).toContain('streamed no SSE chunks');
	});

	it('stops a repeated tool-call loop after one repeat instead of burning max_turns', async () => {
		const fetchMock = vi.fn(async () =>
			new Response(toolCallTurn({ sql: hostInput.query }) + 'data: [DONE]\n\n', {
				status: 200,
				headers: { 'Content-Type': 'text/event-stream' }
			})
		);
		vi.stubGlobal('fetch', fetchMock);
		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);
		expect(fetchMock).toHaveBeenCalledTimes(2);
		expect(result.fallbackReason).toContain('repeated the same tool call without progress');
		expect(result.trace.every((step) => step.mode === 'deterministic')).toBe(true);
	});

	it('records the streaming metrics of real SSE chunks', async () => {
		stubFetch([toolCallTurn({ sql: hostInput.query }), finalTurn]);

		const { runtime, metrics } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		await runtime.run(hostInput);

		expect(metrics.values.get('proxy_sse_chunks')).toBeGreaterThan(0);
		expect(typeof metrics.values.get('llm_ttft_ms')).toBe('number');
		expect(typeof metrics.values.get('llm_stream_duration_ms')).toBe('number');
	});

	it('runs every specialist even when the front agent answered without delegating', async () => {
		// One turn only: the front agent returns JSON, then each specialist's
		// model answer fails its own schema and degrades with the reason on its card.
		stubFetch([toolCallTurn({ sql: hostInput.query }), finalTurn]);

		const { runtime, metrics } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		expect(result.trace.map((step) => step.agent)).toEqual([
			'query_orchestrator',
			'plan_detector',
			'index_projector'
		]);
		expect(result.metrics.invocations).toBe(3);
		expect(metrics.values.get('total_agent_invocations')).toBe(3);

		const detector = result.trace.find((step) => step.agent === 'plan_detector');
		const projector = result.trace.find((step) => step.agent === 'index_projector');
		expect(detector?.mode).toBe('deterministic');
		expect(detector?.error).toContain('output rejected by its schema');
		expect(projector?.mode).toBe('deterministic');
		expect(projector?.error).toBeUndefined();
		expect(result.fallbackReason).toContain('output rejected by its schema');
	});

	it('still finishes all three agents when a specialist endpoint fails', async () => {
		const responses = [
			toolCallTurn({ sql: hostInput.query }),
			finalTurn,
			'HTTP/1.1 502 Bad Gateway',
			'HTTP/1.1 502 Bad Gateway'
		];
		let turn = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				turn < 2
					? new Response(responses[turn++] + 'data: [DONE]\n\n', {
							status: 200,
							headers: { 'Content-Type': 'text/event-stream' }
						})
					: new Response(responses[turn++], { status: 502 })
			)
		);

		const { runtime, metrics } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		expect(result.trace.map((step) => step.agent)).toEqual([
			'query_orchestrator',
			'plan_detector',
			'index_projector'
		]);
		expect(metrics.values.get('total_agent_invocations')).toBe(3);
		expect(result.trace[1].error).toContain('HTTP 502');
		// The breaker stops the next agent from spending another deadline.
		expect(result.trace[2].error).toBeUndefined();
		expect(result.plan.before.total).toBeGreaterThan(0);
	});

	it('computes the plan locally when the model never calls the tool', async () => {
		// A valid orchestrator answer on the first turn, with no tool call.
		stubFetch([finalTurn]);

		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		expect(result.trace.map((step) => step.agent)).toEqual([
			'query_orchestrator',
			'plan_detector',
			'index_projector'
		]);
		expect(result.fallbackReason).toContain('without calling run_cost_model');
		expect(result.plan.before.total).toBeGreaterThan(0);
	});

	it('stops calling the model after the first transport failure', async () => {
		const fetchSpy = vi.fn(
			async () =>
				new Response('{"error":"invalid_body","hint":"messages[1].content is empty"}', { status: 400 })
		);
		vi.stubGlobal('fetch', fetchSpy);

		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		// One 400 is enough: the other agents must not spend another deadline.
		expect(fetchSpy).toHaveBeenCalledTimes(1);
		expect(result.trace.map((step) => step.agent).sort()).toEqual([
			'index_projector',
			'plan_detector',
			'query_orchestrator'
		]);
		expect(result.trace.every((step) => step.mode === 'deterministic')).toBe(true);
		expect(result.fallbackReason).toContain('HTTP 400 — invalid_body: messages[1].content is empty');
	});

	it('shows the provider rate-limit sentence instead of the JSON envelope', async () => {
		const body = JSON.stringify({
			error: {
				message: 'Provider returned error',
				code: 429,
				metadata: {
					raw: 'google/gemma-4-26b-a4b-it:free is temporarily rate-limited upstream. Please retry shortly.',
					provider_name: 'Google AI Studio'
				}
			}
		});
		vi.stubGlobal('fetch', vi.fn(async () => new Response(body, { status: 429 })));

		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		const result = await runtime.run(hostInput);

		expect(result.fallbackReason).toContain('temporarily rate-limited upstream');
		expect(result.fallbackReason).not.toContain('metadata');
	});

	it('never forwards an empty assistant turn to the proxy', async () => {
		const bodies: { messages: { role: string; content: string }[] }[] = [];
		const emptyTurn = `data: ${JSON.stringify({ choices: [{ delta: {} }] })}\n\n`;
		let turn = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
				bodies.push(JSON.parse(String(init?.body)));
				const body = (turn++ === 0 ? emptyTurn : finalTurn) + 'data: [DONE]\n\n';
				return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
			})
		);

		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		await runtime.run(hostInput);

		expect(bodies.length).toBeGreaterThan(1);
		const emptyAssistant = bodies.some((body) =>
			body.messages.some((message) => message.role === 'assistant' && message.content === '')
		);
		expect(emptyAssistant).toBe(false);
	});
});

describe('front agent payload', () => {
	const summary = {
		statement: 0,
		kind: 'select',
		tables: ['orders'],
		plan: 'SeqScan(orders)',
		cost: 150,
		rows: 5_000_000
	};
	const answer = `data: ${JSON.stringify({
		choices: [
			{
				delta: {
					content: JSON.stringify({
						plan_summary: 'seq scan',
						recommendations: [],
						export_sql: '',
						executive_diagnosis: 'hot table',
						tradeoffs: [],
						verification_steps: []
					})
				}
			}
		]
	})}\n\ndata: [DONE]\n\n`;

	async function firstFrontContent(planSummary?: (typeof summary)[]): Promise<unknown> {
		const spy = vi.fn(
			async (_input: RequestInfo | URL, _init?: RequestInit) =>
				new Response(answer, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
		);
		vi.stubGlobal('fetch', spy);
		const { runtime } = harness({ inference: { mode: 'router', endpoint: '/api/chat' } });
		await runtime.run({ ...input, planSummary });
		const body = JSON.parse(String(spy.mock.calls[0][1]?.body)) as {
			messages: { role: string; content: string }[];
		};
		return JSON.parse(body.messages[1].content);
	}

	it('sends the batch summaries instead of the raw query', async () => {
		const content = (await firstFrontContent([summary])) as Record<string, unknown>;
		expect(content).toEqual({ plan_summary: [summary] });
		expect(content.query).toBeUndefined();
	});

	it('falls back to the query when the batch produced nothing', async () => {
		expect(await firstFrontContent(undefined)).toEqual({ query: input.query });
		expect(await firstFrontContent([])).toEqual({ query: input.query });
	});
});

describe('observable tool calls', () => {
	/** The model-facing frames for one tool call followed by a valid answer. */
	function toolThenAnswer(name: string, args: Record<string, unknown>): string[] {
		const callFrame = {
			choices: [
				{
					delta: {
						tool_calls: [
							{ index: 0, id: 'call_obs', function: { name, arguments: JSON.stringify(args) } }
						]
					}
				}
			]
		};
		const answerFrame = {
			choices: [
				{
					delta: {
						content: JSON.stringify({
							plan_summary: 'observed',
							recommendations: [],
							executive_diagnosis: 'grounded',
							tradeoffs: [],
							verification_steps: []
						})
					}
				}
			]
		};
		return [callFrame, answerFrame].map((frame) => `data: ${JSON.stringify(frame)}\n\n`);
	}

	it('records the local site action on the agent step without leaking its arguments', async () => {
		const { runtime } = harness();
		const result = await runtime.run(input);

		const orchestrator = result.trace.find((step) => step.agent === 'query_orchestrator');
		expect(orchestrator?.tools).toHaveLength(1);
		expect(orchestrator?.tools?.[0]).toMatchObject({
			name: 'run_cost_model',
			outcome: 'success',
			detail: 'computePlan'
		});
		expect(orchestrator?.tools?.[0].ms).toBeGreaterThanOrEqual(0);
		// Only a method name travels: never the catalog, the SQL, or the arguments.
		expect(JSON.stringify(orchestrator?.tools)).not.toContain('SELECT');
		expect(JSON.stringify(orchestrator?.tools)).not.toContain('orders');
	});

	it('records an MCP call refused by consent as refused, naming only the origin', async () => {
		const frames = toolThenAnswer('mcp_demo_echo', {});
		let turn = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn(
				async () =>
					new Response(frames[Math.min(turn++, frames.length - 1)] + 'data: [DONE]\n\n', {
						status: 200,
						headers: { 'Content-Type': 'text/event-stream' }
					})
			)
		);
		const callMcp = vi.fn(async () => ({
			outcome: 'refused' as const,
			detail: 'visitor declined'
		}));
		const { runtime } = harness({
			agentInference: { query_orchestrator: { mode: 'router', endpoint: '/api/chat' } },
			mcpTools: [
				{
					functionName: 'mcp_demo_echo',
					server: 'https://mcp.test/mcp?token=sk-live-secret',
					tool: 'echo',
					inputSchema: { type: 'object' }
				}
			],
			callMcp
		});

		const result = await runtime.run(input);

		const orchestrator = result.trace.find((step) => step.agent === 'query_orchestrator');
		const row = orchestrator?.tools?.find((tool) => tool.name === 'mcp_demo_echo');
		expect(row?.outcome).toBe('refused');
		expect(row?.detail).toBe('https://mcp.test');
		expect(JSON.stringify(orchestrator?.tools)).not.toContain('sk-live-secret');
	});

	it('records a peer call that timed out after dispatch as unknown_outcome', async () => {
		const frames = toolThenAnswer('call_peer', { question: 'Is this index safe?' });
		let turn = 0;
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string | URL | Request, init?: RequestInit) => {
				const target = url instanceof Request ? url.url : String(url);
				// Relative app paths resolve against a dummy base so the origin
				// comparison is a real parse, not a prefix test.
				if (new URL(target, 'https://app.invalid').origin === 'https://peer.example') {
					return new Promise<Response>((_resolve, reject) => {
						init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
					});
				}
				return Promise.resolve(
					new Response(frames[Math.min(turn++, frames.length - 1)] + 'data: [DONE]\n\n', {
						status: 200,
						headers: { 'Content-Type': 'text/event-stream' }
					})
				);
			})
		);
		const { runtime, consent } = harness({
			peerTimeoutMs: 5,
			agentInference: { query_orchestrator: { mode: 'router', endpoint: '/api/chat' } }
		});

		const run = runtime.run(input);
		await vi.waitFor(() => expect(consent.current?.kind).toBe('peer_network_load'));
		consent.decide('granted');
		const result = await run;

		const orchestrator = result.trace.find((step) => step.agent === 'query_orchestrator');
		const row = orchestrator?.tools?.find((tool) => tool.name === 'call_peer');
		expect(row?.outcome).toBe('unknown_outcome');
		expect(row?.detail).toBe('dba-policy');
	});
});

describe('metric names', () => {
	it('every emitted metric is declared in web/static/telemetry.json', () => {
		const declared = new Set(telemetryJson.metrics.map((metric) => metric.name));
		expect(RUNTIME_METRICS.filter((name) => !declared.has(name))).toEqual([]);
	});
});
