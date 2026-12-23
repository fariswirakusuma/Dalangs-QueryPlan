// Playground session: the composition root for the browser runtime.
//
// Route components stay presentational. Everything that touches the Wasm bridge,
// the agent runtime, consent, or persistence is wired here, while the state it
// reads lives in lib/state/{catalog,queryTabs,inference}Store.
//
// `$state` works in `.svelte.ts`, which is why this file carries the runes while
// no component does any orchestration.

import type { AgentManifest, ModelPolicy, NetworkDefinition } from '#lib/types/agent';
import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';
import type {
	BatchResult,
	BatchDatabase,
	DialectDetection,
	DiscoveredDatabase,
	PlanCandidate,
	PlanSummary,
	ScriptSummary,
	SqlDialect
} from '#lib/types/plan';
import { LongTaskMeter, Telemetry } from '#lib/state/telemetryStore';
import type { MetricDefinition, MetricValue } from '#lib/types/telemetry';
import { CatalogStore } from '#lib/state/catalogStore.svelte';
import { QueryTabsStore } from '#lib/state/queryTabsStore.svelte';
import { InferenceStore, type InferenceTarget } from '#lib/state/inferenceStore.svelte';
import { WasmBridge, shouldRecycleWorker } from '#lib/wasm/workerClient';
import { recordBatchMetrics } from '#lib/telemetry/batch';
import { ConsentGate, type ConsentDecision, type ConsentKind, type ConsentRequest } from './consentGuard';
import { streamChat, endpointOrigin, type ChatMessage, type InferenceConfig, type InferenceSettings } from './inference';
import {
	ASSISTANT_SYSTEM_PROMPT,
	buildAssistantContext,
	trimAssistantHistory,
	type AssistantMessage
} from '#lib/assistant/assistant';
import { AgentRuntime, type ActionClient, type PeerResult, type RunResult } from './orchestrator';
import { composeSummary, detectBottleneck, projectIndexes } from './wasmVerifierTool';
import { isAbort, toRunError, type RunError } from './errors';
import { exampleQuery } from './examples';
import { BatchClient, statementsBatch } from './batchClient';
import { ModelPolicyError, preflightModel, type ModelSlot } from './modelPolicy';
import {
	McpMetadataError,
	MetadataMcpClient,
	MCP_ALLOWED_TOOLS,
	type McpCallResult,
	type McpServer
} from '#lib/mcp/client';
import {
	McpOAuthStore,
	buildAuthorizeUrl,
	createPkce,
	discoverOAuth,
	exchangeCode,
	refreshAccessToken,
	registerClient
} from '#lib/mcp/oauth';
import { flattenCatalog, parseExplainPayload, parseIntrospectPayload } from '#lib/mcp/catalog';
import { actionReceipt, argsDigest, scriptClassification, validateApplyRequest, type ApplyRequest, type McpActionReceipt, type StatementClass } from '#lib/mcp/apply';
import { SlyCredentialStore } from './slydataGuard';
import { buildExportBundle, bundleFiles, type ExportFile } from '#lib/export/bundle';
import { buildSchemaSql } from '#lib/export/schema';
import { mergeCatalogHierarchy, withQualifiedAliases, type CatalogTarget } from '#lib/catalog/tree';
import {
	declaredDatabases,
	declaredSchemas,
	declaredTableTargets,
	stripAttachCredentials,
	type CatalogImportFile,
	type CatalogImportMode,
	type CatalogImportResult,
	type SchemaPlacement,
	type TablePlacement
} from '#lib/catalog/import';
import { dialectLabel } from '#lib/catalog/dialects';
import { splitStatements } from '#lib/catalog/sqlStatements';
import type { FederatedPreset } from '#lib/catalog/presets';
import { resolveDeclaredServer } from '#lib/mcp/endpoint';
import { validateMcpUrl } from './peerUrl';
import { applyLinkOverrides } from './links';
import {
	migrationAuditJson,
	migrationAuditMarkdown,
	summarizeMigration,
	type MigrationAuditResult
} from './migrationAudit';
import { validateAgainst, validateContractSet, validateNetwork } from './validator';

export type SessionStatus = 'loading' | 'ready' | 'error';

/** What `applyRecommendedIndex` reports: the recomputed plan's own costs. */
export interface ApplyIndexResult {
	name: string;
	before: number;
	after: number;
}

/** The locked Profile 0.3 run order, shown in the existing pipeline component. */
export const LIFECYCLE_STAGES = [
	'discovery',
	'preflight',
	'consent',
	'wasm grounding',
	'orchestration',
	'outcome audit'
] as const;

export type StageState = 'pending' | 'active' | 'done' | 'failed';

export class PlaygroundSession {
	catalogStore = new CatalogStore();
	queries = new QueryTabsStore();
	inference = new InferenceStore();

	status = $state<SessionStatus>('loading');
	problem = $state('');
	network = $state<NetworkDefinition | null>(null);
	result = $state<RunResult | null>(null);
	running = $state(false);
	/** Structured failure from the last run, with guidance for the visitor. */
	error = $state<RunError | null>(null);
	/** True when the last agentic run had no inference credential and used deterministic fallback. */
	agenticFallback = $state(false);
	/** Exact provider failure when a model call failed and the run degraded. */
	get fallbackReason(): string {
		return this.result?.fallbackReason ?? '';
	}
	/** Cross-checks between the published manifest and network; empty means pass. */
	contractChecks = $state<string[]>([]);
	contractOk = $derived(this.contractChecks.length === 0);
	workerReady = $state(false);
	/** Consent decisions taken this session, newest first. */
	consentLog = $state<{ at: string; kind: string; target: string; decision: string; requestId?: string }[]>([]);
	/** Origins this session actually contacted, with what it reached them for. */
	contactedOrigins = $state<{ origin: string; purpose: string; count: number }[]>([]);
	consentRequest = $state<ConsentRequest | null>(null);
	rows = $state<{ definition: MetricDefinition; value: MetricValue | undefined }[]>([]);
	unknownMetrics = $state<string[]>([]);
	peerUrl = $state('');
	peerResult = $state<PeerResult | null>(null);
	mcpNote = $state('');
	/** Discovered MCP servers, keyed by URL; multiple servers coexist. */
	mcpServers = $state<McpServer[]>([]);
	mcpResult = $state<{
		server: string;
		tool: string;
		outcome: string;
		text?: string;
		isError?: boolean;
		detail?: string;
		requestId?: number;
	} | null>(null);
	/** Metadata-only catalog returned by introspect_catalog (3-level batch shape). */
	mcpCatalog = $state<BatchDatabase[] | null>(null);
	/** Last explain_plan metadata, shown instead of any row data. */
	mcpPlan = $state<Record<string, unknown> | null>(null);
	/** Pending write/destructive confirmation; null when the dialog is closed. */
	mcpApply = $state<ApplyRequest | null>(null);
	/** The confirmed proposal bound to its outcome, for the UI. */
	mcpApplyReceipt = $state<(McpActionReceipt & { json_rpc_id?: number }) | null>(null);
	/** Index candidates already added to the catalog this session. */
	appliedIndexes = $state<string[]>([]);
	/** The applied rows, kept so the table can still show their Applied badge. */
	appliedCandidates = $state<PlanCandidate[]>([]);
	/** Visitor-selected dialect; 'auto' lets the Wasm module detect it. */
	dialectOverride = $state<'auto' | SqlDialect>('auto');
	/** Last detectDialect answer; null until the worker has seen the query. */
	dialect = $state<DialectDetection | null>(null);
	/** Which statement of a multi-statement script the plan path analyzes. */
	statementIndex = $state(0);
	/** SQL Assistant thread; displayed and bounded to the last 6 messages. */
	assistantMessages = $state<AssistantMessage[]>([]);
	assistantBusy = $state(false);
	assistantError = $state('');

	/** Per-agent pipeline state for the progress indicator. */
	agentStatus = $state<Record<string, 'active' | 'done' | 'failed' | 'fallback'>>({});
	/** Monotonic start time of the agent that is currently streaming. */
	agentStartedAt = $state<Record<string, number>>({});
	agentNames = $derived(this.network?.tools.map((agent) => agent.name) ?? []);
	/** Last single-statement batch result; null until the visitor runs one. */
	batch = $state<BatchResult | null>(null);
	/** Databases an imported script declared beyond the 256-mount cap. */
	discoveredDatabases = $state<DiscoveredDatabase[]>([]);
	/** Empty databases/schemas the visitor attached to this session. */
	attachedDatabases = $state<BatchDatabase[]>([]);
	/** Where a table added from the tree belongs; unplaced tables use the first scope. */
	tablePlacements = $state<Record<string, CatalogTarget>>({});
	batchError = $state<string | null>(null);
	/** Migration safety workspace: deterministic classifier output for non-DBA readers. */
	migrationSql = $state('');
	migrationResult = $state<MigrationAuditResult | null>(null);
	migrationError = $state('');
	migrationBusy = $state(false);
	migrationImporting = $state(false);
	migrationActionNote = $state('');
	migrationActionError = $state('');
	/** Locked six-stage lifecycle for the latest run. */
	stages = $state<Record<string, StageState>>({});
	/** Only non-pending stages, for the existing AgentPipeline pills. */
	lifecycleStatus = $derived(
		Object.fromEntries(
			Object.entries(this.stages).filter(([, state]) => state !== 'pending')
		) as Record<string, 'active' | 'done' | 'failed'>
	);

	get lifecycleStages(): readonly string[] {
		return LIFECYCLE_STAGES;
	}

	#bridge?: WasmBridge;
	#bridgeReady?: Promise<void>;
	#telemetry?: Telemetry;
	#consent?: ConsentGate;
	#runtime?: AgentRuntime;
	#modelPolicy: ModelPolicy | null = null;
	#computeController: AbortController | null = null;
	#assistantController: AbortController | null = null;
	#credentials = new SlyCredentialStore();
	#oauth = new McpOAuthStore();
	#mcp = new MetadataMcpClient({ tokenFor: (endpoint) => this.#mcpTokenFor(endpoint) });
	#mcpCalls = 0;
	#destructiveBlocked = 0;
	/** Counter values when the current run started, so a quiet run reports 0. */
	#runCounters = { mcp: 0, blocked: 0 };
	#mcpActions: McpActionReceipt[] = [];
	#mcpOpenedAt = 0;
	#detectTimer?: ReturnType<typeof setTimeout>;

