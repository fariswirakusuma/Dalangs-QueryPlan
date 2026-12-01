// Playground session: the single place that owns the browser runtime.
//
// Route components stay presentational. Everything that touches the Wasm bridge,
// the agent runtime, consent, or persistence lives here, behind a small surface
// the page binds to.
//
// `$state` works in `.svelte.ts`, which is why this file carries the runes while
// no component does any orchestration.

import type { AgentManifest } from '#lib/contracts/manifest';
import type { NetworkDefinition } from '#lib/contracts/network';
import type { Catalog, Preset } from '#lib/contracts/rpc';
import {
	LongTaskMeter,
	Telemetry,
	type MetricDefinition,
	type MetricValue
} from '#lib/contracts/telemetry';
import { WasmBridge } from '#lib/wasm/bridge';
import { ConsentGate, type ConsentDecision, type ConsentRequest } from './consent';
import type { InferenceConfig, InferenceMode, InferenceSettings } from './inference';
import { AgentRuntime, type PeerResult, type RunResult } from './runtime';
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
	result = $state<RunResult | null>(null);
	running = $state(false);
	errorText = $state('');
	consentRequest = $state<ConsentRequest | null>(null);
	rows = $state<{ definition: MetricDefinition; value: MetricValue | undefined }[]>([]);
	unknownMetrics = $state<string[]>([]);
	peerResult = $state<PeerResult | null>(null);
	mcpNote = $state('');
	settings = $state<InferenceSettings>({ ...DEFAULT_SETTINGS });
	inferenceTarget = $state<InferenceTarget>('none');
	agentSlotCount = $state(0);

	/** Per-agent pipeline state for the progress indicator. */
	agentStatus = $state<Record<string, 'active' | 'done' | 'failed'>>({});
	agentNames = $derived(this.network?.agents.map((agent) => agent.name) ?? []);

	#bridge?: WasmBridge;
	#telemetry?: Telemetry;
	#consent?: ConsentGate;
	#runtime?: AgentRuntime;

	async boot(): Promise<void> {
		try {
			this.#bridge = new WasmBridge();
			await this.#bridge.ready();

			this.#telemetry = await Telemetry.load();
			this.#consent = new ConsentGate(this.#telemetry);
			this.#consent.subscribe((request) => (this.consentRequest = request));
			this.#refreshMetrics();

			const manifest = await getJson<AgentManifest>('/agent-manifest.json');
			const definition = await getJson<NetworkDefinition>(manifest.network.network_definition);

			// One gate for the whole contract set: the manifest and the network are
			// refused as a pair if they disagree (front agent, limits, artifact,
			// peers), before any model call or worker boot.
			const problems = validateContractSet(manifest, definition);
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

			await this.#rebuildRuntime();
			this.status = 'ready';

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
		this.presetName = name;
		const preset = this.presets.find((candidate) => candidate.name === name);
		if (preset) this.catalog = { tables: preset.tables };
		this.sql = exampleQuery(this.presetName, this.catalog);
	}

	/** Parses DDL/CSV inside the worker and adopts the result as the catalog. */
	async parseCatalog(format: 'sql' | 'csv', content: string): Promise<string | null> {
		if (!this.#bridge) return 'the worker is not ready';
		try {
			const call = await this.#bridge.call<Catalog>('parseCatalog', { format, content, table: 'imported' });
			if (!call.result?.tables?.length) return 'no tables were parsed from that input';
			this.catalog = call.result;
			this.presetName = 'custom';
			// A parsed catalog has no curated example: scan its first table.
			this.sql = exampleQuery('custom', this.catalog);
			this.#refreshMetrics();
			return null;
		} catch (error) {
			return error instanceof Error ? error.message : String(error);
		}
	}

	async run(): Promise<void> {
		if (!this.#runtime || !this.#telemetry || this.running) return;
		this.running = true;
		this.errorText = '';
		this.peerResult = null;
		this.agentStatus = {};
		this.#telemetry.reset();

		const meter = new LongTaskMeter();
		meter.start();
		try {
			// $state.snapshot unwraps Svelte's reactive proxies: a proxy cannot be
			// structured-cloned into the Web Worker.
			this.result = await this.#runtime.run({
				query: this.sql,
				catalog: $state.snapshot(this.catalog),
				preset: this.presetName
			});
		} catch (error) {
			this.result = null;
			this.errorText = error instanceof Error ? error.message : String(error);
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
		this.#runtime?.cancel();
	}

	async askPeer(): Promise<void> {
		if (!this.#runtime || !this.result) return;
		this.peerResult = null;
		this.peerResult = await this.#runtime.callPeer({
			query: this.sql,
			planSummary: this.result.summary.plan_summary,
			preset: this.presetName
		});
		this.#refreshMetrics();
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
		this.#consent?.decide(decision);
	}

	async saveSettings(next: InferenceSettings): Promise<void> {
		this.settings = next;
		await this.#rebuildRuntime();
	}

	#wipeKey = (): void => {
		this.settings = { ...this.settings, byokKey: '' };
	};

	async #rebuildRuntime(): Promise<void> {
		if (!this.network || !this.#bridge || !this.#telemetry || !this.#consent) return;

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
			actions: this.#bridge,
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
		return { mode: 'router', endpoint: this.settings.routerEndpoint };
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
		this.rows = this.#telemetry.rows();
		this.unknownMetrics = this.#telemetry.unknownMetrics;
	}
}

async function getJson<T>(url: string): Promise<T> {
	const response = await fetch(url, { cache: 'no-store' });
	if (!response.ok) throw new Error(`${url}: ${response.status}`);
	return (await response.json()) as T;
}
