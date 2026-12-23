<script lang="ts">
	import { onMount } from 'svelte';
	import AppHeader from '#lib/components/AppHeader.svelte';
	import ConfirmActionModal from '#lib/components/ConfirmActionModal.svelte';
	import ConsentModal from '#lib/components/ConsentModal.svelte';
	import ExportBundleButton from '#lib/components/ExportBundleButton.svelte';
	import McpDialog from '#lib/components/McpDialog.svelte';
	import MigrationAuditorPanel from '#lib/components/MigrationAuditorPanel.svelte';
	import OptimizationTab from '#lib/components/OptimizationTab.svelte';
	import OverviewTab from '#lib/components/OverviewTab.svelte';
	import SettingsDialog from '#lib/components/SettingsDialog.svelte';
	import TelemetryTab from '#lib/components/TelemetryTab.svelte';
	import WorkspaceTabs from '#lib/components/WorkspaceTabs.svelte';
	import { PlaygroundSession } from '#lib/agents/session.svelte';

	// The route owns markup and form state only. Every runtime decision lives in
	// PlaygroundSession, which talks to the wasm bridge and the agent runtime.
	const session = new PlaygroundSession();

	type Tab = 'overview' | 'optimization' | 'migration' | 'telemetry';
	let tab = $state<Tab>('overview');
	let settingsOpen = $state(false);
	let mcpOpen = $state(false);
	let mcpBusy = $state(false);
	let applyBusy = $state(false);

	onMount(() => {
		void session.boot();
		return () => session.dispose();
	});

	const runtimeLabel = $derived(
		session.inferenceTarget === 'none'
			? 'deterministic (no credential)'
			: `inference (${session.inferenceTarget}${session.agentSlotCount > 0 ? `, ${session.agentSlotCount} slot${session.agentSlotCount === 1 ? '' : 's'}` : ''})`
	);

	const tabs: { id: Tab; label: string }[] = [
		{ id: 'overview', label: 'Overview' },
		{ id: 'optimization', label: 'Query & Batch Workbench' },
		{ id: 'migration', label: 'Migration Safety' },
		{ id: 'telemetry', label: 'Telemetry' }
	];

	function launchPreset(name: string) {
		session.selectPreset(name);
		tab = 'optimization';
	}

	async function runDemo() {
		session.selectPreset('ecommerce');
		tab = 'optimization';
		await session.computePlan();
	}

	async function auditActiveAsMigration() {
		session.migrationSql = session.activeSql.trim();
		tab = 'migration';
		await session.auditMigration();
	}
</script>

<svelte:head>
	<title>Dalangs QueryPlan — SQL reliability workbench</title>
	<meta
		name="description"
		content="Deterministic Go WebAssembly SQL plan, migration safety, and schema reliability workbench inside a browser multi-agent runtime."
	/>
</svelte:head>

<AppHeader
	status={session.status}
	{runtimeLabel}
	onOpenSettings={() => (settingsOpen = true)}
	onDiscoverMcp={() => {
		session.beginMcpDialog();
		mcpOpen = true;
	}}
/>

