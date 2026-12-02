// The browser agent runtime.
//
// Order of operations is the contract:
//   1. validate the network (constructor) before anything else exists;
//   2. validate the visitor input against the front agent's input_schema;
//   3. run a bounded loop: turns, agent invocations, delegation depth, and
//      remote calls all have hard ceilings from the network definition;
//   4. validate every agent output against its output_schema before the UI sees
//      it, and validate every tool argument before the Wasm module executes it.
//
// Inference is pluggable. With no credential the same three agents run
// deterministically from the Wasm plan, so the demo never fakes a model call.

import type { NetworkDefinition } from '#lib/contracts/network';
import type { Catalog, PlanResult } from '#lib/contracts/rpc';
import type { MetricsSink } from '#lib/contracts/telemetry';
import type { WasmCall } from '../wasm/bridge';
import {
	parseJsonAnswer,
	streamChat,
	type ChatMessage,
	type ChatTool,
	type InferenceConfig,
	type ToolCall
} from './inference';
import type { ConsentGate } from './consent';
import { SlyData } from './slydata';
import { validateAgainst, validateNetwork, validatePeerNetwork } from './validator';

/** Every metric name this module emits. A test asserts each one is declared. */
export const RUNTIME_METRICS = [
	'agent_loop_total_ms',
	'delegation_depth',
	'total_agent_invocations',
	'tool_call_count',
	'tool_validation_duration_ms',
	'llm_ttft_ms',
	'llm_stream_duration_ms',
	'sly_data_filtered_fields_count',
	'operation_outcome_status',
	'wasm_exec_duration_ms',
	'wasm_linear_memory_pages',
	'wasm_heap_alloc_bytes',
	'wasm_gc_pause_ms',
	'wasm_cold_boot_ms',
	'wasm_parse_lower_ms',
	'wasm_cost_solve_ms',
	'go_heap_inuse_bytes',
	'go_gc_cycles',
	'go_goroutines',
	'js_wasm_bridge_overhead_ms',
	'os_logical_cores',
	'js_heap_limit_bytes',
	'js_heap_used_bytes',
	'worker_ipc_bytes_in',
	'worker_ipc_bytes_out',
	'proxy_sse_chunks',
	'proxy_bytes_transferred'
] as const;

export interface ActionClient {
	call<T>(method: string, params: unknown, signal?: AbortSignal): Promise<WasmCall<T>>;
}

export interface RunInput {
	query: string;
	catalog: Catalog;
	preset?: string;
	candidates?: unknown[];
}

/** Mode of a single agent invocation. */
export type StepMode = 'inference' | 'deterministic';
/** Mode of the whole run: 'mixed' when agents used different slots. */
export type RuntimeMode = StepMode | 'mixed';

export interface TraceStep {
	agent: string;
	role: string;
	depth: number;
	mode: StepMode;
	ms: number;
	summary: string;
	output: unknown;
}

export interface BottleneckResult {
	bottleneck: string;
	detail: string;
	root_cause: string;
	join_and_filter_analysis: string;
	anti_patterns: string[];
	steps?: string[];
}

export interface ProjectionResult {
	recommended_indexes: Array<Record<string, unknown>>;
	delta_percent: number;
	export_sql: string;
	write_overhead_tradeoff: string;
	query_rewrite_suggestion?: string;
	candidates_evaluated?: Array<Record<string, unknown>>;
	steps?: string[];
}

export interface OrchestratorResult {
	plan_summary: string;
	recommendations: string[];
	export_sql: string;
	executive_diagnosis: string;
	tradeoffs: string[];
	verification_steps: string[];
	dba_audit_required?: boolean;
	dba_audit_reason?: string;
	accepted_candidates?: Array<Record<string, unknown>>;
	rejected_candidates?: Array<Record<string, unknown>>;
	steps?: string[];
}

export interface RunResult {
	mode: RuntimeMode;
	plan: PlanResult;
	bottleneck: BottleneckResult;
	projection: ProjectionResult;
	summary: OrchestratorResult;
	trace: TraceStep[];
	metrics: { invocations: number; toolCalls: number; depth: number; ms: number };
}

export type PeerOutcome = 'answered' | 'unknown_outcome' | 'refused' | 'unreachable';

export interface PeerResult {
	outcome: PeerOutcome;
	source: string;
	body?: unknown;
	detail?: string;
}

export interface AgentProgress {
	agent: string;
	status: 'active' | 'done';
}

export interface RuntimeOptions {
	network: NetworkDefinition;
	actions: ActionClient;
	metrics: MetricsSink;
	consent: ConsentGate;
	inference?: InferenceConfig | null;
	/** Per-agent slot overrides; a missing agent inherits `inference`. */
	agentInference?: Record<string, InferenceConfig>;
	/** Demo fallback served from the same origin when the peer host is absent. */
	peerFallback?: string;
	peerTimeoutMs?: number;
	/** Fired as each agent starts and finishes, for the pipeline indicator. */
	onProgress?: (event: AgentProgress) => void;
}

interface RunContext {
	input: RunInput;
	signal: AbortSignal;
	trace: TraceStep[];
	depth: number;
	invocations: number;
	toolCalls: number;
	remoteCalls: number;
	maxDepth: number;
	plan?: PlanResult;
	agentOutputs: Map<string, unknown>;
}

const LOCAL_DEV_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]', '::1']);

/**
 * Validates and normalizes a peer URL before any consent dialog or fetch.
 * Enforces HTTPS for remote origins, blocks embedded URL credentials and
 * protocol-relative URLs, and maps a base network URL to agent-manifest.json.
 */
