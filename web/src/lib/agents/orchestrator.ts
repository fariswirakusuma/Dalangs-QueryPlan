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

import type { NetworkDefinition, NetworkLimits } from '#lib/types/agent';
import type { Catalog } from '#lib/types/catalog';
import type { PlanResult, PlanSummary } from '#lib/types/plan';
import type { MetricsSink } from '#lib/types/telemetry';
import type { WasmCall } from '../wasm/workerClient';
import {
	endpointLabel,
	InferenceError,
	parseJsonAnswer,
	streamChat,
	endpointOrigin,
	type ChatMessage,
	type ChatTool,
	type InferenceConfig,
	type StreamResult,
	type ToolCall
} from './inference';
import { parseJsonLoose } from './jsonRepair';
import type { McpCallResult } from '#lib/mcp/client';
import type { ConsentGate } from './consentGuard';
import { composeSummary, detectBottleneck, projectIndexes } from './wasmVerifierTool';
import { isAbort } from './errors';
import { PeerClient } from './peerClient';
import type { PeerResult } from './peerUrl';
import { clampLimits, LIMIT_CEILINGS, validateAgainst, validateNetwork } from './validator';
import { normalizeAgentOutput } from './outputNormalizer';

export type { PeerOutcome, PeerResult } from './peerUrl';

/** Two-phase stream bound: slow first byte, then a tight stall detector. */
const INFERENCE_TTFT_MS = 30_000;
const INFERENCE_IDLE_MS = 10_000;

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
	/** analyzeBatch top_k_summaries: the only plan data the front agent sees. */
	planSummary?: PlanSummary[];
}

/** Mode of a single agent invocation. */
export type StepMode = 'inference' | 'deterministic';
/** Mode of the whole run: 'mixed' when agents used different slots. */
export type RuntimeMode = StepMode | 'mixed';

/** One dispatch an agent made during its step, for the observable-execution trace. */
export type ToolOutcome = 'success' | 'failed' | 'refused' | 'unknown_outcome' | 'cancelled';

export interface ToolCallTrace {
	name: string;
	outcome: ToolOutcome;
	/** Wall time of the dispatch, in milliseconds. */
	ms: number;
	/** Short credential-free label: method name, MCP origin, or peer id. */
	detail?: string;
}

export interface TraceStep {
	agent: string;
	role: string;
	depth: number;
	mode: StepMode;
	ms: number;
	summary: string;
	output: unknown;
	/** Tool dispatches this agent made; a delegation is its own step, not a row. */
	tools?: ToolCallTrace[];
	/** The slot this step attempted, so the card can show which model ran it. */
	model?: string;
	endpoint?: string;
	provider?: 'router' | 'byok';
	/** Set when the model step failed and the local path produced the output. */
	error?: string;
	/** The model id the slot asked for (empty means proxy default). */
	requestedModel?: string;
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
	/**
	 * Set when a model call failed and the run continued on the local path.
	 * The UI must show this instead of presenting the result as LLM output.
	 */
	fallbackReason?: string;
}


export interface AgentProgress {
	agent: string;
	/** `fallback` means the model step failed and the local path answered. */
	status: 'active' | 'done' | 'failed' | 'fallback';
}

/** One MCP tool exposed to the model, namespaced by its server. */
export interface McpAgentTool {
	functionName: string;
	server: string;
	tool: string;
	description?: string;
	inputSchema: Record<string, unknown>;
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
	/** Hard wall-clock ceiling for one run; defaults to ten minutes. */
	maxRunMs?: number;
	/** Discovered MCP tools, already namespaced for model function calls. */
	mcpTools?: McpAgentTool[];
	/** Consent-gated MCP dispatcher supplied by the session. */
	callMcp?: (server: string, tool: string, args: unknown) => Promise<McpCallResult>;
	/** Fired as each agent starts and finishes, for the pipeline indicator. */
	onProgress?: (event: AgentProgress) => void;
	/** Fired with each destination origin the run actually contacts. */
	onContact?: (origin: string, purpose: string) => void;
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
	/** Agents on the current delegation stack (A -> B -> C), not the run history. */
	active: string[];
	/** Tool rows for the step currently running; null outside an agent step. */
	toolBuffer: ToolCallTrace[] | null;
	plan?: PlanResult;
	agentOutputs: Map<string, unknown>;
	/** First model failure, kept verbatim so the UI can report it. */
	inferenceError?: string;
	/**
	 * Set on a transport failure (HTTP status, timeout, unreachable endpoint).
	 * Further model calls would fail the same way, so the rest of the run uses
	 * the local path instead of spending another deadline per agent.
	 */
	modelUnavailable?: string;
	/** Summed streaming metrics across every model turn. */
	llm?: { ttftMs: number; streamMs: number; chunks: number; bytes: number };
	/** Concrete model the proxy resolved, per agent. */
	resolvedModels: Map<string, string>;
}


