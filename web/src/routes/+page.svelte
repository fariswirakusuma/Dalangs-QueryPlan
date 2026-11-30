<script lang="ts">
	import { onMount } from 'svelte';
	import AgentTrace from '#lib/components/AgentTrace.svelte';
	import CatalogEditor from '#lib/components/CatalogEditor.svelte';
	import ConsentDialog from '#lib/components/ConsentDialog.svelte';
	import PlanView from '#lib/components/PlanView.svelte';
	import SettingsDialog from '#lib/components/SettingsDialog.svelte';
	import TelemetryPanel from '#lib/components/TelemetryPanel.svelte';
	import { ConsentGate, type ConsentDecision, type ConsentRequest } from '#lib/agents/consent';
	import { AgentRuntime, type PeerResult, type RunResult } from '#lib/agents/runtime';
	import type { InferenceConfig } from '#lib/agents/inference';
	import { validateNetwork } from '#lib/agents/validate';
	import { Telemetry, type MetricDefinition, type MetricValue } from '#lib/telemetry';
	import type { Catalog, InferenceSettings, NetworkDefinition, Preset } from '#lib/types';
	import { LongTaskMeter } from '#lib/ui-metrics';
	import { WasmBridge } from '#lib/wasm/bridge';

	type Status = 'loading' | 'ready' | 'error';

	let status = $state<Status>('loading');
	let problem = $state('');
	let network = $state<NetworkDefinition | null>(null);
	let catalog = $state<Catalog>({ tables: [] });
	let presets = $state<Preset[]>([]);
	let presetName = $state('');
	// total_cents is deliberately unindexed in the e-commerce preset, so the
	// default query shows a real projection instead of a flat 0%.
	let sql = $state(
		"SELECT o.id, o.total_cents FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.total_cents = 4999"
	);
	let result = $state<RunResult | null>(null);
	let running = $state(false);
	let errorText = $state('');
	let consentRequest = $state<ConsentRequest | null>(null);
	let rows = $state<{ definition: MetricDefinition; value: MetricValue | undefined }[]>([]);
	let unknownMetrics = $state<string[]>([]);
	let peerResult = $state<PeerResult | null>(null);
	let mcpNote = $state('');
	let settingsOpen = $state(false);
	let runtimeLabel = $state('deterministic');
	let runtimeModel = $state('');

	let bridge: WasmBridge | undefined;
	let telemetry: Telemetry | undefined;
	let consent: ConsentGate | undefined;
	let runtime = $state<AgentRuntime>();
	let runtimeMode: 'router' | 'byok' | 'none' = 'none';

	let settings = $state<InferenceSettings>({
		mode: 'router',
		routerEndpoint: '/api/chat',
		routerModel: 'gpt-4o-mini',
		byokEndpoint: 'https://api.openai.com/v1/chat/completions',
		byokModel: 'gpt-4o-mini',
		byokKey: ''
	});

	onMount(() => {
		void boot();
		// The BYOK key lives in this closure only; drop it when the tab goes away.
		const wipe = () => (settings.byokKey = '');
		window.addEventListener('beforeunload', wipe);
		return () => window.removeEventListener('beforeunload', wipe);
	});

	async function boot() {
		try {
			bridge = new WasmBridge();
			await bridge.ready();
			telemetry = await Telemetry.load();
			consent = new ConsentGate(telemetry);
			consent.subscribe((request) => (consentRequest = request));
			rows = telemetry.rows();

			const manifest = await getJson<{
				network: { network_definition: string };
				cors?: { documents?: string[] };
			}>('/agent-manifest.json');
			const definition = await getJson<NetworkDefinition>(manifest.network.network_definition);

			const problems = validateNetwork(definition);
			if (problems.length > 0) {
				status = 'error';
				problem = `The published network was rejected before any execution:\n- ${problems.join('\n- ')}`;
				return;
			}

			network = definition;
			const presetUrls = (manifest.cors?.documents ?? []).filter((path) => path.startsWith('/presets/'));
			presets = await Promise.all(presetUrls.map((path) => getJson<Preset>(path)));
			if (presets.length > 0) {
				presetName = presets[0].name;
				catalog = { tables: presets[0].tables };
			}

			await refreshRuntime();
			status = 'ready';
		} catch (error) {
			status = 'error';
			problem = error instanceof Error ? error.message : String(error);
		}
	}

	async function getJson<T>(url: string): Promise<T> {
		const response = await fetch(url, { cache: 'no-store' });
		if (!response.ok) throw new Error(`${url}: ${response.status}`);
		return (await response.json()) as T;
	}

	function inferenceConfig(): InferenceConfig | null {
		if (settings.mode === 'byok') {
			if (settings.byokKey.trim() === '') return null;
			return {
				mode: 'byok',
				endpoint: settings.byokEndpoint,
				model: settings.byokModel,
				key: settings.byokKey
			};
		}
		if (runtimeMode === 'none') return null;
		return { mode: 'router', endpoint: settings.routerEndpoint, model: settings.routerModel };
	}

	async function refreshRuntime() {
		if (!network || !bridge || !telemetry || !consent) return;

		if (settings.mode === 'router') {
			runtimeMode = await routerConfigured(settings.routerEndpoint) ? 'router' : 'none';
		} else {
			runtimeMode = 'byok';
		}

		const inference = inferenceConfig();
		const peer = network.peers[0];
		runtime = new AgentRuntime({
			network,
			actions: bridge,
			metrics: telemetry,
			consent,
			inference,
			peerFallback: peer ? `/peers/${peer.id}/agent-manifest.json` : undefined
		});
		runtimeLabel = inference
			? `inference · ${runtimeMode}`
			: 'deterministic · no credential';
		runtimeModel = settings.mode === 'byok' ? settings.byokModel : settings.routerModel;
	}

	/** The router answers /healthz with upstream=configured when it holds a key. */
	async function routerConfigured(endpoint: string): Promise<boolean> {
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

	function selectPreset(name: string) {
		presetName = name;
		const preset = presets.find((candidate) => candidate.name === name);
		if (preset) catalog = { tables: preset.tables };
	}

	async function parseCatalog(format: 'sql' | 'csv', content: string): Promise<string | null> {
		if (!bridge || !telemetry) return 'the worker is not ready';
		try {
			const call = await bridge.call<Catalog>('parseCatalog', { format, content, table: 'imported' });
			if (!call.result?.tables?.length) return 'no tables were parsed from that input';
			catalog = call.result;
			presetName = 'custom';
			refreshMetrics();
			return null;
		} catch (error) {
			return error instanceof Error ? error.message : String(error);
		}
	}

	async function run() {
		if (!runtime || !telemetry || running) return;
		running = true;
		errorText = '';
		peerResult = null;
		telemetry.reset();

		const meter = new LongTaskMeter();
		meter.start();
		try {
			// $state.snapshot unwraps Svelte's reactive proxies: a proxy cannot be
			// structured-cloned into the Web Worker.
			result = await runtime.run({ query: sql, catalog: $state.snapshot(catalog), preset: presetName });
		} catch (error) {
			result = null;
			errorText = error instanceof Error ? error.message : String(error);
		} finally {
			meter.stop(telemetry);
			refreshMetrics();
			running = false;
		}
	}

	/** The panel mirrors the telemetry contract, so it is re-read after every emit. */
	function refreshMetrics() {
		if (!telemetry) return;
		rows = telemetry.rows();
		unknownMetrics = telemetry.unknownMetrics;
	}

	function cancel() {
		runtime?.cancel();
	}

	async function askPeer() {
		if (!runtime || !result) return;
		peerResult = null;
		peerResult = await runtime.callPeer({ query: sql, planSummary: result.summary.plan_summary, preset: presetName });
		refreshMetrics();
	}

	async function discoverMcp() {
		if (!runtime) return;
		mcpNote = '';
		const discovered = await runtime.discoverMcp();
		mcpNote =
			discovered.servers.length === 0
				? 'No MCP servers are declared by this network, so nothing was contacted.'
				: `Declared MCP servers: ${discovered.servers.join(', ')}`;
		refreshMetrics();
	}

	function decideConsent(decision: ConsentDecision) {
		consent?.decide(decision);
	}

	async function saveSettings(next: InferenceSettings) {
		settings = next;
		settingsOpen = false;
		await refreshRuntime();
	}
</script>

<svelte:head>
	<title>Dalangs QueryPlan — browser SQL plan optimizer</title>
	<meta
		name="description"
		content="Deterministic Go WebAssembly SQL execution plan cost model inside a browser multi-agent runtime."
	/>
</svelte:head>

<div class="page">
	<header class="topbar">
		<div class="brand">
			<span class="mark" aria-hidden="true">◑</span>
			<div>
				<h1>Dalangs QueryPlan</h1>
				<p class="small muted">browser-native multi-agent SQL plan optimizer</p>
			</div>
		</div>
		<div class="row">
			<span class="tag {status === 'ready' ? 'ok' : status === 'error' ? 'bad' : ''}">
				{status === 'ready' ? 'network validated' : status}
			</span>
			<span class="tag">{runtimeLabel}</span>
			<button class="ghost" onclick={() => (settingsOpen = true)}>Inference</button>
			<button class="ghost" onclick={discoverMcp} disabled={!runtime}>MCP</button>
		</div>
	</header>

	{#if status === 'error'}
		<section class="panel">
			<h2 class="small muted">Fail-closed</h2>
			<p class="error" role="alert">{problem}</p>
		</section>
	{:else if status === 'loading'}
		<section class="panel">
			<p class="muted">Loading the published network, telemetry contract, and presets…</p>
		</section>
	{:else}
		<main>
			<div class="stack">
				<section class="panel">
					<div class="panel-head">
						<h2>Catalog</h2>
						<span class="tag">{presetName || 'preset'}</span>
					</div>
					<CatalogEditor
						{catalog}
						{presets}
						{presetName}
						busy={running}
						onSelectPreset={selectPreset}
						onParse={parseCatalog}
					/>
				</section>

				<section class="panel">
					<div class="panel-head">
						<h2>Query</h2>
						<span class="tag">select · joins · where</span>
					</div>
					<label for="sql">SQL is compiled to a plan spec in the Web Worker</label>
					<textarea id="sql" bind:value={sql} rows="7" spellcheck="false"></textarea>
					<div class="row" style="margin-top: 0.7rem">
						<button class="primary" onclick={run} disabled={running}>Run plan</button>
						{#if running}
							<button class="ghost" onclick={cancel}>Cancel</button>
						{/if}
						<button class="ghost" onclick={askPeer} disabled={running || !result}>Ask the peer</button>
					</div>
					{#if errorText}
						<p class="error" role="alert">{errorText}</p>
					{/if}
					{#if peerResult}
						<div class="peer">
							<span class="tag {peerResult.outcome === 'answered' ? 'ok' : peerResult.outcome === 'unknown_outcome' ? 'warn' : 'bad'}">
								peer · {peerResult.outcome}
							</span>
							<span class="small muted">source: {peerResult.source}</span>
							{#if peerResult.detail}<p class="small">{peerResult.detail}</p>{/if}
							{#if peerResult.body}<pre class="code">{JSON.stringify(peerResult.body, null, 2)}</pre>{/if}
						</div>
					{/if}
					{#if mcpNote}
						<p class="small muted">{mcpNote}</p>
					{/if}
				</section>
			</div>

			<div class="stack">
				<section class="panel">
					<div class="panel-head">
						<h2>Estimated plan</h2>
						{#if result}<span class="tag">{result.metrics.ms.toFixed(0)} ms</span>{/if}
					</div>
					<PlanView {result} />
				</section>

				<section class="panel">
					<div class="panel-head">
						<h2>Agent loop</h2>
						{#if result}
							<span class="tag">
								{result.metrics.invocations} invocations · {result.metrics.toolCalls} tools
							</span>
						{/if}
					</div>
					<AgentTrace trace={result?.trace ?? []} />
				</section>
			</div>
		</main>

		<section class="panel telemetry">
			<div class="panel-head">
				<h2>Runtime telemetry</h2>
				<span class="tag">declared by telemetry.json · values as emitted</span>
			</div>
			<TelemetryPanel {rows} unknown={unknownMetrics} />
		</section>
	{/if}
</div>

<ConsentDialog request={consentRequest} onDecide={decideConsent} />

{#if settingsOpen}
	<SettingsDialog initial={settings} onSave={saveSettings} onClose={() => (settingsOpen = false)} />
{/if}

<style>
	.page {
		max-width: 1440px;
		margin: 0 auto;
		padding: 1.25rem clamp(0.75rem, 3vw, 2rem) 3rem;
	}

	.topbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
		padding-bottom: 1.1rem;
		margin-bottom: 1.1rem;
		border-bottom: 1px solid var(--line);
	}

	.brand {
		display: flex;
		align-items: center;
		gap: 0.7rem;
	}

	.brand h1 {
		font-family: var(--serif);
		font-size: 1.55rem;
		letter-spacing: -0.02em;
		font-weight: 500;
	}

	.brand p {
		margin: 0;
	}

	.mark {
		display: grid;
		place-items: center;
		width: 2.1rem;
		height: 2.1rem;
		border: 1px solid var(--accent);
		border-radius: 50%;
		color: var(--accent);
		font-size: 1.1rem;
	}

	main {
		display: grid;
		grid-template-columns: minmax(340px, 440px) minmax(0, 1fr);
		gap: 1rem;
		align-items: start;
	}

	.telemetry {
		margin-top: 1rem;
	}

	.peer {
		display: grid;
		gap: 0.4rem;
		margin-top: 0.8rem;
		padding-top: 0.8rem;
		border-top: 1px dashed var(--line);
	}

	.peer p {
		margin: 0;
	}

	@media (max-width: 980px) {
		main {
			grid-template-columns: 1fr;
		}
	}
</style>