export function validatePeerUrl(rawUrl: string): string {
	const trimmed = rawUrl.trim();
	if (!trimmed) throw new Error('peer URL cannot be empty');
	if (trimmed.startsWith('//')) throw new Error('protocol-relative peer URLs are not allowed');
	if (trimmed.startsWith('/')) {
		const [pathOnly] = trimmed.split(/[?#]/);
		return pathOnly.endsWith('.json') ? trimmed : `${trimmed.replace(/\/+$/, '')}/agent-manifest.json`;
	}
	let url: URL;
	try {
		url = new URL(trimmed);
	} catch {
		throw new Error(`invalid peer URL: ${rawUrl}`);
	}
	if (url.username !== '' || url.password !== '') {
		throw new Error('peer URL must not contain embedded credentials');
	}
	const allowedHttp = url.protocol === 'http:' && LOCAL_DEV_HOSTS.has(url.hostname);
	if (url.protocol !== 'https:' && !allowedHttp) {
		throw new Error('peer URL must use HTTPS (only localhost may use HTTP)');
	}
	if (!url.pathname.endsWith('.json')) {
		url.pathname = `${url.pathname.replace(/\/+$/, '')}/agent-manifest.json`;
	}
	return url.toString();
}

function resolvePeerDefinitionUrl(rawDefUrl: unknown, manifestUrl: string): string {
	if (typeof rawDefUrl !== 'string' || rawDefUrl.trim() === '') {
		throw new Error('peer agent-manifest.json is missing network.network_definition');
	}
	const trimmed = rawDefUrl.trim();
	if (trimmed.startsWith('//')) {
		throw new Error('protocol-relative peer network_definition URLs are not allowed');
	}
	if (manifestUrl.startsWith('/')) {
		if (!trimmed.startsWith('/')) {
			throw new Error('relative peer manifest requires a same-origin / path for network_definition');
		}
		return trimmed;
	}
	const manifestParsed = new URL(manifestUrl);
	let resolved: URL;
	try {
		resolved = new URL(trimmed, manifestParsed);
	} catch {
		throw new Error(`invalid peer network_definition URL: ${trimmed}`);
	}
	if (resolved.username !== '' || resolved.password !== '') {
		throw new Error('peer network_definition URL must not contain embedded credentials');
	}
	if (resolved.origin !== manifestParsed.origin) {
		throw new Error(
			`peer network_definition origin (${resolved.origin}) does not match consented manifest origin (${manifestParsed.origin})`
		);
	}
	return resolved.toString();
}

export class AgentRuntime {
	#network: NetworkDefinition;
	#actions: ActionClient;
	#metrics: MetricsSink;
	#consent: ConsentGate;
	#inference: InferenceConfig | null;
	#agentInference: Record<string, InferenceConfig>;
	#peerFallback?: string;
	#peerTimeoutMs: number;
	#onProgress?: (event: AgentProgress) => void;
	#controller: AbortController | null = null;
	#remoteCalls = 0;

	constructor(options: RuntimeOptions) {
		const problems = validateNetwork(options.network);
		if (problems.length > 0) {
			throw new Error(`network rejected before execution:\n- ${problems.join('\n- ')}`);
		}
		this.#network = options.network;
		this.#actions = options.actions;
		this.#metrics = options.metrics;
		this.#consent = options.consent;
		this.#inference = options.inference ?? null;
		this.#agentInference = options.agentInference ?? {};
		this.#peerFallback = options.peerFallback;
		this.#peerTimeoutMs = options.peerTimeoutMs ?? 8000;
		this.#onProgress = options.onProgress;
	}

	get mode(): RuntimeMode {
		return this.#inference || Object.keys(this.#agentInference).length > 0 ? 'inference' : 'deterministic';
	}

	/** Slot precedence: the agent's own endpoint, else the default one. */
	#inferenceFor(agent: string): InferenceConfig | null {
		return this.#agentInference[agent] ?? this.#inference ?? null;
	}

	get running(): boolean {
		return this.#controller !== null;
	}

	/** Cancels the active run. Every awaited fetch and worker call observes it. */
	cancel(): void {
		this.#controller?.abort('cancelled by the visitor');
		this.#controller = null;
	}

	async run(input: RunInput): Promise<RunResult> {
		if (this.#controller) throw new Error('a run is already in progress');

		const front = this.#agent(this.#network.front_agent);
		const inputProblems = validateAgainst(front.input_schema, {
			query: input.query,
			...(input.preset ? { catalog_preset: input.preset } : {})
		});
		if (inputProblems.length > 0) {
			throw new Error(`input rejected before execution: ${inputProblems.join('; ')}`);
		}

		const controller = new AbortController();
		this.#controller = controller;
		this.#recordEnvironment();
		// A deterministic run uses no proxy, no consent prompt and exports no
		// sly_data, so those counts are genuinely zero. Recording them keeps the
		// panel complete instead of showing a blank row that looks like a bug;
		// the real emitters overwrite them later in the run when they do happen.
		this.#metrics.record('proxy_sse_chunks', 0);
		this.#metrics.record('proxy_bytes_transferred', 0);
		this.#metrics.record('sly_data_filtered_fields_count', 0);
		this.#metrics.record('user_consent_wait_ms', 0);
		this.#metrics.record('consent_decision', 'not_required');
		const started = performance.now();
		const ctx: RunContext = {
			input,
			signal: controller.signal,
			trace: [],
			depth: 0,
			invocations: 0,
			toolCalls: 0,
			remoteCalls: 0,
			maxDepth: 0,
			agentOutputs: new Map()
		};

		try {
			await this.#runAgent(ctx, front, JSON.stringify({ query: input.query }));
			if (!ctx.plan) throw new Error('the front agent returned without a plan');
			let plan = ctx.plan;

			const bottleneck = (ctx.agentOutputs.get('plan_detector') ?? detectBottleneck(plan)) as RunResult['bottleneck'];
			let projection = (ctx.agentOutputs.get('index_projector') ?? projectIndexes(plan)) as RunResult['projection'];

			const projectorStep = ctx.trace.find((s) => s.agent === 'index_projector');
			if (projectorStep?.mode === 'inference') {
				const rescored = await this.#rescoreProjection(ctx, projection);
				plan = rescored.plan;
				projection = rescored.projection;
			}

			const summary = this.#finalizeSummary(
				plan,
				bottleneck,
				projection,
				ctx.agentOutputs.get('query_orchestrator')
			);

			this.#metrics.record('operation_outcome_status', 'success');
			const ms = performance.now() - started;
			return {
				mode: runMode(ctx.trace),
				plan,
				bottleneck,
				projection,
				summary,
				trace: ctx.trace,
				metrics: { invocations: ctx.invocations, toolCalls: ctx.toolCalls, depth: ctx.maxDepth, ms }
			};
		} catch (error) {
			const cancelled = controller.signal.aborted || isAbortError(error);
			this.#metrics.record('operation_outcome_status', cancelled ? 'cancelled' : 'failed');
			throw error;
		} finally {
			this.#metrics.record('agent_loop_total_ms', performance.now() - started);
			this.#metrics.record('total_agent_invocations', ctx.invocations);
			this.#metrics.record('tool_call_count', ctx.toolCalls);
			this.#metrics.record('delegation_depth', ctx.maxDepth);
			this.#controller = null;
		}
	}

	/**
	 * Cross-site peer call. Consent is required before the network is loaded, and
	 * the payload is the peer export of sly_data, which drops every field the
	 * contract does not allow to cross. When `peerUrl` is provided, loads that
	 * peer site's agent-manifest.json and network definition via CORS GET
	 * without credentials, validates fail-closed, and executes its front agent
	 * locally in this browser using only the caller's inference config.
	 */
	async callPeer(input: {
		query: string;
		planSummary: string;
		preset?: string;
		peerUrl?: string;
		catalogStats?: unknown;
	}): Promise<PeerResult> {
		const customPeer = input.peerUrl?.trim();
		if (customPeer) {
			const manifestUrl = validatePeerUrl(customPeer);
			const decision = await this.#consent.request({
				kind: 'peer_network_load',
				title: 'Load cross-origin peer network?',
				detail:
					'This fetches agent-manifest.json without credentials, validates its network fail-closed, and executes its front agent locally in this browser. Only peer_allowed sly_data fields are shared; local_only stats and BYOK keys never leave this tab.',
				target: manifestUrl,
				arguments: { manifest_url: manifestUrl, sly_data_in: ['query_text', 'plan_summary'] }
			});
			if (decision === 'denied') return { outcome: 'refused', source: 'consent', detail: 'visitor declined' };

			const exported = this.#preparePeerSlyData(input);
			return this.#loadAndExecutePeer(manifestUrl, exported);
		}

		const peer = this.#network.peers[0];
		if (!peer) throw new Error('this network declares no peer');

		const decision = await this.#consent.request({
			kind: 'peer_network_load',
			title: `Load the ${peer.id} peer network?`,
			detail:
				'This sends a same-origin-safe summary to a cross-origin agent site. Only the sly_data fields the network declares as peer_allowed will travel; everything else stays in this tab.',
			target: peer.manifest,
			arguments: { agent: peer.agent, sly_data_in: peer.sly_data_in }
		});
		if (decision === 'denied') return { outcome: 'refused', source: 'consent', detail: 'visitor declined' };

		const exported = this.#preparePeerSlyData(input);
		const direct = await this.#attemptPeer(peer.manifest, peer.agent, exported);
		// Falling back is only safe when the connection never opened: a request
		// that was dispatched and then timed out reports unknown_outcome and is
		// never retried, because a retry could repeat a write.
		if (direct.outcome === 'unreachable' && this.#peerFallback) {
			return this.#readDemoPeer(this.#peerFallback);
		}
		return direct;
	}

	/** MCP discovery is gated even when the network declares no MCP servers. */
	async discoverMcp(): Promise<{ servers: string[] }> {
		const decision = await this.#consent.request({
			kind: 'mcp_discovery',
			title: 'Discover MCP services?',
			detail:
				'Discovery contacts third-party MCP endpoints. This network declares none, so nothing will be contacted; the consent gate still applies.',
			target: 'mcp://declared-servers'
		});
		if (decision === 'denied') return { servers: [] };
		const declared = (this.#network as unknown as { mcp?: { servers?: string[] } }).mcp?.servers ?? [];
		return { servers: declared };
	}

	#preparePeerSlyData(input: { query: string; planSummary: string; catalogStats?: unknown }): Record<string, unknown> {
		const sly = SlyData.fromNetwork(this.#network.sly_data.fields);
		sly.put('query_text', input.query);
		sly.put('plan_summary', input.planSummary);
		if (input.catalogStats !== undefined) {
			sly.put('catalog_stats', input.catalogStats);
		}
		const exported = sly.exportForPeer();
		this.#metrics.record('sly_data_filtered_fields_count', exported.filtered);
		return exported.data;
	}

	async #fetchPeerJson(url: string): Promise<{ data: unknown } | { result: PeerResult }> {
		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), this.#peerTimeoutMs);
		try {
			const response = await fetch(url, {
				method: 'GET',
				headers: { Accept: 'application/json' },
				credentials: 'omit',
				signal: controller.signal
			});
			if (!response.ok) {
				this.#metrics.record('operation_outcome_status', 'failed');
				return {
					result: {
						outcome: 'unreachable',
						source: 'peer',
						detail: `peer replied ${response.status} for ${url}`
					}
				};
			}
			const data = await response.json();
			return { data };
		} catch (error) {
			if (controller.signal.aborted || isAbortError(error)) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return {
					result: {
						outcome: 'unknown_outcome',
						source: 'peer',
						detail: 'the peer did not answer before the timeout; the request is not retried'
					}
				};
			}
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				result: {
					outcome: 'unreachable',
					source: 'peer',
					detail: error instanceof Error ? error.message : String(error)
				}
			};
		} finally {
			clearTimeout(timer);
		}
	}

	async #loadAndExecutePeer(manifestUrl: string, slyData: Record<string, unknown>): Promise<PeerResult> {
		const source = 'peer_local_runtime';
		const limits = this.#network.limits;
		if (this.#remoteCalls >= limits.max_remote_calls) {
			return { outcome: 'refused', source, detail: 'max_remote_calls reached' };
		}
		this.#remoteCalls++;

		const manifestFetch = await this.#fetchPeerJson(manifestUrl);
		if ('result' in manifestFetch) return manifestFetch.result;
		const manifest = isRecord(manifestFetch.data) ? manifestFetch.data : {};
		const networkMeta = isRecord(manifest.network) ? manifest.network : {};

		const peerSly =
			isRecord(manifest.sly_data) && Array.isArray(manifest.sly_data.accepts)
				? new Set(manifest.sly_data.accepts.filter((f): f is string => typeof f === 'string'))
				: null;
		const peerScopedData = peerSly
			? Object.fromEntries(Object.entries(slyData).filter(([key]) => peerSly.has(key)))
			: slyData;

		let definitionUrl: string;
		try {
			definitionUrl = resolvePeerDefinitionUrl(networkMeta.network_definition, manifestUrl);
		} catch (error) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'refused',
				source: 'peer_validation',
				detail: error instanceof Error ? error.message : String(error)
			};
		}

		let definition: unknown = manifest;
		if (definitionUrl !== manifestUrl) {
			if (this.#remoteCalls >= limits.max_remote_calls) {
				return { outcome: 'refused', source, detail: 'max_remote_calls reached' };
			}
			this.#remoteCalls++;
			const defFetch = await this.#fetchPeerJson(definitionUrl);
			if ('result' in defFetch) return defFetch.result;
			definition = defFetch.data;
		}

		const declaredFront = typeof networkMeta.front_agent === 'string' ? networkMeta.front_agent : undefined;
		const validated = validatePeerNetwork(definition, declaredFront);
		if (validated.problems.length > 0 || !validated.frontAgent) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'refused',
				source: 'peer_validation',
				detail: `peer network rejected before execution: ${validated.problems.join('; ')}`
			};
		}

		const peerId = typeof networkMeta.id === 'string' && networkMeta.id ? networkMeta.id : manifestUrl;
		const slot = this.#inference ?? Object.values(this.#agentInference)[0] ?? null;
		if (!slot) {
			this.#metrics.record('operation_outcome_status', 'success');
			return {
				outcome: 'answered',
				source,
				body: {
					peer: peerId,
					front_agent: validated.frontAgent.name,
					validated_agents: validated.frontAgent.agents,
					mode: 'deterministic',
					sly_data_sent: Object.keys(peerScopedData),
					instructions_preview: validated.frontAgent.instructions.slice(0, 180),
					policy: manifest.policy ?? null
				}
			};
		}

		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), Math.max(this.#peerTimeoutMs, 15000));
		try {
			const messages: ChatMessage[] = [
				{
					role: 'system',
					content: `${validated.frontAgent.instructions}\nRespond read-only with a concise JSON verdict or summary based only on the provided sly_data.`
				},
				{
					role: 'user',
					content: JSON.stringify({
						peer: peerId,
						front_agent: validated.frontAgent.name,
						sly_data: peerScopedData
					})
				}
			];
			const result = await streamChat(slot, messages, [], { signal: controller.signal });
			this.#metrics.record('llm_ttft_ms', result.ttftMs);
			this.#metrics.record('llm_stream_duration_ms', result.streamMs);
			this.#metrics.record('proxy_sse_chunks', result.chunkCount);
			this.#metrics.record('proxy_bytes_transferred', result.bytesTransferred);
			this.#metrics.record('operation_outcome_status', 'success');
			const parsed = parseJsonAnswer(result.text);
			return {
				outcome: 'answered',
				source,
				body: {
					peer: peerId,
					front_agent: validated.frontAgent.name,
					validated_agents: validated.frontAgent.agents,
					mode: 'inference',
					sly_data_sent: Object.keys(peerScopedData),
					response: parsed ?? result.text
				}
			};
		} catch (error) {
			if (controller.signal.aborted || isAbortError(error)) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return {
					outcome: 'unknown_outcome',
					source,
					detail: 'peer inference timed out in the browser; operation outcome is unknown'
				};
			}
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'unreachable',
				source,
				detail: error instanceof Error ? error.message : String(error)
			};
		} finally {
			clearTimeout(timer);
		}
	}

	async #attemptPeer(url: string, agent: string, slyData: Record<string, unknown>): Promise<PeerResult> {
		const source = 'peer';
		const limits = this.#network.limits;
		if (this.#remoteCalls >= limits.max_remote_calls) {
			return { outcome: 'refused', source, detail: 'max_remote_calls reached' };
		}
		this.#remoteCalls++;

		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), this.#peerTimeoutMs);
		try {
			const response = await fetch(url, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', 'X-Dalangs-Peer': agent },
				credentials: 'omit',
				body: JSON.stringify({ agent, sly_data: slyData }),
				signal: controller.signal
			});
			if (!response.ok) {
				this.#metrics.record('operation_outcome_status', 'failed');
				return { outcome: 'unreachable', source, detail: `peer replied ${response.status}` };
			}
			const body = await response.json().catch(() => null);
			this.#metrics.record('operation_outcome_status', 'success');
			return { outcome: 'answered', source, body };
		} catch (error) {
			// Dispatched and then cut off: the write may have happened.
			if (controller.signal.aborted || isAbortError(error)) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return {
					outcome: 'unknown_outcome',
					source,
					detail: 'the peer did not answer before the timeout; the request may have been processed, so it is not retried'
				};
			}
			if (error instanceof TypeError) {
				// Connection never opened: safe to fall back to the demo manifest.
				return { outcome: 'unreachable', source, detail: error.message };
			}
			this.#metrics.record('operation_outcome_status', 'unknown_outcome');
			return { outcome: 'unknown_outcome', source, detail: String(error) };
		} finally {
			clearTimeout(timer);
		}
	}

	/** OS/browser facts recorded once per run. */
	#recordEnvironment(): void {
		const cores = (navigator as Navigator & { hardwareConcurrency?: number }).hardwareConcurrency;
		if (typeof cores === 'number') this.#metrics.record('os_logical_cores', cores);
		const mem = (performance as Performance & { memory?: { jsHeapSizeLimit: number; usedJSHeapSize: number } }).memory;
		if (typeof mem?.jsHeapSizeLimit === 'number') this.#metrics.record('js_heap_limit_bytes', mem.jsHeapSizeLimit);
		if (typeof mem?.usedJSHeapSize === 'number') this.#metrics.record('js_heap_used_bytes', mem.usedJSHeapSize);
	}

	async #runAgent(ctx: RunContext, agent: NetworkDefinition['agents'][number], content: string): Promise<unknown> {
		const limits = this.#network.limits;
		if (ctx.invocations >= limits.max_agent_invocations) {
			throw new Error(`max_agent_invocations (${limits.max_agent_invocations}) reached`);
		}
		ctx.invocations++;
		ctx.maxDepth = Math.max(ctx.maxDepth, ctx.depth);

		const slot = this.#inferenceFor(agent.name);
		const mode: StepMode = slot ? 'inference' : 'deterministic';
		const started = performance.now();
		this.#onProgress?.({ agent: agent.name, status: 'active' });
		const output = slot
			? await this.#inferenceAgent(ctx, agent, content, slot)
			: await this.#deterministicAgent(ctx, agent);
		this.#onProgress?.({ agent: agent.name, status: 'done' });

		const problems = validateAgainst(agent.output_schema, output);
		if (problems.length > 0) {
			throw new Error(`${agent.name} output rejected by its schema: ${problems.join('; ')}`);
		}

		ctx.trace.push({
			agent: agent.name,
			role: agent.role,
			depth: ctx.depth,
			mode,
			ms: performance.now() - started,
			summary: summarise(output),
			output
		});
		ctx.agentOutputs.set(agent.name, output);
		return output;
	}

	async #deterministicAgent(ctx: RunContext, agent: NetworkDefinition['agents'][number]): Promise<unknown> {
		switch (agent.name) {
			case 'query_orchestrator': {
				const plan = await this.#costModel(ctx, {
					catalog: ctx.input.catalog,
					sql: ctx.input.query,
					...(ctx.input.candidates ? { candidates: ctx.input.candidates } : {})
				});
				const detector = this.#agent('plan_detector');
				const projector = this.#agent('index_projector');

				ctx.depth++;
				const bottleneck = await this.#runAgent(ctx, detector, '');
				ctx.depth--;

				ctx.depth++;
				const projection = await this.#runAgent(ctx, projector, '');
				ctx.depth--;

				return composeSummary(plan, bottleneck, projection);
			}
			case 'plan_detector': {
				if (!ctx.plan) throw new Error('plan_detector needs a computed plan');
				return detectBottleneck(ctx.plan);
			}
			case 'index_projector': {
				if (!ctx.plan) throw new Error('index_projector needs a computed plan');
				return projectIndexes(ctx.plan);
			}
			default:
				throw new Error(`agent ${agent.name} has no deterministic implementation`);
		}
	}

	async #inferenceAgent(
		ctx: RunContext,
		agent: NetworkDefinition['agents'][number],
		content: string,
		slot: InferenceConfig
	): Promise<unknown> {
		const limits = this.#network.limits;
		const tools = this.#chatTools(agent);
		const messages: ChatMessage[] = [
			{ role: 'system', content: systemPrompt(agent) },
			{ role: 'user', content }
		];

		for (let turn = 0; turn < limits.max_turns; turn++) {
			const result = await streamChat(slot, messages, tools, { signal: ctx.signal });
			this.#metrics.record('llm_ttft_ms', result.ttftMs);
			this.#metrics.record('llm_stream_duration_ms', result.streamMs);
			this.#metrics.record('proxy_sse_chunks', result.chunkCount);
			this.#metrics.record('proxy_bytes_transferred', result.bytesTransferred);

			if (result.toolCalls.length === 0) {
				const output = parseJsonAnswer(result.text);
				if (output !== null) return output;
				messages.push(
					{ role: 'assistant', content: result.text },
					{
						role: 'user',
						content: 'Reply with only the JSON object that matches your output schema. No prose.'
					}
				);
				continue;
			}

			messages.push({ role: 'assistant', content: result.text, tool_calls: result.toolCalls });
			for (const call of result.toolCalls) {
				const payload = await this.#executeTool(ctx, agent, call);
				messages.push({ role: 'tool', tool_call_id: call.id, content: JSON.stringify(payload) });
			}
		}
		throw new Error(`${agent.name} exceeded max_turns (${limits.max_turns})`);
	}

	async #executeTool(
		ctx: RunContext,
		agent: NetworkDefinition['agents'][number],
		call: ToolCall
	): Promise<unknown> {
		const args = parseArguments(call.function.arguments);

		if (call.function.name === 'run_cost_model') {
			if (!agent.tools.includes('run_cost_model')) {
				throw new Error(`${agent.name} is not allowed to call run_cost_model`);
			}
			return this.#costModel(ctx, args.params);
		}

		const prefix = 'delegate_to_';
		if (call.function.name.startsWith(prefix)) {
			const target = call.function.name.slice(prefix.length);
			if (!agent.allow_delegation.includes(target)) {
				throw new Error(`${agent.name} may not delegate to ${target}`);
			}
			const limits = this.#network.limits;
			if (ctx.depth + 1 > limits.max_delegation_depth) {
				throw new Error(`max_delegation_depth (${limits.max_delegation_depth}) reached`);
			}
			const targetAgent = this.#agent(target);
			const problems = validateAgainst(targetAgent.input_schema, args);
			if (problems.length > 0) {
				throw new Error(`delegation to ${target} rejected: ${problems.join('; ')}`);
			}
			ctx.depth++;
			try {
				return await this.#runAgent(ctx, targetAgent, JSON.stringify(args));
			} finally {
				ctx.depth--;
			}
		}

		throw new Error(`${agent.name} called an unknown tool: ${call.function.name}`);
	}

	/** One validated local site action: the only place the Wasm module is called. */
	async #costModel(ctx: RunContext, params: unknown): Promise<PlanResult> {
		const tool = this.#network.tools.find((candidate) => candidate.name === 'run_cost_model');
		if (!tool) throw new Error('network declares no run_cost_model tool');

		// Compile the SQL to a PlanSpec first, so the estimator never sees raw
		// text and a syntax error is reported before any cost is computed.
		const catalog = (params as { catalog?: unknown })?.catalog;
		const sql = (params as { sql?: unknown })?.sql;
		let query: unknown;
		if (typeof sql === 'string' && sql.trim() !== '') {
			const compiled = await this.#actions.call<unknown>('compileSql', { sql, catalog }, ctx.signal);
			query = compiled.result;
		} else if ((params as { query?: unknown })?.query !== undefined) {
			query = (params as { query?: unknown }).query;
		}

		const envelopeParams = { ...(params as Record<string, unknown>), query };
		// Drop the raw sql so the estimator receives the lowered spec only.
		delete (envelopeParams as Record<string, unknown>).sql;

		const envelope = { id: `call_${ctx.toolCalls + 1}`, method: 'computePlan', params: envelopeParams };
		const validationStarted = performance.now();
		const problems = validateAgainst(tool.input_schema, envelope);
		this.#metrics.record('tool_validation_duration_ms', performance.now() - validationStarted);
		if (problems.length > 0) {
			throw new Error(`run_cost_model arguments rejected before execution: ${problems.join('; ')}`);
		}

		ctx.toolCalls++;
		const call = await this.#actions.call<PlanResult>('computePlan', envelopeParams, ctx.signal);

		this.#metrics.record('wasm_exec_duration_ms', call.meta.wasm_exec_duration_ms);
		this.#metrics.record('wasm_linear_memory_pages', call.meta.wasm_linear_memory_pages);
		this.#metrics.record('wasm_heap_alloc_bytes', call.meta.wasm_heap_alloc_bytes);
		this.#metrics.record('wasm_gc_pause_ms', call.meta.wasm_gc_pause_ms);
		this.#metrics.record('wasm_cold_boot_ms', call.meta.wasm_cold_boot_ms);
		this.#metrics.record('wasm_parse_lower_ms', call.meta.wasm_parse_lower_ms);
		this.#metrics.record('wasm_cost_solve_ms', call.meta.wasm_cost_solve_ms);
		this.#metrics.record('go_heap_inuse_bytes', call.meta.go_heap_inuse_bytes);
		this.#metrics.record('go_gc_cycles', call.meta.go_gc_cycles);
		this.#metrics.record('go_goroutines', call.meta.go_goroutines);
		this.#metrics.record('js_wasm_bridge_overhead_ms', call.bridgeOverheadMs);
		this.#metrics.record('worker_ipc_bytes_in', call.ipcBytesIn);
		this.#metrics.record('worker_ipc_bytes_out', call.ipcBytesOut);

		if (!call.result || typeof call.result !== 'object') {
			throw new Error('run_cost_model returned no result');
		}
		// Both paths converge here: the deterministic orchestrator and a model
		// that requested the tool. Recording it in one place is why run() can
		// require a plan without caring which mode produced it.
		ctx.plan = call.result;
		return call.result;
	}

	async #rescoreProjection(
		ctx: RunContext,
		projection: RunResult['projection']
	): Promise<{ plan: PlanResult; projection: RunResult['projection'] }> {
		const candidates = (projection.recommended_indexes ?? [])
			.filter((idx): idx is Record<string, unknown> => typeof idx === 'object' && idx !== null)
			.map((idx) => ({
				name: String(idx.name ?? 'idx_candidate'),
				table: String(idx.table ?? ctx.plan?.spec.table ?? ''),
				columns: Array.isArray(idx.columns) ? idx.columns.map(String).filter(Boolean) : [],
				...(idx.unique === true ? { unique: true } : {})
			}))
			.filter((idx) => idx.table && idx.columns.length > 0);

		if (candidates.length === 0) {
			return { plan: ctx.plan as PlanResult, projection: { ...projection, recommended_indexes: [], delta_percent: 0, export_sql: '' } };
		}

		const scored = await this.#costModel(ctx, {
			catalog: ctx.input.catalog,
			query: ctx.plan?.spec,
			candidates
		});
		const rationaleByKey = new Map<string, string>();
		for (const idx of projection.recommended_indexes ?? []) {
			const rec = idx as Record<string, unknown>;
			const key = `${String(rec.table ?? '')}|${(Array.isArray(rec.columns) ? rec.columns : []).map(String).join(',')}`;
			if (typeof rec.rationale === 'string' && rec.rationale) rationaleByKey.set(key, rec.rationale);
		}
		const recommended = (scored.recommended ?? []).map((idx) => {
			const key = `${idx.table}|${idx.columns.join(',')}`;
			return { ...idx, rationale: rationaleByKey.get(key) ?? `Covers ${idx.columns.join(', ')} for the scored predicate/join path.` };
		});
		const rescoredProjection = projectIndexes(scored);
		// preserve any LLM rationale on accepted recs
		if (Array.isArray(rescoredProjection.recommended_indexes)) {
			rescoredProjection.recommended_indexes = rescoredProjection.recommended_indexes.map((idx) => {
				const key = `${String(idx.table ?? '')}|${(Array.isArray(idx.columns) ? idx.columns : []).map(String).join(',')}`;
				const r = rationaleByKey.get(key);
				return r ? { ...idx, rationale: r } : idx;
			});
		}
		return {
			plan: scored,
			projection: {
				...projection,
				...rescoredProjection,
				recommended_indexes: rescoredProjection.recommended_indexes,
				delta_percent: Number(scored.deltaPercent.toFixed(2)),
				export_sql: scored.exportSql ?? ''
			}
		};
	}

	#finalizeSummary(
		plan: PlanResult,
		bottleneck: RunResult['bottleneck'],
		projection: RunResult['projection'],
		orchestratorOutput: unknown
	): RunResult['summary'] {
		const base = composeSummary(plan, bottleneck, projection);
		if (!orchestratorOutput || typeof orchestratorOutput !== 'object') return base;
		const out = orchestratorOutput as Partial<OrchestratorResult>;
		const uniq = (arr: string[]): string[] => [...new Set(arr.map((s) => s.trim()).filter(Boolean))];
		const asStringArray = (v: unknown): string[] =>
			uniq(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);
		const asObjArray = (v: unknown): Array<Record<string, unknown>> =>
			Array.isArray(v) ? v.filter((x): x is Record<string, unknown> => !!x && typeof x === 'object' && !Array.isArray(x)) : [];
		const tradeoffs = asStringArray(out.tradeoffs);
		const steps = asStringArray(out.verification_steps);
		const accepted = asObjArray(out.accepted_candidates);
		const rejected = asObjArray(out.rejected_candidates);
		const dbaRequired = out.dba_audit_required === true || base.dba_audit_required === true;
		const dbaReason = (typeof out.dba_audit_reason === 'string' && out.dba_audit_reason) ? out.dba_audit_reason : base.dba_audit_reason;
		return {
			plan_summary: typeof out.plan_summary === 'string' && out.plan_summary ? out.plan_summary : base.plan_summary,
			recommendations: asStringArray(out.recommendations).length > 0 ? asStringArray(out.recommendations) : base.recommendations,
			export_sql: projection.export_sql ?? base.export_sql,
			executive_diagnosis: typeof out.executive_diagnosis === 'string' && out.executive_diagnosis ? out.executive_diagnosis : base.executive_diagnosis,
			tradeoffs: tradeoffs.length > 0 ? tradeoffs : base.tradeoffs,
			verification_steps: steps.length > 0 ? steps : base.verification_steps,
			...(dbaRequired ? { dba_audit_required: true, dba_audit_reason: dbaReason } : {}),
			accepted_candidates: accepted.length > 0 ? accepted : base.accepted_candidates,
			rejected_candidates: rejected.length > 0 ? rejected : base.rejected_candidates,
			steps: asStringArray(out.steps).length > 0 ? asStringArray(out.steps) : base.steps
		};
	}

	#chatTools(agent: NetworkDefinition['agents'][number]): ChatTool[] {
		const tools: ChatTool[] = [];
		for (const name of agent.tools) {
			const tool = this.#network.tools.find((candidate) => candidate.name === name);
			if (!tool) continue;
			tools.push({
				type: 'function',
				function: { name, description: tool.description, parameters: tool.input_schema }
			});
		}
		for (const target of agent.allow_delegation) {
			const agentTarget = this.#agent(target);
			tools.push({
				type: 'function',
				function: {
					name: `delegate_to_${target}`,
					description: `Delegate to ${target}: ${agentTarget.instructions.slice(0, 180)}`,
					parameters: agentTarget.input_schema
				}
			});
		}
		return tools;
	}

	/**
	 * Same-origin demo answer, used only when the peer host never opened a
	 * connection. It is a GET of the published manifest: nothing is written, and
	 * the result is labelled demo_fallback so the UI cannot pass it off as the
	 * real peer.
	 */
	async #readDemoPeer(url: string): Promise<PeerResult> {
		try {
			const response = await fetch(url, { headers: { Accept: 'application/json' } });
			if (!response.ok) return { outcome: 'unreachable', source: 'demo_fallback', detail: `${response.status}` };
			const body = (await response.json()) as {
				network?: { id?: string };
				sly_data?: { accepts?: string[] };
				policy?: unknown;
			};
			return {
				outcome: 'answered',
				source: 'demo_fallback',
				body: { peer: body.network?.id ?? 'unknown', accepts: body.sly_data?.accepts ?? [], policy: body.policy }
			};
		} catch (error) {
			return {
				outcome: 'unreachable',
				source: 'demo_fallback',
				detail: error instanceof Error ? error.message : String(error)
			};
		}
	}

	#agent(name: string): NetworkDefinition['agents'][number] {
		const agent = this.#network.agents.find((candidate) => candidate.name === name);
		if (!agent) throw new Error(`network declares no agent named ${name}`);
		return agent;
	}
}