export class AgentRuntime {
	#network: NetworkDefinition;
	#actions: ActionClient;
	#metrics: MetricsSink;
	#consent: ConsentGate;
	#inference: InferenceConfig | null;
	#agentInference: Record<string, InferenceConfig>;
	#peers: PeerClient;
	#onProgress?: (event: AgentProgress) => void;
	#controller: AbortController | null = null;
	#limits: NetworkLimits;
	#maxRunMs: number;
	#mcpTools: McpAgentTool[];
	#callMcp?: (server: string, tool: string, args: unknown) => Promise<McpCallResult>;
	#onContact?: (origin: string, purpose: string) => void;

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
		// A network may publish any number; the runtime maximum always wins.
		this.#limits = clampLimits(options.network.limits);
		this.#maxRunMs = Math.min(options.maxRunMs ?? this.#limits.max_run_ms, LIMIT_CEILINGS.max_run_ms);
		this.#mcpTools = options.mcpTools ?? [];
		this.#callMcp = options.callMcp;
		this.#onProgress = options.onProgress;
		this.#onContact = options.onContact;
		this.#peers = new PeerClient({
			network: this.#network,
			consent: this.#consent,
			metrics: this.#metrics,
			inference: this.#inference,
			agentInference: this.#agentInference,
			fallback: options.peerFallback,
			timeoutMs: options.peerTimeoutMs,
			onContact: this.#onContact
		});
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
		// Keep #controller set until run() unwinds: clearing it here would let a
		// new run start while the old one is still finishing its finally block.
		this.#controller?.abort('cancelled by the visitor');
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
		let deadlineHit = false;
		const deadline =
			this.#maxRunMs > 0
				? setTimeout(() => {
						deadlineHit = true;
						controller.abort('max_run_ms reached');
					}, this.#maxRunMs)
				: undefined;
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
			active: [],
			toolBuffer: null,
			agentOutputs: new Map(),
			resolvedModels: new Map()
		};

		try {
			// The front agent reasons over the batch summaries, never the raw
			// query or catalog; without a batch it gets the query back.
			const frontPayload = input.planSummary?.length
				? { plan_summary: input.planSummary }
				: { query: input.query };
			await this.#runAgent(ctx, front, JSON.stringify(frontPayload));
			if (!ctx.plan) {
				// A model that answered without asking for the tool still gets a
				// plan: the host computes it, so the specialists can run and the
				// run completes. The missing tool call is reported, not hidden.
				ctx.inferenceError ??= `${front.name} answered without calling run_cost_model; the Wasm baseline was used`;
				ctx.plan = await this.#costModel(ctx, {}, front.name);
			}
			let plan = ctx.plan;

			// Every run reaches all three agents. A front agent that answered
			// without delegating used to leave the specialists unrun, so the panel
			// showed index_projector gray with nothing to explain it.
			const bottleneck = (await this.#ensureAgent(ctx, 'plan_detector', { plan })) as RunResult['bottleneck'];
			let projection = (await this.#ensureAgent(ctx, 'index_projector', { query: input.query })) as RunResult['projection'];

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
				metrics: { invocations: ctx.invocations, toolCalls: ctx.toolCalls, depth: ctx.maxDepth, ms },
				...(ctx.inferenceError ? { fallbackReason: ctx.inferenceError } : {})
			};
		} catch (error) {
			if (deadlineHit) {
				this.#metrics.record('operation_outcome_status', 'failed');
				throw new Error(`run exceeded max_run_ms (${this.#maxRunMs} ms)`);
			}
			const cancelled = controller.signal.aborted || isAbort(error);
			this.#metrics.record('operation_outcome_status', cancelled ? 'cancelled' : 'failed');
			throw error;
		} finally {
			if (deadline) clearTimeout(deadline);
			this.#metrics.record('agent_loop_total_ms', performance.now() - started);
			this.#metrics.record('total_agent_invocations', ctx.invocations);
			this.#metrics.record('tool_call_count', ctx.toolCalls);
			this.#metrics.record('delegation_depth', ctx.maxDepth);
			if (this.#controller === controller) this.#controller = null;
		}
	}



	/** Cross-site peer call. Delegated to PeerClient after consent. */
	callPeer(input: Parameters<PeerClient['callPeer']>[0]): Promise<PeerResult> {
		return this.#peers.callPeer(input);
	}

	/** Probes a user-supplied MCP endpoint. Validation and fetch are fail-closed. */
	probeMcpEndpoint(target: string): Promise<string> {
		return this.#peers.probeMcpEndpoint(target);
	}

	/** OS/browser facts recorded once per run. */
	#recordEnvironment(): void {
		const cores = (navigator as Navigator & { hardwareConcurrency?: number }).hardwareConcurrency;
		if (typeof cores === 'number') this.#metrics.record('os_logical_cores', cores);
		const mem = (performance as Performance & { memory?: { jsHeapSizeLimit: number; usedJSHeapSize: number } }).memory;
		if (typeof mem?.jsHeapSizeLimit === 'number') this.#metrics.record('js_heap_limit_bytes', mem.jsHeapSizeLimit);
		if (typeof mem?.usedJSHeapSize === 'number') this.#metrics.record('js_heap_used_bytes', mem.usedJSHeapSize);
	}

	/**
	 * Active-delegation guard: A -> B -> A is stopped even though a repeated
	 * sequential A -> B is allowed. The stack is unwound on every exit.
	 */
	async #runAgent(
		ctx: RunContext,
		agent: NetworkDefinition['tools'][number],
		content: string
	): Promise<unknown> {
		const cycle = activeCycle(ctx.active, agent.name);
		if (cycle) throw new Error(`active delegation cycle: ${cycle.join(' -> ')}`);
		ctx.active.push(agent.name);
		// A nested delegation gets its own card, so it also gets its own rows.
		const outerBuffer = ctx.toolBuffer;
		const tools: ToolCallTrace[] = [];
		ctx.toolBuffer = tools;
		try {
			return await this.#runAgentInner(ctx, agent, content, tools);
		} finally {
			ctx.toolBuffer = outerBuffer;
			ctx.active.pop();
		}
	}

	async #runAgentInner(
		ctx: RunContext,
		agent: NetworkDefinition['tools'][number],
		content: string,
		tools: ToolCallTrace[]
	): Promise<unknown> {
		const limits = this.#limits;
		if (ctx.invocations >= limits.max_agent_invocations) {
			throw new Error(`max_agent_invocations (${limits.max_agent_invocations}) reached`);
		}
		ctx.invocations++;
		ctx.maxDepth = Math.max(ctx.maxDepth, ctx.depth);

		const slot = ctx.modelUnavailable ? null : this.#inferenceFor(agent.name);
		let mode: StepMode = slot ? 'inference' : 'deterministic';
		const started = performance.now();
		this.#onProgress?.({ agent: agent.name, status: 'active' });
		let output: unknown;
		let stepError: string | undefined;
		if (!slot) {
			output = await this.#deterministicAgent(ctx, agent);
		} else {
			try {
				output = await this.#inferenceAgent(ctx, agent, content, slot);
				// A model answer that misses its schema is a failed step, not a
				// result: degrade it here so the card can report what went wrong.
				const invalid = validateAgainst(agent.output_schema, output);
				if (invalid.length > 0) throw new Error(`output rejected by its schema: ${invalid.join('; ')}`);
			} catch (error) {
				if (ctx.signal.aborted || isAbort(error)) throw error;
				// A provider failure must never pass as a model answer: the step runs
				// locally instead, and the reason is reported verbatim.
				stepError = describeInferenceFailure(error);
				ctx.inferenceError ??= stepError;
				// One model failure (transport, max_turns, schema mismatch or a
				// repeated tool loop) is enough: every later agent would hit the
				// same wall with the same model, so they run locally immediately.
				ctx.modelUnavailable ??= `${agent.name}: ${stepError}`;
				mode = 'deterministic';
				output = await this.#deterministicAgent(ctx, agent);
			}
		}

		const problems = validateAgainst(agent.output_schema, output);
		if (problems.length > 0) {
			this.#onProgress?.({ agent: agent.name, status: 'failed' });
			throw new Error(`${agent.name} output rejected by its schema: ${problems.join('; ')}`);
		}
		// A step that fell back to the local path is not a completed model step:
		// the graph must show amber, not a green check.
		this.#onProgress?.({ agent: agent.name, status: stepError ? 'fallback' : 'done' });

		ctx.trace.push({
			agent: agent.name,
			role: agent.role,
			depth: ctx.depth,
			mode,
			ms: performance.now() - started,
			summary: summarise(output),
			output,
			...(tools.length > 0 ? { tools } : {}),
			...(slot
				? {
						model: ctx.resolvedModels.get(agent.name) ?? slot.model,
						requestedModel: slot.model,
						// Abstract label: an exported trace must never carry the
						// deployment URL.
						endpoint: endpointLabel(slot.mode),
						provider: slot.mode
					}
				: {}),
			...(stepError ? { error: stepError } : {})
		});
		ctx.agentOutputs.set(agent.name, output);
		return output;
	}

	/**
	 * Runs a specialist only when the front agent did not already delegate to it,
	 * so every run has one card per agent regardless of how the model answered.
	 */
	async #ensureAgent(ctx: RunContext, name: string, payload: Record<string, unknown>): Promise<unknown> {
		const existing = ctx.agentOutputs.get(name);
		if (existing !== undefined) return existing;
		const agent = this.#agent(name);
		ctx.depth++;
		try {
			return await this.#runAgent(ctx, agent, JSON.stringify(payload));
		} finally {
			ctx.depth--;
		}
	}

	async #deterministicAgent(ctx: RunContext, agent: NetworkDefinition['tools'][number]): Promise<unknown> {
		switch (agent.name) {
			case 'query_orchestrator': {
				const plan = await this.#costModel(ctx, {
					...(ctx.input.candidates ? { candidates: ctx.input.candidates } : {})
				});

				// Reuse a specialist that already ran (a model may have delegated
				// before it failed), so a degraded run never invokes it twice.
				const bottleneck = (await this.#ensureAgent(ctx, 'plan_detector', {
					plan
				})) as RunResult['bottleneck'];
				const projection = (await this.#ensureAgent(ctx, 'index_projector', {
					query: ctx.input.query
				})) as RunResult['projection'];

				return composeSummary(plan, bottleneck, projection);
			}
			case 'plan_detector': {
				if (!ctx.plan) throw new Error('plan_detector needs a computed plan');
				return detectBottleneck(ctx.plan, ctx.input.planSummary?.[0]);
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
		agent: NetworkDefinition['tools'][number],
		content: string,
		slot: InferenceConfig
	): Promise<unknown> {
		const limits = this.#limits;
		// Every agent turn carries its real tools, even a specialist that already
		// has the plan: a toolcall-only model (e.g. OpenRouter's
		// scaledown/toolcall:free) rejects a request without a tools array, and a
		// leaf that re-grounds by calling run_cost_model is still bounded by
		// max_turns below.
		const tools = this.#chatTools(agent);
		const budget = Math.max(1, Math.min(agent.max_turns ?? limits.max_turns, limits.max_turns));
		const messages: ChatMessage[] = [
			{ role: 'system', content: systemPrompt(agent) },
			{ role: 'user', content }
		];
		let lastToolSignature = '';
		let repeatedToolCalls = 0;
		let invalidTextTurns = 0;

		for (let turn = 0; turn < budget; turn++) {
			// A previous agent already proved the provider is down: do not spend
			// another deadline on this turn.
			if (ctx.modelUnavailable) throw new InferenceError(ctx.modelUnavailable, 0);
			const turnStarted = performance.now();
			let result: StreamResult;
			this.#onContact?.(
				endpointOrigin(slot.endpoint),
				slot.mode === 'byok' ? 'BYOK inference' : 'default proxy'
			);
			try {
				result = await streamChat(slot, messages, tools, {
					signal: ctx.signal,
					ttftTimeoutMs: INFERENCE_TTFT_MS,
					idleTimeoutMs: INFERENCE_IDLE_MS
				});
			} catch (error) {
				// The visitor still waited on the model, so the time belongs to
				// LLM inference, not to orchestration overhead.
				if (error instanceof InferenceError) this.#recordLlmFailure(ctx, performance.now() - turnStarted);
				throw error;
			}
			this.#recordLlm(ctx, agent.name, result);
			// A 200 with no SSE frames is a broken stream, not an empty answer:
			// without this the loop retries until max_turns and hides the cause.
			if (result.chunkCount === 0) {
				throw new InferenceError(
					`${endpointLabel(slot.mode)} answered ${result.status} but streamed no SSE chunks`,
					result.status
				);
			}

			if (result.toolCalls.length === 0) {
				const parsed = parseJsonAnswer(result.text);
				// Repair cross-model shape differences (object-for-string, quoted
				// numbers, single item for an array) before the schema check.
				const output = parsed === null ? null : normalizeAgentOutput(agent.output_schema, parsed);
				if (output !== null) return output;
				invalidTextTurns++;
				if (invalidTextTurns >= 2) {
					throw new Error(`${agent.name} returned no schema-valid output after ${invalidTextTurns} turns`);
				}
				// An empty assistant turn is rejected by the proxy schema
				// ("content is empty"), so it is never forwarded: only a real
				// answer is, followed by the corrective prompt.
				if (result.text.trim() !== '') messages.push({ role: 'assistant', content: result.text });
				messages.push({
					role: 'user',
					content: 'Reply with only the JSON object that matches your output schema. No prose.'
				});
				continue;
			}

			invalidTextTurns = 0;
			const signature = result.toolCalls
				.map((call) => `${call.function.name}:${call.function.arguments}`)
				.join('|');
			if (signature === lastToolSignature) {
				repeatedToolCalls++;
				if (repeatedToolCalls >= 2) {
					throw new Error(`${agent.name} repeated the same tool call without progress`);
				}
			} else {
				lastToolSignature = signature;
				repeatedToolCalls = 1;
			}
			messages.push({ role: 'assistant', content: result.text, tool_calls: result.toolCalls });
			for (const call of result.toolCalls) {
				const payload = await this.#executeTool(ctx, agent, call);
				messages.push({ role: 'tool', tool_call_id: call.id, content: JSON.stringify(payload) });
			}
		}
		throw new Error(`${agent.name} exceeded max_turns (${budget})`);
	}

	/**
	 * One model turn's streaming numbers, summed across turns so a multi-turn
	 * agent reports the whole call rather than only its last round trip.
	 */
	/** A failed turn still spent the visitor's time waiting on the model. */
	#recordLlmFailure(ctx: RunContext, elapsedMs: number): void {
		const llm = ctx.llm ?? { ttftMs: 0, streamMs: 0, chunks: 0, bytes: 0 };
		llm.streamMs += Math.max(0, elapsedMs);
		ctx.llm = llm;
		this.#metrics.record('llm_stream_duration_ms', llm.streamMs);
		this.#metrics.record('llm_inference_ms', llm.streamMs);
		this.#metrics.record('proxy_sse_chunks', llm.chunks);
		this.#metrics.record('proxy_bytes_transferred', llm.bytes);
	}

	#recordLlm(ctx: RunContext, agent: string, result: StreamResult): void {
		if (result.resolvedModel) ctx.resolvedModels.set(agent, result.resolvedModel);
		const first = ctx.llm === undefined;
		const llm = ctx.llm ?? { ttftMs: result.ttftMs, streamMs: 0, chunks: 0, bytes: 0 };
		llm.streamMs += result.streamMs;
		llm.chunks += result.chunkCount;
		llm.bytes += result.bytesTransferred;
		ctx.llm = llm;
		// Time to first token is the first turn's: later turns are continuations.
		if (first) this.#metrics.record('llm_ttft_ms', llm.ttftMs);
		this.#metrics.record('llm_stream_duration_ms', llm.streamMs);
		this.#metrics.record('llm_inference_ms', llm.streamMs);
		this.#metrics.record('proxy_sse_chunks', llm.chunks);
		this.#metrics.record('proxy_bytes_transferred', llm.bytes);
	}

	/**
	 * One remote-call budget per run: peer fetches and MCP tool calls both spend
	 * from it. Over budget is a fail-closed result, never a skip or a retry.
	 */
	#spendRemoteCall(ctx: RunContext): boolean {
		if (ctx.remoteCalls >= this.#limits.max_remote_calls) return false;
		ctx.remoteCalls++;
		return true;
	}

	/**
	 * One bounded dispatch, recorded on the running agent's step. Local site
	 * action, MCP call and peer call all go through here so a thrown error is
	 * never reported as success and a cancellation is never reported as a failure.
	 */
	async #dispatch<T>(
		ctx: RunContext,
		name: string,
		detail: string | undefined,
		owner: string | undefined,
		run: () => Promise<T>,
		classify?: (value: T) => ToolOutcome
	): Promise<T> {
		const started = performance.now();
		const entry = (outcome: ToolOutcome): ToolCallTrace => ({
			name,
			outcome,
			ms: Math.round(performance.now() - started),
			...(detail ? { detail } : {})
		});
		try {
			const value = await run();
			this.#attachTool(ctx, owner, entry(classify?.(value) ?? 'success'));
			return value;
		} catch (error) {
			this.#attachTool(ctx, owner, entry(ctx.signal.aborted || isAbort(error) ? 'cancelled' : 'failed'));
			throw error;
		}
	}

	/**
	 * A dispatch made after its agent step was already pushed (the deterministic
	 * baseline and the projection rescore) still belongs to that agent's card.
	 */
	#attachTool(ctx: RunContext, owner: string | undefined, entry: ToolCallTrace): void {
		if (ctx.toolBuffer) {
			ctx.toolBuffer.push(entry);
			return;
		}
		const step = owner ? [...ctx.trace].reverse().find((candidate) => candidate.agent === owner) : undefined;
		if (step) (step.tools ??= []).push(entry);
	}

	async #executeTool(
		ctx: RunContext,
		agent: NetworkDefinition['tools'][number],
		call: ToolCall
	): Promise<unknown> {
		const args = parseArguments(call.function.arguments);

		if (call.function.name === 'run_cost_model') {
			if (!agent.tools.includes('run_cost_model')) {
				throw new Error(`${agent.name} is not allowed to call run_cost_model`);
			}
			// A specialist works from the plan it was handed; recomputing it only
			// repeats work and can loop. The front agent may still ask what-if.
			if (agent.role === 'specialist' && ctx.plan) return ctx.plan;
			return this.#costModel(ctx, args.params, agent.name);
		}

		if (call.function.name === 'call_peer') {
			if (agent.name !== this.#network.front_agent) {
				throw new Error(`${agent.name} may not contact the peer network`);
			}
			const question = typeof args.question === 'string' ? args.question.trim() : '';
			const planSummary = ctx.plan
				? composeSummary(ctx.plan, detectBottleneck(ctx.plan), projectIndexes(ctx.plan)).plan_summary
				: 'No plan computed yet.';
			// Do not open a consent dialog for a call the run can no longer afford.
			if (ctx.remoteCalls >= this.#limits.max_remote_calls) {
				return { outcome: 'refused', peer: null, detail: 'max_remote_calls reached', credential_sent: false };
			}
			ctx.toolCalls++;
			const peer = this.#network.peers[0];
			const result = await this.#dispatch(
				ctx,
				'call_peer',
				peer?.id,
				agent.name,
				() =>
					this.#peers.callPeer(
						{
							query: question ? `${ctx.input.query}\n\nQuestion for the peer: ${question}` : ctx.input.query,
							planSummary
						},
						() => this.#spendRemoteCall(ctx)
					),
				(peerResult) => peerOutcome(peerResult.outcome)
			);
			// The peer answer returns through the normal tool-result path, so the
			// model can synthesize it; a refusal is a result, not a crash.
			return {
				outcome: result.outcome,
				peer: result.body ?? null,
				detail: result.detail ?? null,
				credential_sent: result.keySent === true
			};
		}

		const mcpTool = this.#mcpTools.find((entry) => entry.functionName === call.function.name);
		if (mcpTool) {
			if (!this.#callMcp) throw new Error('MCP dispatcher is not configured');
			const problems = validateAgainst(mcpTool.inputSchema, args);
			if (problems.length > 0) {
				throw new Error(`${mcpTool.functionName} arguments rejected: ${problems.join('; ')}`);
			}
			if (!this.#spendRemoteCall(ctx)) {
				return {
					outcome: 'refused',
					text: null,
					is_error: true,
					detail: 'max_remote_calls reached'
				};
			}
			ctx.toolCalls++;
			const callMcp = this.#callMcp;
			const result = await this.#dispatch(
				ctx,
				mcpTool.functionName,
				originOf(mcpTool.server),
				agent.name,
				() => callMcp(mcpTool.server, mcpTool.tool, args),
				(mcpResult) => mcpOutcome(mcpResult)
			);
			return {
				outcome: result.outcome,
				text: result.text ?? null,
				is_error: result.isError === true,
				detail: result.detail ?? null
			};
		}

		const prefix = 'delegate_to_';
		if (call.function.name.startsWith(prefix)) {
			const target = call.function.name.slice(prefix.length);
			if (!agent.allow_delegation.includes(target)) {
				throw new Error(`${agent.name} may not delegate to ${target}`);
			}
			const limits = this.#limits;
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
	async #costModel(ctx: RunContext, params: unknown, owner?: string): Promise<PlanResult> {
		const tool = this.#network.actions.find((candidate) => candidate.name === 'run_cost_model');
		if (!tool) throw new Error('network declares no run_cost_model tool');

		// The catalog and the query are host state: a model may propose index
		// candidates, but never the statistics or the text a plan is computed
		// from. Trusting params.catalog is how a run analyzed a catalog the
		// visitor never had and answered "table is not in the catalog".
		const raw = (params ?? {}) as Record<string, unknown>;
		const catalog = ctx.input.catalog;
		// compileSql validates the single-block subset and is kept for that
		// positioned error. Aggregations/subqueries only lower in the DAG
		// planner, so a refusal here is not fatal: computePlan compiles the SQL
		// itself and returns the planner's authoritative plan.
		try {
			await this.#actions.call<unknown>('compileSql', { sql: ctx.input.query, catalog }, ctx.signal);
		} catch (error) {
			if (isAbort(error)) throw error;
		}

		const envelopeParams: Record<string, unknown> = { catalog, sql: ctx.input.query };
		if (Array.isArray(raw.candidates)) envelopeParams.candidates = raw.candidates;

		const envelope = { id: `call_${ctx.toolCalls + 1}`, method: 'computePlan', params: envelopeParams };
		const validationStarted = performance.now();
		const problems = validateAgainst(tool.input_schema, envelope);
		this.#metrics.record('tool_validation_duration_ms', performance.now() - validationStarted);
		if (problems.length > 0) {
			throw new Error(`run_cost_model arguments rejected before execution: ${problems.join('; ')}`);
		}

		ctx.toolCalls++;
		const call = await this.#dispatch(
			ctx,
			'run_cost_model',
			'computePlan',
			owner,
			() => this.#actions.call<PlanResult>('computePlan', envelopeParams, ctx.signal)
		);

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

		const scored = await this.#costModel(ctx, { candidates }, 'index_projector');
		const rationaleByKey = new Map<string, string>();
		for (const idx of projection.recommended_indexes ?? []) {
			const rec = idx as Record<string, unknown>;
			const key = `${String(rec.table ?? '')}|${(Array.isArray(rec.columns) ? rec.columns : []).map(String).join(',')}`;
			if (typeof rec.rationale === 'string' && rec.rationale) rationaleByKey.set(key, rec.rationale);
		}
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

	#chatTools(agent: NetworkDefinition['tools'][number]): ChatTool[] {
		const tools: ChatTool[] = [];
		for (const name of agent.tools) {
			const tool = this.#network.actions.find((candidate) => candidate.name === name);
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
		if (agent.name === this.#network.front_agent) {
			for (const mcp of this.#mcpTools) {
				tools.push({
					type: 'function',
					function: {
						name: mcp.functionName,
						description: mcp.description ?? `MCP tool ${mcp.tool} on ${mcp.server}`,
						parameters: mcp.inputSchema
					}
				});
			}
		}
		if (agent.name === this.#network.front_agent && this.#network.peers.length > 0) {
			tools.push({
				type: 'function',
				function: {
					name: 'call_peer',
					description:
						'Ask the declared peer agent network for a read-only policy opinion. The visitor must approve the contact first. Use only when the local plan needs a second opinion; never invent peer results.',
					parameters: {
						type: 'object',
						properties: {
							question: {
								type: 'string',
								description: 'The specific read-only policy question for the peer.'
							}
						},
						required: ['question']
					}
				}
			});
		}
		return tools;
	}


	#agent(name: string): NetworkDefinition['tools'][number] {
		const agent = this.#network.tools.find((candidate) => candidate.name === name);
		if (!agent) throw new Error(`network declares no agent named ${name}`);
		return agent;
	}
}