	// --- state owned by the stores, re-exposed for the page -------------------
	get catalog(): Catalog {
		return this.catalogStore.catalog;
	}
	/**
	 * The tree the panel renders: the preset/MCP federation filtered to the live
	 * flat catalog, plus databases/schemas attached this session.
	 */
	get catalogDatabases(): BatchDatabase[] {
		const base = this.mcpCatalog ?? this.#federatedDatabases();
		return mergeCatalogHierarchy({
			tables: this.catalog.tables,
			databases: base,
			attached: this.attachedDatabases,
			placements: this.tablePlacements,
			fallbackDatabase: this.presetName || 'catalog',
			fallbackDialect: this.presetDialect
		});
	}
	get presets() {
		return this.catalogStore.presets;
	}
	get presetName(): string {
		return this.catalogStore.presetName;
	}
	get sql(): string {
		return this.queries.sql;
	}
	set sql(value: string) {
		this.queries.sql = value;
		// Keep a still-valid selection across keystrokes; only a shorter script
		// forces the index back into range.
		const count = splitStatements(value).length;
		if (this.statementIndex > Math.max(0, count - 1)) {
			this.statementIndex = Math.max(0, count - 1);
		}
		this.#scheduleDetect();
	}
	/** The parsed statements of the editor script; empty for comments only. */
	get statements(): string[] {
		return splitStatements(this.sql);
	}
	/** The selected statement the plan/agent loop sees; raw SQL when unsplit. */
	get activeSql(): string {
		const statements = this.statements;
		if (statements.length === 0) return this.sql;
		return statements[Math.min(this.statementIndex, statements.length - 1)];
	}
	setStatement(index: number): void {
		const count = this.statements.length;
		this.statementIndex = Math.min(Math.max(0, Math.trunc(index)), Math.max(0, count - 1));
	}
	/** The active preset's declared engine; a parsed catalog defaults to Postgres. */
	get presetDialect(): string {
		if (this.catalogStore.dialect) return this.catalogStore.dialect;
		const preset = this.catalogStore.presets.find((entry) => entry.name === this.presetName) as
			| FederatedPreset
			| undefined;
		return preset?.databases?.[0]?.dialect ?? preset?.dialect ?? 'postgres';
	}
	/** The dialect every Wasm call is parameterised with. */
	get resolvedDialect(): string {
		if (this.dialectOverride !== 'auto') return this.dialectOverride;
		return this.dialect?.dialect || this.presetDialect;
	}

	/** Selecting a dialect is a visitor decision; detection yields to it. */
	setDialect(value: 'auto' | SqlDialect): void {
		this.dialectOverride = value;
		if (value === 'auto') this.#scheduleDetect();
	}

	/**
	 * Debounced detectDialect: typing pauses, then the module names the dialect.
	 * Advisory only, so a failure leaves the plan path untouched.
	 */
	#scheduleDetect(): void {
		clearTimeout(this.#detectTimer);
		if (this.dialectOverride !== 'auto' || !this.#bridge || this.#bridge.closed) return;
		this.#detectTimer = setTimeout(() => void this.detectDialect(), 250);
	}

	async detectDialect(): Promise<void> {
		if (this.dialectOverride !== 'auto') return;
		const bridge = this.#bridge;
		if (!bridge || bridge.closed) return;
		// A call() supersedes the in-flight request, so never race a real run.
		if (this.running) return;
		try {
			const call = await bridge.call<DialectDetection>('detectDialect', {
				sql: this.sql,
				dialect: this.dialectOverride,
				catalog: $state.snapshot(this.catalog)
			});
			if (this.dialectOverride === 'auto' && call.result) this.dialect = call.result;
		} catch {
			// Detection is best-effort; computePlan repeats it with the real result.
		}
	}
	get scenarios() {
		return this.queries.scenarios;
	}
	get settings(): InferenceSettings {
		return this.inference.settings;
	}
	get inferenceTarget(): InferenceTarget {
		return this.inference.target;
	}
	get agentSlotCount(): number {
		return this.inference.agentSlotCount;
	}
	get hasInference(): boolean {
		return this.inference.hasInference;
	}
	get failedModels(): Record<string, string> {
		return this.inference.failedModels;
	}
	get toolCallingModels(): string[] {
		return this.#modelPolicy?.tool_calling_models ?? [];
	}
	clearFailedModels(): void {
		this.inference.clearFailedModels();
	}
	/** Effective slot per agent, for the live pipeline labels. */
	get agentModels(): Record<string, string> {
		const trace = this.result?.trace ?? [];
		const byAgent = new Map(trace.map((step) => [step.agent, step]));
		const perAgent = this.inference.agentConfig();
		const base = this.inference.config();
		const out: Record<string, string> = {};
		for (const name of this.agentNames) {
			const step = byAgent.get(name);
			if (step) {
				out[name] = step.provider
					? `${step.mode === 'inference' ? 'LLM SSE' : 'fallback'} · ${step.model ?? step.requestedModel ?? 'proxy default'}`
					: 'local Wasm';
				continue;
			}
			const slot = perAgent[name] ?? base;
			out[name] = slot
				? `${slot.mode === 'byok' ? 'BYOK' : 'router'} · ${slot.model || 'proxy default'}`
				: 'local Wasm';
		}
		return out;
	}

	/** The concrete model the proxy reported for the last run, if any. */
	get resolvedModel(): string {
		return this.result?.trace.find((step) => step.model)?.model ?? '';
	}

	/**
	 * The SQL Assistant's inference: its own slot first, then the default, then
	 * the front agent. The assistant is a UI capability, not a network agent.
	 */
	#assistantConfig(): InferenceConfig | null {
		const slots = this.inference.agentConfig();
		return slots['sql_assistant'] ?? this.inference.config() ?? slots['query_orchestrator'] ?? null;
	}

	/** Which AI the assistant chat runs on, for the panel summary. */
	get assistantModel(): string {
		const slot = this.#assistantConfig();
		return slot ? `${slot.mode === 'byok' ? 'BYOK' : 'router'} · ${slot.model || 'default'}` : 'default';
	}