export function detectBottleneck(plan: PlanResult): BottleneckResult {
	const joins = plan.spec.joins?.length ?? 0;
	const antiPatterns: string[] = [];
	if (plan.before.root.op === 'SeqScan') antiPatterns.push('full table scan risk');
	if (joins > 0 && plan.before.root.op === 'NestedLoop') antiPatterns.push('nested loop join on multi-table query');
	if ((plan.recommended?.length ?? 0) > 0) antiPatterns.push('missing index on filtered/joined columns');

	const selectivity = plan.spec.selectivity ?? 1;
	const share = plan.before.total > 0 ? (plan.before.root.cost / plan.before.total) * 100 : 0;
	// The ordered trail behind the verdict: deterministic runs show their work,
	// and an LLM run is asked for the same field by its output schema.
	const steps = [
		`Read the Wasm plan: ${plan.before.root.op} on ${plan.spec.table}, total cost ${plan.before.total.toFixed(0)} over ${plan.before.root.pages.toFixed(0)} pages.`,
		`Ranked the nodes by cost: ${plan.before.root.op} holds ${share.toFixed(1)}% of the total (${plan.before.root.cost.toFixed(0)}).`,
		plan.spec.filterColumn
			? `Inspected the predicate: ${plan.spec.filterColumn} with selectivity ${fmtNum(selectivity)}, so ${selectivity < 0.01 ? 'an index probe should beat the scan' : 'a scan may still be the cheaper path'}.`
			: 'Inspected the predicate: no equality filter, so no index can narrow the read set.',
		joins > 0
			? `Inspected the join path: ${joins} join(s) driven by ${plan.before.root.op}, which multiplies inner-loop work.`
			: `Inspected the join path: single-table query on ${plan.spec.table}.`
	];

	if ((plan.recommended?.length ?? 0) > 0 && plan.deltaPercent > 0) {
		return {
			bottleneck: 'missing_index',
			detail: `${plan.recommended!.length} index candidate(s) cut estimated cost by ${plan.deltaPercent.toFixed(1)}% (${plan.before.total.toFixed(0)} → ${plan.after.total.toFixed(0)}).`,
			root_cause: `The planner selected ${plan.before.root.op} because no supporting index covers the filter/join predicate, forcing unnecessary page reads.`,
			join_and_filter_analysis: `Query touches ${plan.spec.table}${joins ? ` with ${joins} join(s)` : ''}${plan.spec.filterColumn ? `, filtered by ${plan.spec.filterColumn}` : ''}; selectivity ${fmtNum(selectivity)}.`,
			anti_patterns: antiPatterns,
			steps: [
				...steps,
				`Conclusion: missing_index — the solver scored ${plan.candidates?.length ?? plan.recommended!.length} candidate(s); the best reaches ${plan.after.total.toFixed(0)} cost, ${plan.deltaPercent.toFixed(1)}% below the baseline.`
			]
		};
	}
	if (joins > 0 && plan.before.root.op === 'NestedLoop') {
		return {
			bottleneck: 'join_strategy',
			detail: `Nested loop over ${joins} join(s) costs ${plan.before.total.toFixed(0)}; no single-column index candidate beat it.`,
			root_cause: 'Join cost dominates because the current access path evaluates joined rows with a nested-loop strategy.',
			join_and_filter_analysis: `${joins} join(s) on ${plan.spec.table}; join/filter selectivity drives row amplification in the inner loop.`,
			anti_patterns: antiPatterns,
			steps: [...steps, 'Conclusion: join_strategy — no index candidate beat the nested loop, so the join order/path itself is the lever.']
		};
	}
	if (plan.before.root.op === 'SeqScan') {
		return {
			bottleneck: 'seq_scan',
			detail: `Sequential scan over ${plan.before.root.pages.toFixed(0)} pages costs ${plan.before.total.toFixed(0)}; no candidate index improved it.`,
			root_cause: 'The query reads pages sequentially because no selective index path was cheaper for the current predicate.',
			join_and_filter_analysis: `Single-table scan on ${plan.spec.table}${plan.spec.filterColumn ? ` with filter ${plan.spec.filterColumn}` : ''}.`,
			anti_patterns: antiPatterns,
			steps: [...steps, 'Conclusion: seq_scan — the predicate is not selective enough for any candidate index to pay for itself.']
		};
	}
	return {
		bottleneck: 'none',
		detail: `The best access path is already ${plan.before.root.op}${plan.before.root.index ? ` on ${plan.before.root.index}` : ''}.`,
		root_cause: 'Current access path is already the cheapest path evaluated by the deterministic cost model.',
		join_and_filter_analysis: `No dominant join/filter bottleneck detected for ${plan.spec.table}.`,
		anti_patterns: antiPatterns,
		steps: [...steps, 'Conclusion: none — the cheapest path already wins, so the recommendation is to leave the plan alone.']
	};
}