/**
 * Returns the cycle path when `next` is already on the active call stack, or
 * null when it is a fresh delegation. Sequential repeats are not cycles because
 * the stack is empty by the time the next turn starts.
 */
export function activeCycle(active: readonly string[], next: string): string[] | null {
	const at = active.indexOf(next);
	return at === -1 ? null : [...active.slice(at), next];
}

function systemPrompt(agent: NetworkDefinition['tools'][number]): string {
	return [
		agent.instructions,
		'Respond with a single JSON object and nothing else. It must validate against this JSON Schema:',
		JSON.stringify(agent.output_schema),
		'Use the provided tools for every cost number. Never invent plan costs.'
	].join('\n');
}

function parseArguments(raw: string): Record<string, unknown> {
	return parseToolArguments(raw);
}

/**
 * Free models sometimes wrap tool arguments in a markdown fence or leave a
 * trailing comma. Repair only those shapes; strict schema validation still
 * runs afterwards, so a wrong structure fails closed.
 */
export function parseToolArguments(raw: string): Record<string, unknown> {
	let parsed: unknown;
	try {
		parsed = parseJsonLoose(raw);
	} catch {
		throw new Error('tool arguments were not valid JSON');
	}
	if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
		throw new Error('tool arguments must be a JSON object');
	}
	return parsed as Record<string, unknown>;
}

