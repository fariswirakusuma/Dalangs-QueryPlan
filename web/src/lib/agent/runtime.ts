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

import type { JsonSchema, NetworkDefinition } from '#lib/contracts/network';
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
import { validateAgainst, validateNetwork } from './validator';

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
	'js_wasm_bridge_overhead_ms',
	'os_logical_cores',
	'js_heap_limit_bytes',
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
}

export interface RunResult {
	mode: RuntimeMode;
	plan: PlanResult;
	bottleneck: { bottleneck: string; detail: string };
	projection: { recommended_indexes: unknown[]; delta_percent: number; export_sql: string };
	summary: { plan_summary: string; recommendations: string[]; export_sql: string };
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
			const plan = ctx.plan;

			const bottleneck = ctx.agentOutputs.get('plan_detector') ?? detectBottleneck(plan);
			const projection = ctx.agentOutputs.get('index_projector') ?? projectIndexes(plan);
			const summary =
				ctx.agentOutputs.get('query_orchestrator') ?? composeSummary(plan, bottleneck, projection);

			this.#metrics.record('operation_outcome_status', 'success');
			const ms = performance.now() - started;
			return {
				mode: runMode(ctx.trace),
				plan,
				bottleneck: bottleneck as RunResult['bottleneck'],
				projection: projection as RunResult['projection'],
				summary: summary as RunResult['summary'],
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
	 * contract does not allow to cross.
	 */
	async callPeer(input: { query: string; planSummary: string; preset?: string }): Promise<PeerResult> {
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

		const sly = SlyData.fromNetwork(this.#network.sly_data.fields);
		sly.put('query_text', input.query);
		sly.put('plan_summary', input.planSummary);
		const exported = sly.exportForPeer();
		this.#metrics.record('sly_data_filtered_fields_count', exported.filtered);

		const direct = await this.#attemptPeer(peer.manifest, peer.agent, exported.data);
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

	/** OS/browser facts that never change mid-run, recorded once per run. */
	#recordEnvironment(): void {
		const cores = (navigator as Navigator & { hardwareConcurrency?: number }).hardwareConcurrency;
		if (typeof cores === 'number') this.#metrics.record('os_logical_cores', cores);
		const limit = (performance as Performance & { memory?: { jsHeapSizeLimit: number } }).memory?.jsHeapSizeLimit;
		if (typeof limit === 'number') this.#metrics.record('js_heap_limit_bytes', limit);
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
			summary: summarise(output)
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

export function detectBottleneck(plan: PlanResult): { bottleneck: string; detail: string } {
	const joins = plan.spec.joins?.length ?? 0;
	if ((plan.recommended?.length ?? 0) > 0 && plan.deltaPercent > 0) {
		return {
			bottleneck: 'missing_index',
			detail: `${plan.recommended!.length} index candidate(s) cut estimated cost by ${plan.deltaPercent.toFixed(1)}% (${plan.before.total.toFixed(0)} → ${plan.after.total.toFixed(0)}).`
		};
	}
	if (joins > 0 && plan.before.root.op === 'NestedLoop') {
		return {
			bottleneck: 'join_strategy',
			detail: `Nested loop over ${joins} join(s) costs ${plan.before.total.toFixed(0)}; no single-column index candidate beat it.`
		};
	}
	if (plan.before.root.op === 'SeqScan') {
		return {
			bottleneck: 'seq_scan',
			detail: `Sequential scan over ${plan.before.root.pages.toFixed(0)} pages costs ${plan.before.total.toFixed(0)}; no candidate index improved it.`
		};
	}
	return {
		bottleneck: 'none',
		detail: `The best access path is already ${plan.before.root.op}${plan.before.root.index ? ` on ${plan.before.root.index}` : ''}.`
	};
}

export function projectIndexes(plan: PlanResult): {
	recommended_indexes: unknown[];
	delta_percent: number;
	export_sql: string;
} {
	return {
		recommended_indexes: plan.recommended ?? [],
		delta_percent: Number(plan.deltaPercent.toFixed(2)),
		export_sql: plan.exportSql ?? ''
	};
}

export function composeSummary(
	plan: PlanResult,
	bottleneck: unknown,
	projection: unknown
): { plan_summary: string; recommendations: string[]; export_sql: string } {
	const detected = bottleneck as { bottleneck?: string; detail?: string };
	const projected = projection as { delta_percent?: number; export_sql?: string; recommended_indexes?: unknown[] };
	const recommendations: string[] = [];
	if (detected.detail) recommendations.push(`Bottleneck (${detected.bottleneck ?? 'unknown'}): ${detected.detail}`);
	if ((projected.recommended_indexes?.length ?? 0) > 0) {
		recommendations.push(
			`Apply ${projected.recommended_indexes!.length} index candidate(s) for a ${(projected.delta_percent ?? 0).toFixed(1)}% estimated cost reduction.`
		);
	}
	return {
		plan_summary: `${plan.before.root.op} on ${plan.spec.table} (${plan.before.total.toFixed(0)}) → ${plan.after.root.op} (${plan.after.total.toFixed(0)}).`,
		recommendations,
		export_sql: projected.export_sql ?? plan.exportSql ?? ''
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

function isAbortError(error: unknown): boolean {
	return (
		(error instanceof DOMException && error.name === 'AbortError') ||
		(error instanceof Error && (error.name === 'AbortError' || error.name === 'SupersededError'))
	);
}