export function projectIndexes(plan: PlanResult): ProjectionResult {
	const candidates = plan.candidates ?? [];
	const evaluated = candidates.map((c) => {
		const rejected = c.costReductionPct < 5 || c.writeOverheadPct > 15;
		return {
			ddl: c.ddl,
			status: rejected ? 'Rejected' : 'Accepted',
			reason: rejected
				? (c.writeOverheadPct > 15
					? `High write penalty (+${c.writeOverheadPct.toFixed(1)}%) outweighs benefit.`
					: `Minimal read gain (${c.costReductionPct.toFixed(1)}%); not worth index maintenance.`)
				: `Read gain ${c.costReductionPct.toFixed(1)}% with acceptable write penalty (+${c.writeOverheadPct.toFixed(1)}%).`,
			projectedCost: c.projectedCost,
			costReductionPct: c.costReductionPct,
			estimatedSizeKb: c.estimatedSizeKb,
			writeOverheadPct: c.writeOverheadPct,
			index: c.index
		};
	});
	const accepted = evaluated.filter((c) => c.status === 'Accepted');
	const recs = (accepted.length > 0 ? accepted : evaluated.filter((c) => c.status !== 'Rejected')).map((c) => {
		const idx = c.index as { name: string; table: string; columns: string[]; unique?: boolean };
		return {
			...idx,
			rationale: `Columns ordered for the observed filter/join predicate on ${idx.table} (${idx.columns.join(', ')}); ${c.reason}`
		};
	});
	// Fallback to legacy recommended when no candidates were produced.
	const legacy = (plan.recommended ?? []).map((idx) => ({
		...idx,
		rationale:
			(idx as { rationale?: string }).rationale ??
			`Columns ordered for the observed filter/join predicate on ${idx.table} (${idx.columns.join(', ')}).`
	}));
	const finalRecs = recs.length > 0 ? recs : legacy;
	const fmtKb = (kb: number) => (kb >= 1024 ? `${(kb / 1024).toFixed(1)} MB` : `${kb.toFixed(1)} KB`);
	const steps =
		candidates.length === 0
			? ['The solver produced no index candidate, so the current plan is kept as-is.']
			: [
					`Enumerated ${candidates.length} candidate(s) from the Wasm solver: ${candidates.map((c) => c.index.name).join(', ')}.`,
					...evaluated.map(
						(c) =>
							`${String((c.index as { name?: string }).name ?? 'candidate')}: ${Number(c.costReductionPct).toFixed(1)}% cheaper, ${fmtKb(Number(c.estimatedSizeKb))} of index, +${Number(c.writeOverheadPct).toFixed(1)}% write → ${String(c.status)}.`
					),
					`Applied the acceptance policy (read gain ≥ 5%, write penalty ≤ 15%): accepted ${accepted.length}, rejected ${evaluated.length - accepted.length}.`
				];
	const projection: ProjectionResult = {
		recommended_indexes: finalRecs,
		delta_percent: Number(plan.deltaPercent.toFixed(2)),
		export_sql: plan.exportSql ?? '',
		write_overhead_tradeoff:
			finalRecs.length > 0
				? `Each added index increases INSERT/UPDATE/DELETE maintenance on ${plan.spec.table}; keep only indexes justified by read-cost reduction.`
				: 'No index change recommended; write overhead unchanged.',
		candidates_evaluated: evaluated,
		steps
	};
	return projection;
}