	/** One lifecycle transition; copied so Svelte sees a new record. */
	#stage(name: string, state: StageState): void {
		this.stages = { ...this.stages, [name]: state };
	}

	#resetStages(): void {
		this.stages = Object.fromEntries(LIFECYCLE_STAGES.map((stage) => [stage, 'pending'])) as Record<
			string,
			StageState
		>;
	}

	/** A failure must not be overwritten by a late success. */
	#finishStage(name: string): void {
		if (this.stages[name] !== 'failed') this.#stage(name, 'done');
	}

	#failActiveStages(): void {
		for (const [name, state] of Object.entries(this.stages)) {
			if (state === 'active') this.#stage(name, 'failed');
		}
	}

	/** Active model slots, with the context windows the picker already learned. */
	#modelSlots(): ModelSlot[] {
		const slots: ModelSlot[] = [];
		const add = (config: InferenceConfig | null): void => {
			if (!config) return;
			slots.push({
				mode: config.mode,
				model: config.model,
				contextTokens: this.inference.contextTokensFor(config.model)
			});
		};
		add(this.inference.config());
		for (const config of Object.values(this.inference.agentConfig())) add(config);
		return slots;
	}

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
		const warm = () =>
			void this.#ensureBridge().then(
				() => this.detectDialect(),
				() => undefined
			);
		// After `load` the first paint is done; a real Compute click still boots
		// it immediately if the visitor gets there first.
		const later = () => setTimeout(warm, 1500);
		if (document.readyState === 'complete') later();
		else window.addEventListener('load', later, { once: true });
	}

	async boot(): Promise<void> {
		try {
			this.inference.restore();
			this.#telemetry = await Telemetry.load();
			this.#consent = new ConsentGate(this.#telemetry);
			this.#consent.subscribe((request) => {
				this.consentRequest = request;
				if (request) this.#stage('consent', 'active');
			});
			const cores = navigator.hardwareConcurrency;
			if (typeof cores === 'number') this.#telemetry.record('os_logical_cores', cores);
			const heapLimit = (performance as Performance & { memory?: { jsHeapSizeLimit: number } }).memory?.jsHeapSizeLimit;
			if (typeof heapLimit === 'number') this.#telemetry.record('js_heap_limit_bytes', heapLimit);
			this.#refreshMetrics();

			const manifest = await getJson<AgentManifest>('/agent-manifest.json');
			const definition = await getJson<NetworkDefinition>(manifest.network.network_definition);
			const extraNetworks = await Promise.all(
				(manifest.networks ?? []).map(async (entry) => ({
					entry,
					definition: await getJson<NetworkDefinition>(entry.network_definition)
				}))
			);

			// One gate for the whole contract set: the manifest and every published
			// network are refused as a pair if they disagree (front agent, limits,
			// artifact, peers), before any model call or worker boot.
			const problems = validateContractSet(manifest, definition);
			for (const { entry, definition: extra } of extraNetworks) {
				if (extra.front_agent !== entry.front_agent) {
					problems.push(
						`network ${entry.name} front_agent disagrees: manifest ${entry.front_agent} vs definition ${extra.front_agent}`
					);
				}
				for (const problem of validateNetwork(extra)) {
					problems.push(`network ${entry.name}: ${problem}`);
				}
			}
			this.contractChecks = problems;
			if (problems.length > 0) {
				this.status = 'error';
				this.problem = `The published contracts were rejected before any execution:\n- ${problems.join('\n- ')}`;
				return;
			}

			this.network = applyLinkOverrides(definition);
			this.#modelPolicy = manifest.inference.model_policy;
			this.inference.migrateModelPolicy(this.#modelPolicy);
			const presetUrls = manifest.cors.documents.filter((path) => path.startsWith('/presets/'));
			this.catalogStore.presets = await Promise.all(presetUrls.map((path) => getJson<Preset>(path)));
			if (this.catalogStore.presets.length > 0) {
				this.catalogStore.selectPreset(this.catalogStore.presets[0].name);
				this.queries.reset(exampleQuery(this.presetName, this.catalog));
			} else {
				this.queries.reset('SELECT 1');
			}

			await this.#rebuildRuntime();
			this.status = 'ready';
			this.#warmBridge();
		} catch (error) {
			this.status = 'error';
			this.problem = error instanceof Error ? error.message : String(error);
		}
	}

	dispose(): void {
		this.#bridge?.terminate();
	}

	/** Switching the catalog also switches the example query, never a stale one. */
	selectPreset(name: string): void {
		this.catalogStore.selectPreset(name);
		this.queries.reset(exampleQuery(this.presetName, this.catalog));
		this.statementIndex = 0;
		this.dialectOverride = 'auto';
		this.dialect = null;
		this.appliedIndexes = [];
		this.appliedCandidates = [];
		this.attachedDatabases = [];
		this.tablePlacements = {};
		this.#scheduleDetect();
	}

	/** Adds a table to the active catalog; the preset becomes a custom draft. */
	addTable(table: CatalogTable, target?: CatalogTarget): void {
		this.catalogStore.addTable(table);
		if (target) this.tablePlacements = { ...this.tablePlacements, [table.name]: target };
	}

	deleteTable(name: string): void {
		this.catalogStore.deleteTable(name);
		if (this.tablePlacements[name]) {
			const placements = { ...this.tablePlacements };
			delete placements[name];
			this.tablePlacements = placements;
		}
	}

	/** Adds an empty database; the tree and batch shape share the same name. */
	attachDatabase(name: string, dialect: string): string | null {
		const clean = name.trim();
		if (!/^[A-Za-z_][A-Za-z0-9_$]*$/.test(clean)) return 'database name must be a valid identifier';
		if (this.catalogDatabases.some((database) => database.name === clean)) {
			return `database "${clean}" already exists`;
		}
		if (this.catalogDatabases.length >= 256) return 'the session already mounts 256 databases';
		this.attachedDatabases = [
			...this.attachedDatabases,
			{ name: clean, dialect, schemas: [{ name: 'public', tables: [] }] }
		];
		return null;
	}

	/** Adds an empty schema to a database that already exists in the tree. */
	addSchema(database: string, name: string): string | null {
		const clean = name.trim();
		if (!/^[A-Za-z_][A-Za-z0-9_$]*$/.test(clean)) return 'schema name must be a valid identifier';
		const found = this.catalogDatabases.find((candidate) => candidate.name === database);
		if (!found) return `database "${database}" is not attached`;
		if (found.schemas.some((schema) => schema.name === clean)) {
			return `schema "${database}.${clean}" already exists`;
		}
		if (found.schemas.length >= 32) return 'a database mounts at most 32 schemas';
		const extra = this.attachedDatabases.find((candidate) => candidate.name === database);
		if (extra) {
			this.attachedDatabases = this.attachedDatabases.map((candidate) =>
				candidate.name === database
					? { ...candidate, schemas: [...candidate.schemas, { name: clean, tables: [] }] }
					: candidate
			);
		} else {
			this.attachedDatabases = [
				...this.attachedDatabases,
				{ name: found.name, dialect: found.dialect, schemas: [{ name: clean, tables: [] }] }
			];
		}
		return null;
	}

	/** Attaches the databases the visitor kept in the selective mount picker. */
	mountDatabases(names: string[]): void {
		for (const name of names.slice(0, 256)) {
			const dialect =
				this.discoveredDatabases.find((database) => database.name === name)?.dialect ?? 'duckdb';
			if (this.attachDatabase(name, dialect)) continue;
			for (const target of Object.values(this.tablePlacements)) {
				if (target.database === name && target.schema !== 'public') {
					this.addSchema(name, target.schema);
				}
			}
		}
	}

	addIndex(table: string, index: CatalogIndex): boolean {
		return this.catalogStore.addIndex(table, index);
	}

	deleteIndex(table: string, name: string): boolean {
		return this.catalogStore.deleteIndex(table, name);
	}

	/** Applies a recommended index to the catalog and recomputes the Wasm plan. */
	async applyRecommendedIndex(index: CatalogIndex): Promise<ApplyIndexResult | null> {
		if (this.running) return null;
		// The engine reports the table exactly as written in SQL (possibly
		// qualified). Never silently retarget a join-table candidate elsewhere.
		const table = index.table;
		if (!table) {
			this.error = {
				kind: 'runtime',
				title: 'Index not applied',
				detail: 'The index candidate carries no target table, so it cannot be attached.',
				canComputeLocally: false
			};
			return null;
		}
		const before = this.result?.plan.before.total;
		if (before === undefined) return null;
		if (!this.catalogStore.hasIndex(table, index.name)) {
			const attached = this.catalogStore.addIndex(table, {
				name: index.name,
				table,
				columns: index.columns,
				...(index.unique === undefined ? {} : { unique: index.unique }),
				...(index.include?.length ? { include: index.include } : {}),
				...(index.covering ? { covering: index.covering } : {})
			});
			if (!attached) {
				this.error = {
					kind: 'runtime',
					title: 'Index not applied',
					detail: `The candidate targets "${table}", which is not mounted in the active catalog.`,
					canComputeLocally: false
				};
				return null;
			}
		}
		const applied = this.result?.plan.candidates?.find((entry) => entry.index.name === index.name);
		await this.computePlan();
		// A failed recompute has no cost to claim; report nothing rather than a fake.
		// The recomputed baseline is the same query against the catalog that now
		// holds the applied index, so it is the real "after" of this action.
		const after = this.result?.plan.before.total;
		if (after === undefined) return null;
		if (applied && !this.appliedCandidates.some((entry) => entry.index.name === applied.index.name)) {
			this.appliedCandidates = [...this.appliedCandidates, applied];
		}
		if (!this.appliedIndexes.includes(index.name)) {
			this.appliedIndexes = [...this.appliedIndexes, index.name];
		}
		return { name: index.name, before, after };
	}

	saveQuery(label?: string): void {
		this.queries.save(label);
	}

	deleteQuery(index: number): void {
		this.queries.delete(index);
	}

	loadQuery(index: number): void {
		this.queries.load(index);
		this.statementIndex = 0;
	}

	/** Parses DDL/CSV inside the worker and adopts the result as the catalog. */
	async parseCatalog(format: 'sql' | 'csv', content: string): Promise<string | null> {
		const result = await this.importCatalog(
			[{ name: `pasted.${format === 'csv' ? 'csv' : 'sql'}`, content }],
			'replace'
		);
		return result.error;
	}

	/**
	 * Parses one or more .sql/.csv files (zip entries included) inside the
	 * worker. `replace` adopts the parsed tables, `merge` only adds new ones.
	 * Nothing is mutated until every file parsed, so a bad file imports nothing.
	 */
	async importCatalog(
		files: CatalogImportFile[],
		mode: CatalogImportMode
	): Promise<CatalogImportResult> {
		const outcome: CatalogImportResult = {
			error: null,
			files: files.length,
			databases: 0,
			tables: 0,
			dialect: ''
		};
		if (files.length === 0) return { ...outcome, error: 'no files were selected' };
		try {
			const bridge = this.#getBridge();
			// classifyScript is a non-batch RPC (512 KiB cap): one call per SQL
			// file, with the counts summed. Nothing is executed.
			let ignored = 0;
			let destructive = 0;
			for (const file of files) {
				if (file.name.toLowerCase().endsWith('.csv')) continue;
				const classified = await bridge.call<ScriptSummary>('classifyScript', { sql: file.content });
				ignored += classified.result?.ignored ?? 0;
				destructive += classified.result?.destructive ?? 0;
			}
			outcome.ignored = ignored;
			outcome.destructive = destructive > 0;
			const tables = new Map<string, CatalogTable>();
			const declared = new Map<string, DiscoveredDatabase>();
			const schemas: SchemaPlacement[] = [];
			const rawPlacements: Record<string, TablePlacement> = {};
			const engines = new Set<string>();

			for (const file of files) {
				const format = file.name.toLowerCase().endsWith('.csv') ? 'csv' : 'sql';
				const content = format === 'sql' ? stripAttachCredentials(file.content) : file.content;
				let declaresDatabase = false;
				let declaresStructure = false;
				if (format === 'sql') {
					const detected = await bridge.call<DialectDetection>('detectDialect', {
						sql: content,
						dialect: ''
					});
					const detectedDialect = detected.result?.dialect ?? '';
					if (detectedDialect) engines.add(detectedDialect);
					const fileDatabases = declaredDatabases(content);
					for (const database of fileDatabases) {
						if (!declared.has(database.name)) declared.set(database.name, database);
					}
					const fileSchemas = declaredSchemas(content);
					schemas.push(...fileSchemas);
					for (const schema of fileSchemas) {
						// `CREATE SCHEMA db.schema` also attaches its database, so a
						// schema-only script can land in a new tree node.
						if (schema.database && !declared.has(schema.database)) {
							declared.set(schema.database, {
								name: schema.database,
								dialect: detectedDialect || 'postgres'
							});
						}
					}
					declaresDatabase =
						fileDatabases.length > 0 || fileSchemas.some((schema) => Boolean(schema.database));
					declaresStructure = declaresDatabase || fileSchemas.length > 0;
					const placements = declaredTableTargets(content);
					Object.assign(rawPlacements, placements);
					// No table target means parseCatalog can only return ErrNoTable;
					// skip it so a database/schema-only script still attaches.
					if (declaresStructure && Object.keys(placements).length === 0) continue;
				}
				try {
					const call = await bridge.call<Catalog>('parseCatalog', {
						format,
						content,
						table: tableNameFor(file.name)
					});
					for (const table of call.result?.tables ?? []) {
						if (!tables.has(table.name)) tables.set(table.name, table);
					}
				} catch (error) {
					const message = error instanceof Error ? error.message : String(error);
					// A database/schema-only script has no CREATE TABLE; not fatal.
					if (format === 'sql' && declaresStructure && /no CREATE TABLE/i.test(message)) continue;
					throw error;
				}
			}

			// A bare `CREATE SCHEMA analytics` targets the first declared or active
			// database; that host is part of this attach.
			if (schemas.some((schema) => !schema.database)) {
				const host = [...declared.keys()][0] ?? this.catalogDatabases[0]?.name;
				if (host && !declared.has(host)) {
					const existing = this.catalogDatabases.find((database) => database.name === host);
					declared.set(host, { name: host, dialect: existing?.dialect ?? 'postgres' });
				}
			}
			if (tables.size === 0 && declared.size === 0) {
				return { ...outcome, error: 'no tables were parsed from that input' };
			}
			const databases = [...declared.values()];
			// `CREATE SCHEMA analytics` (one part) lands in the first declared or
			// active database, matching the engine's session default schema.
			const schemaTargets = schemas
				.map((schema) => ({
					database: schema.database ?? databases[0]?.name,
					schema: schema.schema
				}))
				.filter((target): target is CatalogTarget => Boolean(target.database));

			// One import is one engine. Mixing MySQL and DuckDB tables in a flat
			// catalog would cost them with the wrong physical profile.
			const fileDialect = engines.size === 1 ? [...engines][0] : '';
			if (engines.size > 1 && tables.size > 0) {
				return {
					...outcome,
					error: `these files mix ${[...engines].map(dialectLabel).join(' and ')}; import one engine per catalog or attach them as separate databases.`
				};
			}
			const activeDialect = this.catalogStore.dialect || this.presetDialect;
			if (
				mode === 'merge' &&
				tables.size > 0 &&
				this.catalog.tables.length > 0 &&
				fileDialect &&
				activeDialect &&
				fileDialect !== activeDialect
			) {
				return {
					...outcome,
					error: `This file is ${dialectLabel(fileDialect)}; the active catalog is ${dialectLabel(activeDialect)}. Use "Replace catalog" or attach it as a separate database.`
				};
			}
			// A table-less import has no engine-bearing DDL; name the engine from
			// the declared databases instead of the SQL detector's default.
			const declaredDialects = new Set(
				databases.map((database) => database.dialect).filter((dialect): dialect is string => Boolean(dialect))
			);
			const outcomeDialect =
				tables.size === 0
					? declaredDialects.size === 1
						? [...declaredDialects][0]
						: ''
					: fileDialect;
			outcome.tables = tables.size;
			outcome.databases = databases.length;
			outcome.dialect = outcomeDialect;
			// Set the engine before tables are routed, so the tree badge and the
			// cost profile match the imported file.
			if ((mode === 'replace' || !this.catalogStore.dialect) && outcomeDialect) {
				this.catalogStore.dialect = outcomeDialect;
			}

			this.discoveredDatabases = databases;

			if (mode === 'replace') {
				this.attachedDatabases = [];
				this.tablePlacements = {};
				this.mcpCatalog = null;
				this.catalogStore.presetName = 'custom';
			}
			if (databases.length <= 256) {
				for (const database of databases) {
					this.attachDatabase(database.name, database.dialect ?? 'postgres');
				}
			}
			const placements = this.#resolvePlacements(rawPlacements, databases);
			if (databases.length <= 256) {
				for (const target of Object.values(placements)) {
					if (target.schema !== 'public') this.addSchema(target.database, target.schema);
				}
				for (const target of schemaTargets) {
					if (target.schema !== 'public') this.addSchema(target.database, target.schema);
				}
			}
			if (mode === 'replace') {
				this.tablePlacements = placements;
				this.catalogStore.adopt({ tables: [...tables.values()] });
				this.queries.reset(exampleQuery('custom', this.catalog));
				this.statementIndex = 0;
				this.dialect = null;
				this.#scheduleDetect();
			} else if (tables.size > 0) {
				const merged = new Map(this.catalog.tables.map((table) => [table.name, table] as const));
				for (const table of tables.values()) if (!merged.has(table.name)) merged.set(table.name, table);
				this.tablePlacements = { ...this.tablePlacements, ...placements };
				this.catalogStore.adopt({ tables: [...merged.values()] });
			}

			this.#telemetry?.record('catalog_import_files_count', files.length);
			this.#telemetry?.record('catalog_import_databases_count', databases.length);
			this.#refreshMetrics();
			return outcome;
		} catch (error) {
			return { ...outcome, error: error instanceof Error ? error.message : String(error) };
		}
	}

	#resolvePlacements(
		raw: Record<string, TablePlacement>,
		databases: DiscoveredDatabase[]
	): Record<string, CatalogTarget> {
		const fallback =
			databases[0]?.name ?? this.catalogDatabases[0]?.name ?? (this.presetName || 'catalog');
		const out: Record<string, CatalogTarget> = {};
		for (const [name, target] of Object.entries(raw)) {
			out[name] = { database: target.database ?? fallback, schema: target.schema ?? 'public' };
		}
		return out;
	}

	/**
	 * The catalog a Wasm action reads: the live flat tables plus a qualified
	 * alias per tree placement, so `mart.fct` / `db.mart.fct` resolve in SQL.
	 * Aliases are built per call, so the UI tree still shows each table once.
	 */
	#catalogForWasm(): Catalog {
		return withQualifiedAliases(
			this.catalog.tables,
			this.catalogDatabases,
			this.presetName || 'dalangs'
		);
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
		this.agentStartedAt = {};
		this.batch = null;
		this.discoveredDatabases = [];
		this.batchError = null;
		this.#resetStages();
		// The local path calls no model, so preflight has nothing to reject.
		this.#stage('discovery', 'done');
		this.#stage('preflight', 'done');
		this.#stage('consent', 'done');
		this.#stage('wasm grounding', 'active');
		this.#telemetry.reset();
		// Deterministic local run: no agents, proxy, consent, or sly_data flow, so
		// these facts are genuinely zero (same convention as the orchestrator fallback).
		this.#telemetry.record('total_agent_invocations', 0);
		this.#telemetry.record('delegation_depth', 0);
		this.#telemetry.record('proxy_sse_chunks', 0);
		this.#telemetry.record('proxy_bytes_transferred', 0);
		this.#telemetry.record('sly_data_filtered_fields_count', 0);
		this.#telemetry.record('user_consent_wait_ms', 0);
		this.#telemetry.record('consent_decision', 'not_required');
		this.#refreshMetrics();
		this.#beginRunCounters();

		const meter = new LongTaskMeter();
		meter.start();
		const started = performance.now();
		const controller = new AbortController();
		this.#computeController = controller;
		try {
			this.result = await this.#computeBaseline(controller.signal);
			this.#finishStage('wasm grounding');
			this.#stage('orchestration', 'done');
		} catch (err) {
			this.result = null;
			this.#stage('wasm grounding', 'failed');
			this.error = toRunError(err);
			this.#telemetry.record('operation_outcome_status', this.error.kind === 'cancelled' ? 'cancelled' : 'failed');
		} finally {
			if (this.#computeController === controller) this.#computeController = null;
			meter.stop(this.#telemetry);
			this.#telemetry.record('agent_loop_total_ms', performance.now() - started);
			this.#recordOrchestrationOverhead();
			this.#finishRunCounters();
			this.#stage('outcome audit', 'done');
			this.#refreshMetrics();
			this.running = false;
		}
	}

	/** Deterministic migration audit for the non-DBA workspace tab. */
	async auditMigration(): Promise<void> {
		if (this.migrationBusy) return;
		const sql = this.migrationSql.trim();
		this.migrationError = '';
		this.migrationActionNote = '';
		this.migrationActionError = '';
		if (sql === '') {
			this.migrationError = 'Paste a migration script first.';
			this.migrationResult = null;
			return;
		}
		this.migrationBusy = true;
		try {
			const call = await this.#getBridge().call<ScriptSummary>('classifyScript', { sql });
			if (!call.result) throw new Error('classification returned no result');
			this.migrationResult = summarizeMigration(call.result);
			this.#telemetry?.record('operation_outcome_status', 'success');
		} catch (error) {
			this.migrationResult = null;
			this.migrationError = error instanceof Error ? error.message : String(error);
			this.#telemetry?.record('operation_outcome_status', 'failed');
		} finally {
			this.migrationBusy = false;
		}
	}

	/**
	 * Explicit handoff from Migration Safety to the local ephemeral catalog.
	 * The Go parser only mounts supported DDL/CTAS; destructive statements stay
	 * classified warnings and are never executed against a real database.
	 */
	async importMigrationSchema(mode: 'merge' | 'replace'): Promise<boolean> {
		if (this.migrationImporting) return false;
		if (!this.migrationResult) {
			this.migrationActionError = 'Run the migration audit first.';
			return false;
		}
		this.migrationImporting = true;
		this.migrationActionNote = '';
		this.migrationActionError = '';
		try {
			const result = await this.importCatalog(
				[{ name: 'migration.sql', content: this.migrationSql }],
				mode
			);
			if (result.error) {
				this.migrationActionError = result.error;
				return false;
			}
			const extra = [
				result.destructive
					? 'Destructive statements were classified only and ignored by the catalog parser.'
					: '',
				result.ignored ? `${result.ignored} non-DDL statement(s) were ignored.` : ''
			]
				.filter(Boolean)
				.join(' ');
			this.migrationActionNote =
				`Imported ${result.tables} table(s) into the local catalog using ${mode}.${extra ? ` ${extra}` : ''} Nothing was executed against a database.`;
			return true;
		} catch (error) {
			this.migrationActionError = error instanceof Error ? error.message : String(error);
			return false;
		} finally {
			this.migrationImporting = false;
		}
	}

	/** Standalone audit report; deliberately separate from the plan export bundle. */
	exportMigrationAudit(format: 'json' | 'markdown'): ExportFile | null {
		if (!this.migrationResult) return null;
		const at = new Date().toISOString();
		return format === 'markdown'
			? {
					name: 'migration-audit.md',
					content: migrationAuditMarkdown(this.migrationResult, at)
				}
			: {
					name: 'migration-audit.json',
					content: migrationAuditJson(this.migrationResult, at)
				};
	}

	/**
	 * The deterministic baseline: one computePlan call (compile, dialect and
	 * cost in one round trip), then the same query as a one-statement batch. No
	 * network. Both paths start here so PLAN COST is filled even if a model hangs.
	 */
	async #computeBaseline(signal: AbortSignal): Promise<RunResult> {
		const started = performance.now();
		const bridge = this.#getBridge();
		// $state.snapshot unwraps Svelte's reactive proxies: a proxy cannot be
		// structured-cloned into the Web Worker. `sql` lets the module compile and
		// detect the dialect in the same call; '' means auto.
		const catalog = $state.snapshot(this.#catalogForWasm());
		// The imported/preset catalog knows its engine. Pass it when the visitor
		// left the pill on Auto, so a 200-database DuckDB worksheet is costed with
		// the columnar profile instead of falling back to the row-store default.
		const catalogDialect = this.catalogStore.dialect;
		const call = await bridge.call<RunResult['plan']>(
			'computePlan',
			{
				catalog,
				sql: this.activeSql,
				dialect: this.dialectOverride === 'auto' ? catalogDialect : this.dialectOverride
			},
			signal
		);
		const plan = call.result;
		if (this.dialectOverride === 'auto' && plan.detected_dialect) {
			this.dialect = {
				dialect: plan.detected_dialect,
				confidence: plan.dialect_confidence ?? 0,
				cues: plan.dialect_cues ?? []
			};
		}

		this.#telemetry!.record('wasm_exec_duration_ms', call.meta.wasm_exec_duration_ms);
		this.#telemetry!.record('wasm_linear_memory_pages', call.meta.wasm_linear_memory_pages);
		this.#telemetry!.record('wasm_heap_alloc_bytes', call.meta.wasm_heap_alloc_bytes);
		this.#telemetry!.record('wasm_gc_pause_ms', call.meta.wasm_gc_pause_ms);
		this.#telemetry!.record('wasm_cold_boot_ms', call.meta.wasm_cold_boot_ms);
		this.#telemetry!.record('wasm_parse_lower_ms', call.meta.wasm_parse_lower_ms);
		this.#telemetry!.record('wasm_cost_solve_ms', call.meta.wasm_cost_solve_ms);
		this.#telemetry!.record('go_heap_inuse_bytes', call.meta.go_heap_inuse_bytes);
		this.#telemetry!.record('go_gc_cycles', call.meta.go_gc_cycles);
		this.#telemetry!.record('go_goroutines', call.meta.go_goroutines);
		this.#telemetry!.record('js_wasm_bridge_overhead_ms', call.bridgeOverheadMs);
		this.#telemetry!.record('worker_ipc_bytes_in', call.ipcBytesIn);
		this.#telemetry!.record('worker_ipc_bytes_out', call.ipcBytesOut);
		this.#telemetry!.record('tool_call_count', 1);
		this.#telemetry!.record('operation_outcome_status', 'success');

		// The selected statement as a one-statement plan call; the batch below
		// grounds every statement of the script. Both read the same snapshot.
		await this.#runBaselineBatch(catalog, signal);

		// Use a batch summary only when it belongs to the selected statement. A
		// 12-statement batch returns only the top five, so falling back to [0]
		// would let another statement's verdict overwrite the active plan.
		const summary = this.batch?.top_k_summaries?.find(
			(entry) => entry.statement === this.statementIndex
		);
		const bottleneck = detectBottleneck(plan, summary);
		const projection = projectIndexes(plan);
		return {
			mode: 'deterministic',
			plan,
			bottleneck,
			projection,
			summary: composeSummary(plan, bottleneck, projection),
			trace: [],
			metrics: { invocations: 0, toolCalls: 1, depth: 0, ms: performance.now() - started }
		};
	}

	/**
	 * The batch summaries the front agent may see; undefined until a batch has
	 * run. A method, not an inline read, because the run nulls the field first.
	 */
	#batchSummaries(): PlanSummary[] | undefined {
		return this.batch?.top_k_summaries ?? undefined;
	}

	/**
	 * A batch failure is reported on the batch note and never fails the plan:
	 * Compute Plan keeps the deterministic result the visitor asked for.
	 */
	async #runBaselineBatch(catalog: Catalog, signal: AbortSignal): Promise<void> {
		try {
			const client = new BatchClient(this.#getBridge());
			// The batch grounds the whole script; the plan above shows one statement.
			const statements = this.statements.length > 0 ? this.statements : [this.sql];
			this.batch = await client.run(
				statementsBatch(
					catalog,
					statements,
					this.presetName || 'dalangs',
					this.resolvedDialect
				),
				signal
			);
			if (client.lastMeta) {
				recordBatchMetrics(this.#telemetry!, client.lastMeta);
				if (shouldRecycleWorker(client.lastMeta.wasm_linear_memory_pages)) {
					// A jumbo batch can leave a high-water heap behind. Drop the
					// worker now; #getBridge respawns it lazily on the next call.
					this.#bridge?.terminate();
					this.#bridge = undefined;
					this.#bridgeReady = undefined;
					this.workerReady = false;
				}
			}
			this.discoveredDatabases = this.batch.discovered_databases ?? [];
		} catch (error) {
			// A cancelled plan already reports itself; do not add a batch note.
			if (signal.aborted) return;
			this.batchError = error instanceof Error ? error.message : String(error);
		}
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
		// keeps "Run Agentic Reasoning" usable on a fresh visit with no key, as
		// the spec's default-router check requires.
		this.running = true;
		this.error = null;
		this.agenticFallback = !this.hasInference;
		this.peerResult = null;
		this.agentStatus = {};
		this.agentStartedAt = {};
		this.result = null;
		this.batch = null;
		this.discoveredDatabases = [];
		this.batchError = null;
		this.#resetStages();
		this.#stage('discovery', 'done');
		this.#telemetry.reset();
		this.#refreshMetrics();
		this.#beginRunCounters();

		const meter = new LongTaskMeter();
		meter.start();
		const controller = new AbortController();
		this.#computeController = controller;
		try {
			// Profile 0.3: discovery already ran at boot; preflight runs here,
			// before the first Wasm call or model turn. An unsupported slot
			// fails closed instead of spending a deadline.
			this.#stage('preflight', 'active');
			const refusal = preflightModel(this.#modelPolicy, this.#modelSlots());
			if (refusal) throw new ModelPolicyError(refusal);
			this.#stage('preflight', 'done');
			this.#stage('consent', 'done');

			// Local Wasm grounding runs before the first model turn: the batch
			// summaries are the plan data the front agent is allowed to see.
			this.#stage('wasm grounding', 'active');
			try {
				this.result = await this.#computeBaseline(controller.signal);
				this.#finishStage('wasm grounding');
			} catch (error) {
				// a bad query is reported by the run itself; a visitor cancel must
				// reach the outer catch so the UI says "Run cancelled" instead of
				// silently stopping in the Wasm phase.
				this.#stage('wasm grounding', 'failed');
				if (controller.signal.aborted || isAbort(error)) throw error;
			}
			if (controller.signal.aborted) return;

			this.#stage('orchestration', 'active');
			const result = await this.#runtime.run({
				query: this.activeSql,
				// Same catalog shape the local baseline uses: the flat tables plus
				// the qualified `db.schema.table` aliases. Sending the flat catalog
				// here made a federated query fail with "table is not in the
				// catalog" inside the agent's run_cost_model call, while Compute
				// Plan — which does send the aliases — succeeded.
				catalog: $state.snapshot(this.#catalogForWasm()),
				preset: this.presetName,
				// A failed batch leaves the run with the query alone.
				planSummary: this.#batchSummaries()
			});
			this.result = result;
			this.#stage('orchestration', 'done');
			// A provider that answered with an error is a fallback too, and the
			// banner must say why instead of implying the model reasoned.
			this.agenticFallback = !this.hasInference || Boolean(result.fallbackReason);
			// A rate-limited, missing or tool-calling-incapable model must not stay
			// selectable as if it were a full agent-loop model.
			if (
				result.fallbackReason &&
				/HTTP (404|429)\b|exceeded max_turns|rejected by its schema|repeated the same tool call|no schema-valid output|streamed no SSE chunks/i.test(
					result.fallbackReason
				)
			) {
				const failed =
					this.inference.settings.routerModel.trim() ||
					result.trace.find((step) => step.model)?.model ||
					'';
				if (failed) this.inference.markModelFailed(failed, result.fallbackReason);
			}
		} catch (error) {
			this.error = toRunError(error);
			if (error instanceof ModelPolicyError) {
				this.#telemetry.record('operation_outcome_status', 'failed');
			}
			this.#failActiveStages();
			// Whatever was mid-flight is the one that failed.
			for (const [name, status] of Object.entries(this.agentStatus)) {
				if (status === 'active') this.agentStatus = { ...this.agentStatus, [name]: 'failed' };
			}
		} finally {
			if (this.#computeController === controller) this.#computeController = null;
			meter.stop(this.#telemetry);
			this.#recordOrchestrationOverhead();
			this.#finishRunCounters();
			this.#stage('outcome audit', 'done');
			this.#refreshMetrics();
			this.running = false;
		}
	}

	/** Time the loop spent outside Wasm and the model, measured once per run. */
	#recordOrchestrationOverhead(): void {
		if (!this.#telemetry) return;
		const total = Number(this.#telemetry.value('agent_loop_total_ms') ?? 0);
		if (total <= 0) return;
		const llm = Number(this.#telemetry.value('llm_inference_ms') ?? 0);
		const wasm = Number(this.#telemetry.value('wasm_exec_duration_ms') ?? 0);
		const bridge = Number(this.#telemetry.value('js_wasm_bridge_overhead_ms') ?? 0);
		this.#telemetry.record('orchestration_overhead_ms', Math.max(0, total - llm - wasm - bridge));
	}

	cancel(): void {
		this.#computeController?.abort('cancelled by the visitor');
		this.#computeController = null;
		this.#assistantController?.abort('cancelled by the visitor');
		this.#assistantController = null;
		this.#runtime?.cancel();
	}

	/**
	 * SQL Assistant: the same inference client as the agents, but one plain
	 * chat turn over the system prompt, the bounded catalog context and the
	 * last six messages. A key only ever travels in the Authorization header.
	 */
	async askAssistant(text: string): Promise<void> {
		const question = text.trim();
		if (!question || this.assistantBusy) return;
		const config = this.#assistantConfig();
		if (!config) {
			this.assistantError = 'Configure inference or BYOK in Settings to use the SQL Assistant.';
			return;
		}
		this.assistantError = '';
		this.assistantBusy = true;
		this.#recordContact(
			endpointOrigin(config.endpoint),
			config.mode === 'byok' ? 'SQL assistant · BYOK' : 'SQL assistant · default proxy'
		);
		const controller = new AbortController();
		this.#assistantController = controller;
		const history = trimAssistantHistory(this.assistantMessages);
		this.assistantMessages = [
			...history,
			{ role: 'user', content: question },
			{ role: 'assistant', content: '' }
		];
		const messages: ChatMessage[] = [
			{ role: 'system', content: ASSISTANT_SYSTEM_PROMPT },
			{
				role: 'system',
				// The chat reads the engine's own summary; it never computes one.
				content: buildAssistantContext({
					catalog: this.catalog,
					dialect: this.resolvedDialect,
					sql: this.activeSql,
					planSummary:
						this.batch?.top_k_summaries?.find(
							(entry) => entry.statement === this.statementIndex
						) ?? this.batch?.top_k_summaries?.[0]
				})
			},
			...history,
			{ role: 'user', content: question }
		];
		try {
			const result = await streamChat(config, messages, [], {
				signal: controller.signal,
				ttftTimeoutMs: 45_000,
				idleTimeoutMs: 15_000,
				onDelta: (delta) => {
					const last = this.assistantMessages.at(-1);
					if (last?.role !== 'assistant') return;
					this.assistantMessages = [
						...this.assistantMessages.slice(0, -1),
						{ ...last, content: last.content + delta }
					];
				}
			});
			if (result.text.trim() === '' && !controller.signal.aborted) {
				this.assistantMessages = this.assistantMessages.slice(0, -1);
				this.assistantError = 'The assistant returned no text.';
			}
		} catch (error) {
			const last = this.assistantMessages.at(-1);
			if (last?.role === 'assistant' && last.content === '') {
				this.assistantMessages = this.assistantMessages.slice(0, -1);
			}
			if (!controller.signal.aborted) {
				this.assistantError = error instanceof Error ? error.message : String(error);
			}
		} finally {
			if (this.#assistantController === controller) this.#assistantController = null;
			this.assistantBusy = false;
			this.assistantMessages = trimAssistantHistory(this.assistantMessages);
		}
	}

	/** Loads a suggested statement for review; it never runs automatically. */
	loadAssistantSql(sql: string): void {
		this.sql = sql;
		this.statementIndex = 0;
	}

	async askPeer(): Promise<void> {
		if (!this.#runtime) return;
		this.error = null;
		this.peerResult = null;
		const refusal = preflightModel(this.#modelPolicy, this.#modelSlots());
		if (refusal) {
			this.error = toRunError(new ModelPolicyError(refusal));
			this.#telemetry?.record('operation_outcome_status', 'failed');
			return;
		}
		try {
			this.peerResult = await this.#runtime.callPeer({
				query: this.activeSql,
				// A peer can answer a query before a plan exists; say so instead
				// of leaving Ask Peer Network disabled until Compute was pressed.
				planSummary: this.result?.summary.plan_summary ?? 'No plan computed yet.',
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

	get declaredMcpServers(): string[] {
		const mcp = (this.network as unknown as { mcp?: { servers?: string[] } } | null)?.mcp;
		const declared = Array.isArray(mcp?.servers)
			? mcp.servers.filter((s): s is string => typeof s === 'string')
			: [];
		const origin = typeof location === 'undefined' ? undefined : location.origin;
		// `/api/mcp` resolves against the same base as the router; absolute peers
		// stay untouched. Consent still runs before any contact.
		return declared.map((server) =>
			resolveDeclaredServer(server, this.inference.defaultRouterEndpoint, origin)
		);
	}

	async approveMcpDiscovery(rawUrl: string, token?: string): Promise<void> {
		let target: string;
		try {
			target = validateMcpUrl(rawUrl);
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			// The raw string may embed credentials: never copy it into the audit log.
			this.#recordConsent('mcp_discovery', '(invalid endpoint)', 'denied');
			this.mcpNote = `Fail-closed: ${detail}`;
			this.#refreshMetrics();
			return;
		}

		if (!this.#consent) {
			this.mcpNote = 'Fail-closed: consent gate unavailable.';
			return;
		}
		// One consent flow, before any network contact: the dialog names the
		// destination origin and the closed tool allowlist.
		const origin = new URL(target).origin;
		let decision: ConsentDecision;
		try {
			decision = await this.#consent.request({
				kind: 'mcp_discovery',
				title: `Discover MCP server at ${origin}?`,
				detail: `This contacts ${origin} with JSON-RPC initialize + tools/list. Only ${MCP_ALLOWED_TOOLS.join(', ')} are allowed; no raw row data is requested.`,
				target: origin,
				arguments: { endpoint: target, allowed_tools: [...MCP_ALLOWED_TOOLS] }
			});
		} catch (error) {
			this.mcpNote = `Fail-closed: ${error instanceof Error ? error.message : String(error)}`;
			return;
		}
		if (decision === 'denied') {
			this.mcpNote = `Fail-closed: MCP discovery denied for ${origin}.`;
			this.#refreshMetrics();
			return;
		}

		// Destination-scoped: keyed by the exact endpoint, stored only after consent.
		if (token?.trim()) this.#credentials.set(target, token.trim());
		this.#recordContact(origin, 'MCP discovery');
		this.mcpNote = 'Discovering tools…';
		const before = this.#mcp.requests;
		try {
			const server = await this.#withMcpAuth(target, () => this.#mcp.discover(target));
			this.#recordMcpCalls(before);
			this.mcpServers = [...this.mcpServers.filter((entry) => entry.url !== server.url), server];
			this.mcpResult = null;
			const count = server.tools.length;
			this.mcpNote =
				count === 0
					? `MCP ${server.name ?? origin} connected, but it exposes neither ${MCP_ALLOWED_TOOLS.join(' nor ')}.`
					: `MCP ${server.name ?? target}: ${count} metadata tool${count === 1 ? '' : 's'} discovered.`;
			// Rebuild so the model can call the newly discovered read tools.
			if (!this.running) await this.#rebuildRuntime();
		} catch (error) {
			this.#recordMcpCalls(before);
			this.mcpNote = `Fail-closed: ${error instanceof Error ? error.message : String(error)}`;
		} finally {
			this.#refreshMetrics();
		}
	}

	/** OAuth access token when unexpired, else the manual token; exact endpoint only. */
	#mcpTokenFor(endpoint: string): string | undefined {
		const entry = this.#oauth.get(endpoint);
		if (entry && (entry.tokens.expiresAt === undefined || entry.tokens.expiresAt > Date.now())) {
			return entry.tokens.accessToken;
		}
		return this.#credentials.get(endpoint);
	}

	async #refreshOAuth(endpoint: string): Promise<void> {
		const entry = this.#oauth.get(endpoint);
		const refreshToken = entry?.tokens.refreshToken;
		if (!entry || !refreshToken) {
			throw new Error('MCP OAuth refresh failed; sign in again');
		}
		try {
			const tokens = await refreshAccessToken({
				meta: entry.meta,
				clientId: entry.clientId,
				refreshToken
			});
			this.#oauth.set(endpoint, {
				...entry,
				tokens: { ...tokens, refreshToken: tokens.refreshToken ?? refreshToken }
			});
		} catch {
			this.#oauth.clear(endpoint);
			throw new Error('MCP OAuth refresh failed; sign in again');
		}
	}

	/**
	 * Proactive refresh before expiry plus one refresh-and-retry when the MCP
	 * server refuses with 401/403. A timeout or unknown outcome never retries.
	 */
	async #withMcpAuth<T>(endpoint: string, fn: () => Promise<T>): Promise<T> {
		if (this.#oauth.needsRefresh(endpoint) && this.#oauth.get(endpoint)?.tokens.refreshToken) {
			await this.#refreshOAuth(endpoint);
		}
		try {
			return await fn();
		} catch (error) {
			if (
				error instanceof McpMetadataError &&
				error.code === 'auth' &&
				error.outcome !== 'unknown_outcome' &&
				this.#oauth.get(endpoint)?.tokens.refreshToken
			) {
				await this.#refreshOAuth(endpoint);
				return await fn();
			}
			throw error;
		}
	}

	/**
	 * Interactive OAuth 2.1 Authorization Code + PKCE sign-in for an MCP server.
	 * Explicit consent precedes any network contact; the popup opens before the
	 * metadata awaits so blockers allow it. Tokens stay in this tab's memory,
	 * scoped to the exact endpoint, and are never logged or placed in a URL
	 * beyond the short-lived authorization code the static callback strips.
	 */
	async authorizeMcpOAuth(rawUrl: string): Promise<void> {
		let target: string;
		try {
			target = validateMcpUrl(rawUrl);
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			this.#recordConsent('mcp_discovery', '(invalid endpoint)', 'denied');
			this.mcpNote = `Fail-closed: ${detail}`;
			this.#refreshMetrics();
			return;
		}
		if (!this.#consent) {
			this.mcpNote = 'Fail-closed: consent gate unavailable.';
			this.#refreshMetrics();
			return;
		}
		const origin = new URL(target).origin;
		const redirectUri = `${location.origin}/mcp-oauth-callback.html`;
		let decision: ConsentDecision;
		try {
			decision = await this.#consent.request({
				kind: 'mcp_discovery',
				title: `Sign in to MCP server at ${origin}?`,
				detail: `Contacts ${origin} and its authorization server for OAuth 2.1 authorization code + PKCE. Tokens stay in this tab’s memory and are attached only to requests to this exact MCP endpoint.`,
				target: origin,
				arguments: { endpoint: target, grant: 'oauth2_pkce', redirect_uri: redirectUri }
			});
		} catch (error) {
			this.mcpNote = `Fail-closed: ${error instanceof Error ? error.message : String(error)}`;
			this.#refreshMetrics();
			return;
		}
		if (decision === 'denied') {
			this.mcpNote = `Fail-closed: MCP OAuth sign-in denied for ${origin}.`;
			this.#refreshMetrics();
			return;
		}

		let popup: Window | null = null;
		try {
			popup = window.open('about:blank', 'dalangs-mcp-oauth', 'width=520,height=640');
			if (!popup) {
				this.mcpNote = 'Fail-closed: the sign-in popup was blocked';
				return;
			}
			this.#recordContact(origin, 'MCP OAuth');
			const meta = await discoverOAuth(target);
			this.#recordContact(new URL(meta.issuer).origin, 'MCP OAuth');
			const clientId = await registerClient(meta, redirectUri);
			const pkce = await createPkce();
			popup.location.href = buildAuthorizeUrl(meta, clientId, redirectUri, pkce);
			const code = await this.#awaitOAuthCode(popup, pkce.state);
			const tokens = await exchangeCode({
				meta,
				clientId,
				redirectUri,
				code,
				verifier: pkce.verifier
			});
			this.#oauth.set(target, { tokens, clientId, meta });
			this.mcpNote = `Signed in to ${origin}. Tokens are kept in this tab’s memory.`;
			// The OAuth consent above already named this origin; discover the server
			// and its closed metadata tool allowlist without a second prompt.
			this.#recordContact(origin, 'MCP discovery');
			this.mcpNote = 'Discovering tools…';
			const before = this.#mcp.requests;
			try {
				const server = await this.#withMcpAuth(target, () => this.#mcp.discover(target));
				this.#recordMcpCalls(before);
				this.mcpServers = [...this.mcpServers.filter((entry) => entry.url !== server.url), server];
				this.mcpResult = null;
				const count = server.tools.length;
				this.mcpNote =
					count === 0
						? `MCP ${server.name ?? origin} connected, but it exposes neither ${MCP_ALLOWED_TOOLS.join(' nor ')}.`
						: `MCP ${server.name ?? target}: ${count} metadata tool${count === 1 ? '' : 's'} discovered.`;
				if (!this.running) await this.#rebuildRuntime();
			} catch (error) {
				this.#recordMcpCalls(before);
				this.mcpNote = `Fail-closed: ${error instanceof Error ? error.message : String(error)}`;
			}
		} catch (error) {
			this.mcpNote = `Fail-closed: ${error instanceof Error ? error.message : String(error)}`;
		} finally {
			try {
				popup?.close();
			} catch {
				// A popup already on another origin may refuse close(); nothing else to do.
			}
			this.#refreshMetrics();
		}
	}

	/** Waits for the same-origin callback message from the popup holding this state. */
	#awaitOAuthCode(popup: Window, expectedState: string): Promise<string> {
		return new Promise<string>((resolve, reject) => {
			let settled = false;
			let timer: ReturnType<typeof setTimeout> | undefined;
			let poll: ReturnType<typeof setInterval> | undefined;
			const cleanup = () => {
				window.removeEventListener('message', onMessage);
				if (timer !== undefined) clearTimeout(timer);
				if (poll !== undefined) clearInterval(poll);
			};
			const fail = (message: string) => {
				if (settled) return;
				settled = true;
				cleanup();
				reject(new Error(message));
			};
			const succeed = (code: string) => {
				if (settled) return;
				settled = true;
				cleanup();
				resolve(code);
			};
			const onMessage = (event: MessageEvent) => {
				if (event.origin !== window.location.origin) return;
				if (event.source !== popup) return;
				const data = event.data as {
					type?: unknown;
					code?: unknown;
					state?: unknown;
					error?: unknown;
				} | null;
				if (!data || data.type !== 'dalangs-mcp-oauth') return;
				if (typeof data.state !== 'string' || data.state !== expectedState) {
					fail('OAuth state mismatch; sign-in rejected');
					return;
				}
				if (data.error) {
					const code =
						String(data.error)
							.replace(/[^A-Za-z0-9._-]/g, '')
							.slice(0, 64) || 'unknown';
					fail(`authorization declined: ${code}`);
					return;
				}
				if (typeof data.code !== 'string' || data.code === '') {
					fail('OAuth callback carried no authorization code');
					return;
				}
				succeed(data.code);
			};
			timer = setTimeout(() => fail('OAuth sign-in timed out'), 120_000);
			poll = setInterval(() => {
				if (popup.closed) fail('OAuth sign-in window was closed');
			}, 500);
			window.addEventListener('message', onMessage);
		});
	}

	/**
	 * Executes one MCP read tool after validating its schema and asking the
	 * visitor. The consent dialog shows the destination and the exact arguments;
	 * a denied call never reaches the network.
	 */
	async callMcpTool(serverUrl: string, toolName: string, args: unknown): Promise<void> {
		await this.executeMcpTool(serverUrl, toolName, args);
	}

	/** Shared by the manual dialog and the model's MCP tool calls. */
	async executeMcpTool(serverUrl: string, toolName: string, args: unknown): Promise<McpCallResult> {
		const server = this.mcpServers.find((entry) => entry.url === serverUrl);
		const tool = server?.tools.find((entry) => entry.name === toolName);
		const refuse = (detail: string): McpCallResult => {
			const result = { server: serverUrl, tool: toolName, outcome: 'refused' as const, detail };
			this.mcpResult = result;
			this.mcpNote = `Fail-closed: ${detail}`;
			this.#refreshMetrics();
			return result;
		};
		if (!server || !tool) return refuse('server or tool is no longer available');
		// Closed allowlist, checked before consent and before the request.
		if (!(MCP_ALLOWED_TOOLS as readonly string[]).includes(toolName)) {
			return refuse(`tool "${toolName}" is outside the metadata allowlist`);
		}
		const problems = validateAgainst(tool.inputSchema, args);
		if (problems.length > 0) return refuse(`arguments rejected: ${problems.join('; ')}`);
		if (!this.#consent) return refuse('consent gate unavailable');
		let decision: ConsentDecision;
		try {
			decision = await this.#consent.request({
				kind: 'mcp_tool_call',
				title: `Call MCP tool "${tool.name}"?`,
				detail:
					'This sends the arguments below to the third-party MCP server at this exact endpoint. A token stored for that destination is attached only to this request; no peer or LLM payload and no sly_data are attached.',
				target: server.url,
				arguments: args
			});
		} catch (error) {
			return refuse(error instanceof Error ? error.message : String(error));
		}
		if (decision === 'denied') return refuse('visitor declined');
		this.#recordContact(new URL(server.url).origin, 'MCP tool call');
		this.mcpNote = `Calling ${tool.name}…`;
		const before = this.#mcp.requests;
		// The allowlisted tools are read-only metadata, so a 401/403 refusal may
		// be retried once after a token refresh. Timeouts and unknown outcomes
		// still return from call() without throwing and are never retried.
		let result: McpCallResult;
		try {
			result = await this.#withMcpAuth(server.url, async () => {
				const attempt = await this.#mcp.call(server, tool.name, args);
				if (attempt.outcome === 'refused' && attempt.code === 'auth') {
					throw new McpMetadataError(
						attempt.detail ?? `MCP ${tool.name} requires authorization`,
						'auth',
						'refused',
						attempt.status ?? 0,
						attempt.requestId
					);
				}
				return attempt;
			});
		} catch (error) {
			result = {
				outcome: 'refused',
				detail: error instanceof Error ? error.message : String(error),
				code: error instanceof McpMetadataError ? error.code : 'auth'
			};
		}
		this.#recordMcpCalls(before);
		this.mcpResult = { server: server.url, tool: tool.name, ...result };
		if (result.outcome === 'unknown_outcome') {
			// A dispatched call that timed out may have run: never report success.
			this.#telemetry?.record('operation_outcome_status', 'unknown_outcome');
		}
		if (result.outcome === 'answered' && !result.isError && result.text) {
			if (tool.name === 'introspect_catalog') this.#adoptMcpCatalog(result.text);
			if (tool.name === 'explain_plan') {
				const parsed = parseExplainPayload(result.text);
				if ('error' in parsed) this.mcpNote = `Fail-closed: ${parsed.error}`;
				else {
					this.mcpPlan = parsed.plan;
					this.mcpNote = 'MCP explain_plan returned plan metadata.';
				}
			}
		}
		if (result.outcome !== 'answered') this.mcpNote = `Fail-closed: ${result.detail ?? result.outcome}.`;
		else if (result.isError) this.mcpNote = `MCP ${tool.name}: tool reported an error.`;
		this.#refreshMetrics();
		return result;
	}

	/** introspect_catalog is metadata-only, so the result is safe to adopt. */
	#adoptMcpCatalog(text: string): void {
		const parsed = parseIntrospectPayload(text);
		if ('error' in parsed) {
			this.mcpNote = `Fail-closed: ${parsed.error}`;
			return;
		}
		this.mcpCatalog = parsed.databases;
		const catalog = flattenCatalog(parsed.databases);
		if (catalog.tables.length === 0) {
			this.mcpNote = 'Fail-closed: introspect_catalog returned no usable tables.';
			return;
		}
		this.catalogStore.adopt(catalog);
		this.queries.reset(exampleQuery('custom', this.catalog));
		this.statementIndex = 0;
		this.dialect = null;
		this.#scheduleDetect();
		this.mcpNote = `MCP catalog adopted: ${parsed.databases.length} database(s), ${catalog.tables.length} table(s).`;
	}

	/** Opens the write/destructive confirmation with the exact DDL and origin. */
	async requestMcpApply(): Promise<void> {
		const ddl = (this.result?.summary.export_sql ?? this.result?.plan.exportSql ?? '').trim();
		if (!ddl) {
			this.mcpNote = 'Compute a plan first; there is no DDL to apply.';
			return;
		}
		const server = this.mcpServers.find((entry) =>
			entry.tools.some((tool) => tool.name === 'explain_plan')
		);
		if (!server) {
			this.mcpNote = 'Connect an MCP server that exposes explain_plan before applying.';
			return;
		}
		const origin = new URL(server.url).origin;
		// The Go engine owns classification; an unreadable verdict fails closed
		// as destructive instead of falling back to a TypeScript heuristic.
		let classification: StatementClass = 'destructive';
		try {
			const call = await this.#actions.call<ScriptSummary>('classifyScript', { sql: ddl });
			const verdict = scriptClassification(call.result);
			if (verdict) classification = verdict;
			else this.mcpNote = 'Fail-closed: the engine returned no statement verdicts; this DDL is treated as destructive.';
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			this.mcpNote = `Fail-closed: the engine could not classify this DDL (${detail}); treating it as destructive.`;
		}
		const request: ApplyRequest = {
			server: server.url,
			origin,
			ddl,
			classification,
			// Bind the proposal the visitor reviews to the receipt it produces.
			requestId: crypto.randomUUID(),
			argsDigest: argsDigest({ server: server.url, origin, ddl, classification })
		};
		// The modal shows target, origin and exact DDL; reject a malformed
		// request before it can be displayed or confirmed.
		const problems = validateApplyRequest(request);
		if (problems.length > 0) {
			this.mcpNote = `Fail-closed: ${problems.join('; ')}`;
			return;
		}
		this.mcpApply = request;
		// Start the consent-wait clock for the write/destructive decision.
		this.#mcpOpenedAt = performance.now();
	}

	async confirmMcpApply(mode: 'dry-run' | 'write'): Promise<void> {
		const request = this.mcpApply;
		if (!request) return;
		this.mcpApply = null;
		this.#recordConsent('write_local_site_action', request.server, 'granted', request.requestId);
		if (mode === 'dry-run') {
			// Read-only: explain_plan returns metadata and executes nothing.
			const result = await this.executeMcpTool(request.server, 'explain_plan', {
				sql: request.ddl,
				dry_run: true
			});
			this.#recordAction(request, result.outcome, result.requestId);
			if (result.requestId !== undefined) {
				this.mcpNote = `${this.mcpNote} (JSON-RPC request ${result.requestId})`.trim();
			}
			return;
		}
		if (request.classification === 'read') {
			this.mcpNote = 'This statement is a read; use DRY-RUN EXPLAIN instead.';
			return;
		}
		this.#blockWrite(request);
	}

	cancelMcpApply(): void {
		const request = this.mcpApply;
		this.mcpApply = null;
		if (request) this.#recordConsent('write_local_site_action', request.server, 'denied', request.requestId);
		if (request && request.classification !== 'read') this.#blockWrite(request);
	}

	/**
	 * The metadata-only bridge has no allowlisted write tool, so a confirmed
	 * write is counted and refused: nothing is dispatched and no retry exists.
	 */
	#blockWrite(request: ApplyRequest): void {
		this.#destructiveBlocked++;
		this.#recordAction(request, 'refused');
		this.#telemetry?.record('destructive_statements_blocked_count', this.#destructiveBlocked);
		this.mcpNote = `Fail-closed: ${request.classification} statement blocked. The metadata-only bridge exposes no write tool; nothing was executed and no retry was attempted.`;
		this.#refreshMetrics();
	}

	/** One proposal -> outcome binding, kept for the export receipt. */
	#recordAction(request: ApplyRequest, outcome: string, jsonRpcId?: number): void {
		const receipt = actionReceipt(request, outcome);
		this.mcpApplyReceipt = { ...receipt, ...(jsonRpcId === undefined ? {} : { json_rpc_id: jsonRpcId }) };
		this.#mcpActions = [...this.#mcpActions, receipt];
	}

	#recordMcpCalls(before: number): void {
		const made = this.#mcp.requests - before;
		if (made <= 0) return;
		this.#mcpCalls += made;
		this.#telemetry?.record('mcp_calls_count', this.#mcpCalls);
	}

	/** Client-side export: no server round trip and no credential read. */
	exportFiles(): ExportFile[] | null {
		if (!this.result) {
			this.#telemetry?.record('export_receipt_status', 'blocked');
			return null;
		}
		const bundle = buildExportBundle({
			plan: this.result.plan,
			projection: this.result.projection,
			summary: this.result.summary,
			dialect: this.resolvedDialect,
			model: {
				mode: this.result.mode,
				model: this.resolvedModel,
				router: this.inferenceTarget
			},
			actions: [...this.#mcpActions],
			audit: {
				consent_decisions: this.consentLog,
				mcp_calls_count: this.#mcpCalls,
				destructive_statements_blocked_count: this.#destructiveBlocked,
				operation_outcome_status: this.metric('operation_outcome_status') ?? null,
				resolved_model: this.resolvedModel,
				lifecycle: this.stages
			}
		});
		// The receipt exists only when a plan does; report it as emitted, not inferred.
		this.#telemetry?.record('export_receipt_status', 'ready');
		return bundleFiles(bundle);
	}

	/** DDL of the active catalog, flat or federated, generated client-side. */
	exportSchemaFile(): ExportFile | null {
		if (this.catalog.tables.length === 0 && !this.#federatedDatabases()?.length) return null;
		return {
			name: 'schema.sql',
			content: buildSchemaSql({
				catalog: this.catalog,
				databases: this.#federatedDatabases(),
				databaseName: this.presetName || 'dalangs',
				dialect: this.resolvedDialect
			})
		};
	}

	#federatedDatabases() {
		const preset = this.catalogStore.presets.find((entry) => entry.name === this.presetName) as
			| FederatedPreset
			| undefined;
		return preset?.databases ?? null;
	}

	denyMcpDiscovery(rawUrl: string): void {
		let normalized = '(invalid endpoint)';
		try {
			normalized = validateMcpUrl(rawUrl);
		} catch {
			// An invalid URL is still a refusal, but it must not reach the log raw.
		}
		this.#recordConsent('mcp_discovery', normalized, 'denied');
		this.mcpNote = `Fail-closed: MCP discovery denied for ${normalized}.`;
		this.#refreshMetrics();
	}

	/** Opens the MCP dialog and starts the consent wait clock. */
	beginMcpDialog(): void {
		this.mcpNote = '';
		this.#mcpOpenedAt = performance.now();
	}

	/** Deduped, capped record of every origin this session reached. */
	#recordContact(origin: string, purpose: string): void {
		if (!origin) return;
		const existing = this.contactedOrigins.find(
			(entry) => entry.origin === origin && entry.purpose === purpose
		);
		if (existing) {
			this.contactedOrigins = this.contactedOrigins.map((entry) =>
				entry === existing ? { ...entry, count: entry.count + 1 } : entry
			);
			return;
		}
		if (this.contactedOrigins.length >= 12) return;
		this.contactedOrigins = [...this.contactedOrigins, { origin, purpose, count: 1 }];
	}

	/** A run that never incremented a counter still reports a real 0. */
	#beginRunCounters(): void {
		this.#runCounters = { mcp: this.#mcpCalls, blocked: this.#destructiveBlocked };
	}

	#finishRunCounters(): void {
		if (this.#mcpCalls === this.#runCounters.mcp) this.#telemetry?.record('mcp_calls_count', 0);
		if (this.#destructiveBlocked === this.#runCounters.blocked) {
			this.#telemetry?.record('destructive_statements_blocked_count', 0);
		}
	}

	#recordConsent(kind: ConsentKind, target: string, decision: ConsentDecision, requestId?: string): void {
		const waitMs = this.#mcpOpenedAt > 0 ? performance.now() - this.#mcpOpenedAt : 0;
		this.#mcpOpenedAt = 0;
		this.#consent?.record(decision, waitMs);
		this.#finishStage('consent');
		this.consentLog = [
			{ at: new Date().toISOString(), kind, target, decision, ...(requestId ? { requestId } : {}) },
			...this.consentLog
		].slice(0, 20);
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
		this.#finishStage('consent');
	}

	async saveSettings(next: InferenceSettings): Promise<void> {
		this.inference.settings = next;
		this.inference.persist();
		await this.#rebuildRuntime();
	}

	async #rebuildRuntime(): Promise<void> {
		if (!this.network || !this.#telemetry || !this.#consent) return;

		await this.inference.refresh();
		const peer = this.network.peers[0];
		const mcpTools = this.mcpServers.flatMap((server) =>
			server.tools.map((tool) => ({
				functionName: mcpFunctionName(server, tool.name),
				server: server.url,
				tool: tool.name,
				description: `${tool.description ?? tool.name} (MCP server ${server.name ?? new URL(server.url).hostname})`,
				inputSchema: tool.inputSchema as Record<string, unknown>
			}))
		);
		this.#runtime = new AgentRuntime({
			network: this.network,
			actions: this.#actions,
			metrics: this.#telemetry,
			consent: this.#consent,
			inference: this.inference.config(),
			agentInference: this.inference.agentConfig(),
			peerFallback: peer ? `/peers/${peer.id}/agent-manifest.json` : undefined,
			// A free peer model can need longer than a manifest fetch. The call is
			// still bounded and reports unknown_outcome instead of retrying.
			peerTimeoutMs: 100_000,
			mcpTools,
			callMcp: (server, tool, args) => this.executeMcpTool(server, tool, args),
			onContact: (origin, purpose) => this.#recordContact(origin, purpose),
			onProgress: ({ agent, status }) => {
				this.agentStatus = { ...this.agentStatus, [agent]: status };
				// A live clock on the active pill: a 60s model turn must not look
				// like a frozen UI.
				const startedAt = { ...this.agentStartedAt };
				if (status === 'active') startedAt[agent] = performance.now();
				else delete startedAt[agent];
				this.agentStartedAt = startedAt;
				// Stage boundaries are the only in-run emission points, so snapshot there.
				this.#refreshMetrics();
			}
		});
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

/** A file basename becomes the CSV table name, sanitized to one identifier. */
function tableNameFor(name: string): string {
	const base = (name.split(/[\\/]/).pop() ?? name).replace(/\.[^.]+$/, '');
	const clean = base.replace(/[^A-Za-z0-9_$]/g, '_');
	return /^[A-Za-z_]/.test(clean) ? clean : `t_${clean}`;
}

/** Model-facing function names are unique per host + tool, without slashes. */
function mcpFunctionName(server: McpServer, tool: string): string {
	const host = new URL(server.url).hostname.replace(/[^a-z0-9]/gi, '_').slice(0, 24);
	const name = tool.replace(/[^a-z0-9_]/gi, '_');
	return `mcp_${host}_${name}`.slice(0, 64);
}

async function getJson<T>(url: string): Promise<T> {
	// no-cache revalidates online and still reaches the SW offline; no-store
	// makes Firefox bypass the Service Worker, which breaks the offline shell.
	const response = await fetch(url, { cache: 'no-cache' });
	if (!response.ok) throw new Error(`${url}: ${response.status}`);
	return (await response.json()) as T;
}