<div class="page">
	{#if session.status === 'error'}
		<section class="boot-panel">
			<h2>Fail-closed</h2>
			<p class="error" role="alert">{session.problem}</p>
		</section>
	{:else if session.status === 'loading'}
		<section class="boot-panel">
			<p class="muted">Loading the published network, telemetry contract, and presets…</p>
		</section>
	{:else}
		<div class="action-row">
			<ExportBundleButton
				disabled={!session.result}
				onExport={() => session.exportFiles()}
				onExportSchema={() => session.exportSchemaFile()}
				schemaAvailable={session.catalog.tables.length > 0}
			/>
		</div>

		<WorkspaceTabs {tabs} {tab} onSelect={(id) => (tab = id as Tab)} />

		<div id="panel-overview" role="tabpanel" aria-labelledby="tab-overview" hidden={tab !== 'overview'}>
			<OverviewTab
				{session}
				onOpenWorkbench={() => (tab = 'optimization')}
				onRunDemo={runDemo}
				onOpenTelemetry={() => (tab = 'telemetry')}
				onLaunchPreset={launchPreset}
			/>
		</div>

		<div
			id="panel-optimization"
			role="tabpanel"
			aria-labelledby="tab-optimization"
			hidden={tab !== 'optimization'}
		>
			<OptimizationTab
				{session}
				onOpenSettings={() => (settingsOpen = true)}
				onAuditMigration={auditActiveAsMigration}
			/>
		</div>

		<div id="panel-migration" role="tabpanel" aria-labelledby="tab-migration" hidden={tab !== 'migration'}>
			<MigrationAuditorPanel {session} onOpenWorkbench={() => (tab = 'optimization')} />
		</div>

		<div id="panel-telemetry" role="tabpanel" aria-labelledby="tab-telemetry" hidden={tab !== 'telemetry'}>
			<TelemetryTab {session} />
		</div>
	{/if}
	<footer class="colophon">
		© 2026 Faris Wirakusuma Triawan · Apache-2.0 License
	</footer>
</div>

<ConsentModal request={session.consentRequest} onDecide={(decision) => session.decideConsent(decision)} />

<ConfirmActionModal
	request={session.mcpApply}
	busy={applyBusy}
	onConfirm={async (mode) => {
		applyBusy = true;
		try {
			await session.confirmMcpApply(mode);
		} finally {
			applyBusy = false;
		}
	}}
	onCancel={() => session.cancelMcpApply()}
/>

{#if mcpOpen}
	<McpDialog
		declaredServers={session.declaredMcpServers}
		servers={session.mcpServers}
		note={session.mcpNote}
		result={session.mcpResult}
		busy={mcpBusy}
		canApply={Boolean(session.result?.summary.export_sql || session.result?.plan.exportSql) &&
			session.mcpServers.some((server) => server.tools.some((tool) => tool.name === 'explain_plan'))}
		onAllow={async (url, token) => {
			mcpBusy = true;
			try {
				await session.approveMcpDiscovery(url, token);
			} finally {
				mcpBusy = false;
			}
		}}
		onOauth={async (url) => {
			mcpBusy = true;
			try {
				await session.authorizeMcpOAuth(url);
			} finally {
				mcpBusy = false;
			}
		}}
		onDeny={(url) => {
			session.denyMcpDiscovery(url);
		}}
		onCall={async (server, tool, args) => {
			mcpBusy = true;
			try {
				await session.callMcpTool(server, tool, args);
			} finally {
				mcpBusy = false;
			}
		}}
		onApply={async () => {
			mcpOpen = false;
			await session.requestMcpApply();
		}}
		onClose={() => (mcpOpen = false)}
	/>
{/if}

{#if settingsOpen}
	<SettingsDialog
		initial={session.settings}
		routerDefault={session.inference.routerIsDefault}
		defaultRouterEndpoint={session.inference.defaultRouterEndpoint}
		agents={[...session.agentNames, 'sql_assistant']}
		toolCallingModels={session.toolCallingModels}
		unavailable={session.failedModels}
		onClearUnavailable={() => session.clearFailedModels()}
		onModelsLoaded={(models) => session.inference.rememberModels(models)}
		onSave={(next) => {
			settingsOpen = false;
			void session.saveSettings(next);
		}}
		onClose={() => (settingsOpen = false)}
	/>
{/if}

<style>
	.page {
		box-sizing: border-box;
		width: 100%;
		max-width: 1440px;
		margin-inline: auto;
		padding-inline: clamp(0.75rem, 2vw, 1.5rem);
		padding-block: 1.25rem 3rem;
	}
	.colophon {
		margin-top: 2rem;
		border-top: 1px solid var(--border-crisp);
		padding-top: 0.75rem;
		color: var(--text-muted);
		font-size: 11px;
		text-align: center;
	}
	.action-row {
		display: flex;
		justify-content: flex-end;
		margin-bottom: 0.5rem;
	}
	/* The two boot states only: every other panel comes from Panel.svelte. */
	.boot-panel {
		border: 1px solid var(--border-crisp);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1rem 1.1rem;
		box-shadow: var(--shadow-panel);
	}
	.boot-panel h2 {
		margin-bottom: 0.6rem;
		color: var(--text-primary);
		font-size: 13px;
		font-weight: 600;
		letter-spacing: normal;
		text-transform: none;
	}
	.error {
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}
	.muted {
		color: var(--text-muted);
	}
</style>