export function composeSummary(
	plan: PlanResult,
	bottleneck: unknown,
	projection: unknown
): OrchestratorResult {
	const detected = bottleneck as Partial<BottleneckResult>;
	const projected = projection as Partial<ProjectionResult>;
	const evaluated = (projected.candidates_evaluated ?? []) as Array<Record<string, unknown>>;
	const accepted = evaluated.filter((c) => c.status === 'Accepted');
	const rejected = evaluated.filter((c) => c.status === 'Rejected');
	const recommendations: string[] = [];
	if (detected.detail) recommendations.push(`Bottleneck (${detected.bottleneck ?? 'unknown'}): ${detected.detail}`);
	if (accepted.length > 0) {
		recommendations.push(`Accepted ${accepted.length} candidate(s) after Wasm cost verification.`);
	}
	if (rejected.length > 0) {
		recommendations.push(`Rejected ${rejected.length} candidate(s) due to write penalty/minimal gain.`);
	}
	if ((projected.recommended_indexes?.length ?? 0) > 0 && accepted.length === 0) {
		recommendations.push(
			`Apply ${projected.recommended_indexes!.length} index candidate(s) for a ${(projected.delta_percent ?? 0).toFixed(1)}% estimated cost reduction.`
		);
	}
	if (projected.write_overhead_tradeoff) recommendations.push(`Write trade-off: ${projected.write_overhead_tradeoff}`);

	const dbaHits = evaluated.filter((c) => {
		const sizeKb = Number(c.estimatedSizeKb ?? 0);
		const write = Number(c.writeOverheadPct ?? 0);
		return c.status === 'Accepted' && (sizeKb > 200 * 1024 || write > 15);
	});
	const dba_audit_required = dbaHits.length > 0;
	const dba_audit_reason = dba_audit_required
		? `Accepted candidate exceeds DBA threshold: ${dbaHits.map((c) => `${String((c.index as any)?.name ?? 'index')} (${(Number(c.estimatedSizeKb ?? 0) / 1024).toFixed(1)} MB, +${Number(c.writeOverheadPct ?? 0).toFixed(1)}% write)`).join('; ')}.`
		: undefined;

	const maxWrite = evaluated.reduce((max, c) => Math.max(max, Number(c.writeOverheadPct ?? 0)), 0);
	const steps = [
		`Started from the plan_detector verdict: ${detected.bottleneck ?? 'unknown'} — ${detected.detail ?? 'no detail recorded'}.`,
		`Checked the index_projector result: ${evaluated.length} candidate(s) scored by Wasm, ${accepted.length} accepted and ${rejected.length} rejected.`,
		`Compared trade-offs: cost ${plan.before.total.toFixed(0)} → ${plan.after.total.toFixed(0)} (${plan.deltaPercent.toFixed(1)}% cheaper) against a worst-case write penalty of +${maxWrite.toFixed(1)}%.`,
		dba_audit_required
			? `Escalation required: ${dba_audit_reason}`
			: 'No escalation: every accepted candidate stays under 200 MB and a 15% write penalty.',
		'Emitted EXPLAIN (ANALYZE, BUFFERS) steps so the estimate is confirmed against real statistics.'
	];

	return {
		plan_summary: `${plan.before.root.op} on ${plan.spec.table} (${plan.before.total.toFixed(0)}) → ${plan.after.root.op} (${plan.after.total.toFixed(0)}).`,
		recommendations,
		export_sql: projected.export_sql ?? plan.exportSql ?? '',
		executive_diagnosis:
			(detected.root_cause ? `${detected.root_cause} ` : '') +
			`Deterministic Wasm scoring estimates ${plan.before.total.toFixed(0)} → ${plan.after.total.toFixed(0)} (${plan.deltaPercent.toFixed(1)}% change).`,
		tradeoffs: projected.write_overhead_tradeoff ? [projected.write_overhead_tradeoff] : ['No structural trade-off; existing plan retained.'],
		verification_steps: [
			`Run EXPLAIN (ANALYZE, BUFFERS) on the target query before and after applying DDL.`,
			`Validate index impact on representative write workload (INSERT/UPDATE/DELETE throughput).`,
			`Confirm row estimates and selectivity against production statistics.`
		],
		...(dba_audit_required ? { dba_audit_required, dba_audit_reason } : {}),
		accepted_candidates: accepted,
		rejected_candidates: rejected,
		steps
	};
}