/** The exact provider failure, as the AGENT LOOP panel must show it. */
function describeInferenceFailure(error: unknown): string {
	if (error instanceof InferenceError) {
		const detail = providerDetail(error.message.trim());
		if (error.status <= 0) return detail || 'inference endpoint rejected the request';
		return `HTTP ${error.status}${detail ? ` — ${detail}` : ''}`;
	}
	return error instanceof Error ? error.message : String(error);
}

/** The provider answers `{error, hint}` or an OpenAI-style error envelope. */
function providerDetail(detail: string): string {
	try {
		const parsed = JSON.parse(detail) as { error?: unknown; hint?: unknown };
		// The proxy's own shape: {error: "code", hint: "what to fix"}.
		if (typeof parsed.error === 'string') {
			const hint = typeof parsed.hint === 'string' ? parsed.hint : '';
			return [parsed.error, hint].filter(Boolean).join(': ');
		}
		// A provider error: {error: {message, code, metadata: {raw}}}. The raw
		// sentence is the actionable part; the rest is envelope noise that made
		// a 429 fill the card with JSON.
		if (parsed.error && typeof parsed.error === 'object') {
			const inner = parsed.error as { message?: unknown; metadata?: { raw?: unknown } };
			const raw = typeof inner.metadata?.raw === 'string' ? inner.metadata.raw : '';
			const message = typeof inner.message === 'string' ? inner.message : '';
			const text = (raw || message).trim();
			if (text !== '') return text.length <= 240 ? text : `${text.slice(0, 239).trimEnd()}…`;
		}
	} catch {
		// plain-text provider body
	}
	return detail;
}

/** The peer's own vocabulary, mapped onto the tool outcome the panel renders. */
function peerOutcome(outcome: PeerResult['outcome']): ToolOutcome {
	if (outcome === 'answered') return 'success';
	if (outcome === 'unknown_outcome') return 'unknown_outcome';
	if (outcome === 'refused') return 'refused';
	return 'failed';
}

/** An MCP reply that reports a tool error is a failed call, not a success. */
function mcpOutcome(result: McpCallResult): ToolOutcome {
	if (result.outcome === 'answered') return result.isError === true ? 'failed' : 'success';
	return result.outcome === 'unknown_outcome' ? 'unknown_outcome' : 'refused';
}

/**
 * MCP rows name the destination origin only: the token lives in a header and
 * the URL may carry a query string, neither of which belongs in the trace.
 */
function originOf(url: string): string | undefined {
	try {
		return new URL(url).origin;
	} catch {
		return undefined;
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
