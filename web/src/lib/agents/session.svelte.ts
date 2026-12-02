// Playground session: the single place that owns the browser runtime.
//
// Route components stay presentational. Everything that touches the Wasm bridge,
// the agent runtime, consent, or persistence lives here, behind a small surface
// the page binds to.
//
// `$state` works in `.svelte.ts`, which is why this file carries the runes while
// no component does any orchestration.

import type { AgentManifest } from '#lib/types/agent';
import type { NetworkDefinition } from '#lib/types/agent';
import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';
import { LongTaskMeter, Telemetry } from '#lib/state/telemetryStore';
import type { MetricDefinition, MetricValue } from '#lib/types/telemetry';
import { WasmBridge } from '#lib/wasm/workerClient';
import { ConsentGate, type ConsentDecision, type ConsentRequest } from './consentGuard';
import type { InferenceConfig, InferenceMode, InferenceSettings } from './inference';
import { AgentRuntime, type ActionClient, type PeerResult, type RunResult } from './orchestrator';
import { composeSummary, detectBottleneck, projectIndexes } from './wasmVerifierTool';
import { toRunError, type RunError } from './errors';
import { exampleQuery } from './examples';
import { validateContractSet } from './validator';

export type SessionStatus = 'loading' | 'ready' | 'error';
export type InferenceTarget = InferenceMode | 'none';

// Where the inference router lives. Empty means same-origin (the Vite dev proxy),
// which is the default. A static deployment or a containerised dev server sets
// VITE_API_BASE to the proxy origin; the proxy allowlists that origin.
const apiBase = (import.meta.env.VITE_API_BASE ?? '').replace(/\/$/, '');

const DEFAULT_SETTINGS: InferenceSettings = {
	mode: 'router',
	routerEndpoint: `${apiBase}/api/chat`,
	routerModel: 'openrouter/free',
	byokEndpoint: 'https://api.openai.com/v1/chat/completions',
	byokModel: 'gpt-4o-mini',
	byokKey: '',
	agents: {}
};

export class PlaygroundSession {
	status = $state<SessionStatus>('loading');
	problem = $state('');
	network = $state<NetworkDefinition | null>(null);
	catalog = $state<Catalog>({ tables: [] });
	presets = $state<Preset[]>([]);
	presetName = $state('');
	/** The query is part of the catalog context: it changes with the preset. */
	sql = $state('');
	/** Saved query scenarios the visitor adds and deletes before computing. */
	scenarios = $state<{ label: string; sql: string }[]>([]);
	result = $state<RunResult | null>(null);
	running = $state(false);
	/** Structured failure from the last run, with guidance for the visitor. */
	error = $state<RunError | null>(null);
	/** True when the last agentic run had no inference credential and used deterministic fallback. */
	agenticFallback = $state(false);
	/** Cross-checks between the published manifest and network; empty means pass. */
	contractChecks = $state<string[]>([]);
	contractOk = $derived(this.contractChecks.length === 0);
	workerReady = $state(false);
	/** Consent decisions taken this session, newest first. */
	consentLog = $state<{ at: string; kind: string; target: string; decision: string }[]>([]);
	consentRequest = $state<ConsentRequest | null>(null);
	rows = $state<{ definition: MetricDefinition; value: MetricValue | undefined }[]>([]);
	unknownMetrics = $state<string[]>([]);
	peerUrl = $state('');
	peerResult = $state<PeerResult | null>(null);
	mcpNote = $state('');
	settings = $state<InferenceSettings>({ ...DEFAULT_SETTINGS });
	inferenceTarget = $state<InferenceTarget>('none');
	agentSlotCount = $state(0);

	/** Per-agent pipeline state for the progress indicator. */
	agentStatus = $state<Record<string, 'active' | 'done' | 'failed'>>({});
	agentNames = $derived(this.network?.agents.map((agent) => agent.name) ?? []);

	#bridge?: WasmBridge;
	#bridgeReady?: Promise<void>;
	#telemetry?: Telemetry;
	#consent?: ConsentGate;
	#runtime?: AgentRuntime;
	#computeController: AbortController | null = null;