function systemPrompt(agent: NetworkDefinition['agents'][number]): string {
	return [
		agent.instructions,
		'Respond with a single JSON object and nothing else. It must validate against this JSON Schema:',
		JSON.stringify(agent.output_schema),
		'Use the provided tools for every cost number. Never invent plan costs.'
	].join('\n');
}

function parseArguments(raw: string): Record<string, unknown> {
	try {
		const parsed = JSON.parse(raw || '{}');
		return typeof parsed === 'object' && parsed !== null ? (parsed as Record<string, unknown>) : {};
	} catch {
		throw new Error('tool arguments were not valid JSON');
	}
}

function runMode(trace: TraceStep[]): RuntimeMode {
	if (trace.length === 0) return 'deterministic';
	const inference = trace.some((step) => step.mode === 'inference');
	const deterministic = trace.some((step) => step.mode === 'deterministic');
	if (inference && deterministic) return 'mixed';
	return inference ? 'inference' : 'deterministic';
}

function summarise(output: unknown): string {
	const text = JSON.stringify(output);
	return text.length > 160 ? `${text.slice(0, 157)}...` : text;
}

function fmtNum(n: number): string {
	if (!Number.isFinite(n)) return String(n);
	if (Number.isInteger(n)) return String(n);
	const abs = Math.abs(n);
	if (abs !== 0 && (abs < 0.001 || abs >= 1_000_000)) return n.toExponential(2);
	return Number(n.toFixed(4)).toString();
}

function isAbortError(error: unknown): boolean {
	return (
		(error instanceof DOMException && error.name === 'AbortError') ||
		(error instanceof Error && (error.name === 'AbortError' || error.name === 'SupersededError'))
	);
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}