	/**
	 * Boots the worker on first use. The module is ~4 MB raw, so letting it race
	 * the first paint costs seconds on a 3G connection: nothing touches it until
	 * the visitor acts or the page has loaded.
	 */
	#getBridge(): WasmBridge {
		if (!this.#bridge || this.#bridge.closed) {
			this.#bridge?.terminate();
			this.#bridge = new WasmBridge();
			this.workerReady = false;
			this.#bridgeReady = this.#bridge.ready().then(
				() => {
					this.workerReady = true;
				},
				() => {
					this.workerReady = false;
				}
			);
		}
		return this.#bridge;
	}

	#ensureBridge(): Promise<WasmBridge> {
		const bridge = this.#getBridge();
		return (this.#bridgeReady ?? Promise.resolve()).then(() => bridge);
	}

	/** The agent runtime resolves the same client lazily; the type stays narrow. */
	#actions: ActionClient = {
		call: async <T>(method: string, params: unknown, signal?: AbortSignal) =>
			this.#getBridge().call<T>(method, params, signal)
	};

	#warmBridge(): void {
		const warm = () => void this.#ensureBridge().catch(() => undefined);
		// After `load` the first paint is done; a real Compute click still boots
		// it immediately if the visitor gets there first.
		const later = () => setTimeout(warm, 1500);
		if (document.readyState === 'complete') later();
		else window.addEventListener('load', later, { once: true });
	}

	async boot(): Promise<void> {
		try {
			this.#telemetry = await Telemetry.load();
			this.#consent = new ConsentGate(this.#telemetry);
			this.#consent.subscribe((request) => (this.consentRequest = request));
			const cores = navigator.hardwareConcurrency;
			if (typeof cores === 'number') this.#telemetry.record('os_logical_cores', cores);
			const heapLimit = (performance as Performance & { memory?: { jsHeapSizeLimit: number } }).memory?.jsHeapSizeLimit;
			if (typeof heapLimit === 'number') this.#telemetry.record('js_heap_limit_bytes', heapLimit);
			this.#refreshMetrics();

			const manifest = await getJson<AgentManifest>('/agent-manifest.json');
			const definition = await getJson<NetworkDefinition>(manifest.network.network_definition);

			// One gate for the whole contract set: the manifest and the network are
			// refused as a pair if they disagree (front agent, limits, artifact,
			// peers), before any model call or worker boot.
			const problems = validateContractSet(manifest, definition);
			this.contractChecks = problems;
			if (problems.length > 0) {
				this.status = 'error';
				this.problem = `The published contracts were rejected before any execution:\n- ${problems.join('\n- ')}`;
				return;
			}

			this.network = definition;
			const presetUrls = manifest.cors.documents.filter((path) => path.startsWith('/presets/'));
			this.presets = await Promise.all(presetUrls.map((path) => getJson<Preset>(path)));
			if (this.presets.length > 0) {
				this.presetName = this.presets[0].name;
				this.catalog = { tables: this.presets[0].tables };
				this.sql = exampleQuery(this.presetName, this.catalog);
			} else {
				this.sql = 'SELECT 1';
			}
			this.scenarios = [{ label: 'Example', sql: this.sql }];

			await this.#rebuildRuntime();
			this.status = 'ready';
			this.#warmBridge();

			// The BYOK key lives in this tab's memory only; drop it on unload.
			window.addEventListener('beforeunload', this.#wipeKey);
		} catch (error) {
			this.status = 'error';
			this.problem = error instanceof Error ? error.message : String(error);
		}
	}

	dispose(): void {
		window.removeEventListener('beforeunload', this.#wipeKey);
		this.#bridge?.terminate();
	}

	/** Switching the catalog also switches the example query, never a stale one. */
	selectPreset(name: string): void {
		if (name === 'empty') {
			this.presetName = 'empty';
			this.catalog = { tables: [] };
			this.sql = 'SELECT 1';
			this.scenarios = [{ label: 'Example', sql: this.sql }];
			return;
		}
		this.presetName = name;
		const preset = this.presets.find((candidate) => candidate.name === name);
		if (preset) this.catalog = { tables: preset.tables };
		this.sql = exampleQuery(this.presetName, this.catalog);
		this.scenarios = [{ label: 'Example', sql: this.sql }];
	}

	/** Adds a table to the active catalog; the preset becomes a custom draft. */
	addTable(table: CatalogTable): void {
		if (this.catalog.tables.some((candidate) => candidate.name === table.name)) return;
		this.catalog = { tables: [...this.catalog.tables, table] };
		this.presetName = 'custom';
	}

	deleteTable(name: string): void {
		this.catalog = { tables: this.catalog.tables.filter((table) => table.name !== name) };
		this.presetName = 'custom';
	}

	addIndex(table: string, index: CatalogIndex): void {
		this.catalog = {
			tables: this.catalog.tables.map((candidate) =>
				candidate.name === table
					? { ...candidate, indexes: [...(candidate.indexes ?? []), index] }
					: candidate
			)
		};
		this.presetName = 'custom';
	}

	deleteIndex(table: string, name: string): void {
		this.catalog = {
			tables: this.catalog.tables.map((candidate) =>
				candidate.name === table
					? { ...candidate, indexes: (candidate.indexes ?? []).filter((idx) => idx.name !== name) }
					: candidate
			)
		};
		this.presetName = 'custom';
	}

	/** Applies a recommended index to the catalog and recomputes the Wasm plan. */
	async applyRecommendedIndex(index: CatalogIndex): Promise<void> {
		const table = index.table ?? this.result?.plan.spec.table ?? this.catalog.tables[0]?.name;
		if (!table) return;
		const exists = this.catalog.tables.some((t) => t.name === table && (t.indexes ?? []).some((i) => i.name === index.name));
		if (!exists) this.addIndex(table, { name: index.name, table, columns: index.columns, unique: index.unique });
		await this.computePlan();
	}

	/** Saves the current editor contents as a named scenario. */
	saveQuery(label?: string): void {
		const sql = this.sql.trim();
		if (!sql) return;
		const next = (label ?? `Query ${this.scenarios.length + 1}`).trim() || `Query ${this.scenarios.length + 1}`;
		this.scenarios = [...this.scenarios, { label: next, sql: this.sql }];
	}

	deleteQuery(index: number): void {
		this.scenarios = this.scenarios.filter((_, position) => position !== index);
	}

	loadQuery(index: number): void {
		const scenario = this.scenarios[index];
		if (scenario) this.sql = scenario.sql;
	}

	/** Parses DDL/CSV inside the worker and adopts the result as the catalog. */
	async parseCatalog(format: 'sql' | 'csv', content: string): Promise<string | null> {
		try {
			const bridge = this.#getBridge();
			const call = await bridge.call<Catalog>('parseCatalog', { format, content, table: 'imported' });
			if (!call.result?.tables?.length) return 'no tables were parsed from that input';
			this.catalog = call.result;
			this.presetName = 'custom';
			// A parsed catalog has no curated example: scan its first table.
			this.sql = exampleQuery('custom', this.catalog);
			this.scenarios = [{ label: 'Example', sql: this.sql }];
			this.#refreshMetrics();
			return null;
		} catch (error) {
			return error instanceof Error ? error.message : String(error);
		}
	}

	/** Reads one metric from the last run, for the status cards. */
	metric(name: string): MetricValue | undefined {
		return this.rows.find((row) => row.definition.name === name)?.value;
	}

	/**
	 * Local path: one Wasm call, no proxy, no credential. Fills the plan, the
	 * projection, and the wasm_worker metrics.
	 */
	async computePlan(): Promise<void> {
		if (!this.#telemetry || this.running) return;
		this.running = true;
		this.error = null;
		this.agenticFallback = false;
		this.peerResult = null;
		this.agentStatus = {};
		this.#telemetry.reset();

		const meter = new LongTaskMeter();
		meter.start();
		const started = performance.now();
		const controller = new AbortController();
		this.#computeController = controller;
		try {
			// $state.snapshot unwraps Svelte's reactive proxies: a proxy cannot be
			// structured-cloned into the Web Worker.
			const bridge = this.#getBridge();
			const spec = await bridge.call<unknown>(
				'compileSql',
				{ sql: this.sql, catalog: $state.snapshot(this.catalog) },
				controller.signal
			);
			const call = await bridge.call<RunResult['plan']>(
				'computePlan',
				{
					catalog: $state.snapshot(this.catalog),
					query: spec.result
				},
				controller.signal
			);

			this.#telemetry.record('wasm_exec_duration_ms', call.meta.wasm_exec_duration_ms);
			this.#telemetry.record('wasm_linear_memory_pages', call.meta.wasm_linear_memory_pages);
			this.#telemetry.record('wasm_heap_alloc_bytes', call.meta.wasm_heap_alloc_bytes);
			this.#telemetry.record('wasm_gc_pause_ms', call.meta.wasm_gc_pause_ms);
			this.#telemetry.record('wasm_cold_boot_ms', call.meta.wasm_cold_boot_ms || spec.meta.wasm_cold_boot_ms);
			this.#telemetry.record('wasm_parse_lower_ms', spec.meta.wasm_parse_lower_ms || call.meta.wasm_parse_lower_ms);
			this.#telemetry.record('wasm_cost_solve_ms', call.meta.wasm_cost_solve_ms);
			this.#telemetry.record('go_heap_inuse_bytes', call.meta.go_heap_inuse_bytes);
			this.#telemetry.record('go_gc_cycles', call.meta.go_gc_cycles);
			this.#telemetry.record('go_goroutines', call.meta.go_goroutines);
			this.#telemetry.record('js_wasm_bridge_overhead_ms', call.bridgeOverheadMs + spec.bridgeOverheadMs);
			this.#telemetry.record('worker_ipc_bytes_in', call.ipcBytesIn + spec.ipcBytesIn);
			this.#telemetry.record('worker_ipc_bytes_out', call.ipcBytesOut + spec.ipcBytesOut);
			this.#telemetry.record('tool_call_count', 1);
			this.#telemetry.record('operation_outcome_status', 'success');

			const plan = call.result;
			const bottleneck = detectBottleneck(plan);
			const projection = projectIndexes(plan);
			this.result = {
				mode: 'deterministic',
				plan,
				bottleneck,
				projection,
				summary: composeSummary(plan, bottleneck, projection),
				trace: [],
				metrics: { invocations: 0, toolCalls: 1, depth: 0, ms: performance.now() - started }
			};
		} catch (err) {
			this.result = null;
			this.error = toRunError(err);
			this.#telemetry.record('operation_outcome_status', this.error.kind === 'cancelled' ? 'cancelled' : 'failed');
		} finally {
			if (this.#computeController === controller) this.#computeController = null;
			meter.stop(this.#telemetry);
			this.#refreshMetrics();
			this.running = false;
		}
	}

	/** True when at least one slot can reach a model. */
	get hasInference(): boolean {
		return this.#inferenceConfig() !== null || Object.keys(this.#agentInference()).length > 0;
	}

	/**
	 * Agentic path: the bounded loop through the runtime, which calls the router
	 * or a BYOK endpoint. It never silently falls back to the local computation;
	 * a missing credential is reported so the visitor can pick a path.
	 */
	async runAgentic(): Promise<void> {
		if (!this.#runtime || !this.#telemetry || this.running) return;

		// Without a credential the loop still runs deterministically: every agent
		// computes locally (Wasm + heuristics) instead of calling an LLM. That
		// keeps "Run Agentic Optimizer" usable on a fresh visit with no key, as
		// the spec's default-router check requires.
		this.running = true;
		this.error = null;
		this.agenticFallback = !this.hasInference;
		this.peerResult = null;
		this.agentStatus = {};
		this.#telemetry.reset();

		const meter = new LongTaskMeter();
		meter.start();
		try {
			this.result = await this.#runtime.run({
				query: this.sql,
				catalog: $state.snapshot(this.catalog),
				preset: this.presetName
			});
		} catch (error) {
			this.result = null;
			this.error = toRunError(error);
			// Whatever was mid-flight is the one that failed.
			for (const [name, status] of Object.entries(this.agentStatus)) {
				if (status === 'active') this.agentStatus = { ...this.agentStatus, [name]: 'failed' };
			}
		} finally {
			meter.stop(this.#telemetry);
			this.#refreshMetrics();
			this.running = false;
		}
	}

	cancel(): void {
		this.#computeController?.abort('cancelled by the visitor');
		this.#computeController = null;
		this.#runtime?.cancel();
	}

	async askPeer(): Promise<void> {
		if (!this.#runtime || !this.result) return;
		this.error = null;
		this.peerResult = null;
		try {
			this.peerResult = await this.#runtime.callPeer({
				query: this.sql,
				planSummary: this.result.summary.plan_summary,
				preset: this.presetName,
				peerUrl: this.peerUrl,
				catalogStats: $state.snapshot(this.catalog)
			});
		} catch (error) {
			this.error = toRunError(error);
		} finally {
			this.#refreshMetrics();
		}
	}

	async discoverMcp(): Promise<void> {
		if (!this.#runtime) return;
		this.mcpNote = '';
		const discovered = await this.#runtime.discoverMcp();
		this.mcpNote =
			discovered.servers.length === 0
				? 'No MCP servers are declared by this network, so nothing was contacted.'
				: `Declared MCP servers: ${discovered.servers.join(', ')}`;
		this.#refreshMetrics();
	}

	decideConsent(decision: ConsentDecision): void {
		if (this.consentRequest) {
			this.consentLog = [
				{
					at: new Date().toISOString(),
					kind: this.consentRequest.kind,
					target: this.consentRequest.target,
					decision
				},
				...this.consentLog
			].slice(0, 20);
		}
		this.#consent?.decide(decision);
	}

	async saveSettings(next: InferenceSettings): Promise<void> {
		this.settings = next;
		await this.#rebuildRuntime();
	}

	#wipeKey = (): void => {
		const clearedAgents: InferenceSettings['agents'] = {};
		for (const [name, slot] of Object.entries(this.settings.agents ?? {})) {
			clearedAgents[name] = { ...slot, key: '' };
		}
		this.settings = { ...this.settings, byokKey: '', agents: clearedAgents };
	};

	async #rebuildRuntime(): Promise<void> {
		if (!this.network || !this.#telemetry || !this.#consent) return;

		if (this.settings.mode === 'router') {
			this.inferenceTarget = (await this.#routerConfigured(this.settings.routerEndpoint)) ? 'router' : 'none';
		} else {
			this.inferenceTarget = 'byok';
		}

		const inference = this.#inferenceConfig();
		const agentInference = this.#agentInference();
		this.agentSlotCount = Object.keys(agentInference).length;
		const peer = this.network.peers[0];
		this.#runtime = new AgentRuntime({
			network: this.network,
			actions: this.#actions,
			metrics: this.#telemetry,
			consent: this.#consent,
			inference,
			agentInference,
			peerFallback: peer ? `/peers/${peer.id}/agent-manifest.json` : undefined,
			onProgress: ({ agent, status }) => {
				this.agentStatus = { ...this.agentStatus, [agent]: status };
			}
		});
	}

	#inferenceConfig(): InferenceConfig | null {
		if (this.settings.mode === 'byok') {
			if (this.settings.byokKey.trim() === '') return null;
			return {
				mode: 'byok',
				endpoint: this.settings.byokEndpoint,
				model: this.settings.byokModel,
				key: this.settings.byokKey
			};
		}
		if (this.inferenceTarget === 'none') return null;
		return {
			mode: 'router',
			endpoint: this.settings.routerEndpoint,
			model: this.settings.routerModel || undefined
		};
	}

	/**
	 * One endpoint per AI task, when the visitor configured a slot. An empty or
	 * keyless slot inherits the default so a half-filled dialog never breaks a run.
	 */
	#agentInference(): Record<string, InferenceConfig> {
		const out: Record<string, InferenceConfig> = {};
		for (const [agent, slot] of Object.entries(this.settings.agents ?? {})) {
			if (slot.mode === 'inherit') continue;
			if (slot.mode === 'byok') {
				if (slot.key.trim() === '') continue;
				out[agent] = { mode: 'byok', endpoint: slot.endpoint, model: slot.model, key: slot.key };
			} else {
				out[agent] = { mode: 'router', endpoint: slot.endpoint || this.settings.routerEndpoint };
			}
		}
		return out;
	}

	/** The router answers /healthz with upstream=configured when it holds a key. */
	async #routerConfigured(endpoint: string): Promise<boolean> {
		try {
			const url = new URL(endpoint, window.location.href);
			const health = await fetch(new URL('/healthz', url), { cache: 'no-store' });
			if (!health.ok) return false;
			const body = (await health.json()) as { upstream?: string };
			return body.upstream === 'configured';
		} catch {
			return false;
		}
	}

	/** The panel mirrors the telemetry contract, so it is re-read after every emit. */
	#refreshMetrics(): void {
		if (!this.#telemetry) return;
		const used = (performance as Performance & { memory?: { usedJSHeapSize: number } }).memory?.usedJSHeapSize;
		if (typeof used === 'number') this.#telemetry.record('js_heap_used_bytes', used);
		this.rows = this.#telemetry.rows();
		this.unknownMetrics = this.#telemetry.unknownMetrics;
	}
}

async function getJson<T>(url: string): Promise<T> {
	const response = await fetch(url, { cache: 'no-store' });
	if (!response.ok) throw new Error(`${url}: ${response.status}`);
	return (await response.json()) as T;
}
