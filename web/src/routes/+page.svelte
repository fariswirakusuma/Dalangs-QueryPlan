<script lang="ts">
	import { onMount } from 'svelte';
	import AgentPipeline from '#lib/components/AgentPipeline.svelte';
	import AgentTrace from '#lib/components/AgentTrace.svelte';
	import CatalogEditor from '#lib/components/CatalogEditor.svelte';
	import ConsentModal from '#lib/components/ConsentModal.svelte';
	import PlanDiffView from '#lib/components/PlanDiffView.svelte';
	import SettingsDialog from '#lib/components/SettingsDialog.svelte';
	import SqlWorkbench from '#lib/components/SqlWorkbench.svelte';
	import TelemetryPanel from '#lib/components/TelemetryPanel.svelte';
	import { PlaygroundSession } from '#lib/agent/session.svelte';

	// The route owns markup and form state only. Every runtime decision lives in
	// PlaygroundSession, which talks to the wasm bridge and the agent runtime.
	const session = new PlaygroundSession();

	// total_cents is deliberately unindexed in the e-commerce preset, so the
	// default query shows a real projection instead of a flat 0%.
	let sql = $state(
		"SELECT o.id, o.total_cents FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.total_cents = 4999"
	);
	let settingsOpen = $state(false);

	onMount(() => {
		void session.boot();
		return () => session.dispose();
	});

	const runtimeLabel = $derived(
		session.inferenceTarget === 'none'
			? 'deterministic · no credential'
			: `inference · ${session.inferenceTarget}${session.agentSlotCount > 0 ? ` · ${session.agentSlotCount} slot${session.agentSlotCount === 1 ? '' : 's'}` : ''}`
	);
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
				<p>Browser-native multi-agent SQL plan optimizer</p>
			</div>
		</div>
		<div class="actions">
			<span class="tag" class:ok={session.status === 'ready'} class:bad={session.status === 'error'}>
				{session.status === 'ready' ? 'network validated' : session.status}
			</span>
			<span class="tag">{runtimeLabel}</span>
			<button onclick={() => (settingsOpen = true)}>Inference</button>
			<button onclick={() => session.discoverMcp()} disabled={session.status !== 'ready'}>MCP</button>
		</div>
	</header>

	{#if session.status === 'error'}
		<section class="panel">
			<h2 class="panel-title">Fail-closed</h2>
			<p class="error" role="alert">{session.problem}</p>
		</section>
	{:else if session.status === 'loading'}
		<section class="panel">
			<p class="muted">Loading the published network, telemetry contract, and presets…</p>
		</section>
	{:else}
		<main>
			<div class="column">
				<section class="panel">
					<div class="panel-head">
						<h2>Catalog</h2>
						<span class="tag"><i class="dot" aria-hidden="true"></i>{session.presetName || 'preset'}</span>
					</div>
					<CatalogEditor
						catalog={session.catalog}
						presets={session.presets}
						presetName={session.presetName}
						busy={session.running}
						onSelectPreset={(name) => session.selectPreset(name)}
						onParse={(format, content) => session.parseCatalog(format, content)}
					/>
				</section>

				<section class="panel">
					<div class="panel-head">
						<h2>Query</h2>
						<span class="tag">select · joins · where</span>
					</div>
					<SqlWorkbench
						bind:value={sql}
						running={session.running}
						canAsk={Boolean(session.result)}
						error={session.errorText}
						peer={session.peerResult}
						mcpNote={session.mcpNote}
						onRun={() => session.run(sql)}
						onCancel={() => session.cancel()}
						onAsk={() => session.askPeer(sql)}
					/>
				</section>
			</div>

			<div class="column">
				<section class="panel">
					<div class="panel-head">
						<h2>Plan cost</h2>
						{#if session.result}<span class="tag">{session.result.metrics.ms.toFixed(0)} ms</span>{/if}
					</div>
					<PlanDiffView result={session.result} />
				</section>

				<section class="panel">
					<div class="panel-head">
						<h2>Agent loop</h2>
						{#if session.result}
							<span class="tag">
								{session.result.metrics.invocations} invocations · {session.result.metrics.toolCalls} tools
							</span>
						{/if}
					</div>
					<AgentPipeline agents={session.agentNames} status={session.agentStatus} />
					<AgentTrace trace={session.result?.trace ?? []} />
				</section>
			</div>
		</main>

		<section class="panel telemetry">
			<div class="panel-head">
				<h2>Wasm telemetry</h2>
				<span class="tag">declared by telemetry.json · values as emitted</span>
			</div>
			<TelemetryPanel rows={session.rows} unknown={session.unknownMetrics} />
		</section>
	{/if}
</div>

<ConsentModal request={session.consentRequest} onDecide={(decision) => session.decideConsent(decision)} />

{#if settingsOpen}
	<SettingsDialog
		initial={session.settings}
		agents={session.agentNames}
		onSave={(next) => {
			settingsOpen = false;
			void session.saveSettings(next);
		}}
		onClose={() => (settingsOpen = false)}
	/>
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
		padding-bottom: 0.9rem;
		margin-bottom: 1rem;
		border-bottom: 1px solid var(--border-crisp);
	}

	.brand {
		display: flex;
		align-items: center;
		gap: 0.65rem;
	}

	.brand h1 {
		font-size: 1.25rem;
		font-weight: 650;
		letter-spacing: -0.02em;
	}

	.brand p {
		margin: 0;
		color: var(--text-muted);
		font-size: 11px;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	.mark {
		display: grid;
		place-items: center;
		width: 1.9rem;
		height: 1.9rem;
		border: 1px solid var(--accent);
		border-radius: 50%;
		color: var(--accent);
		font-size: 1rem;
		line-height: 1;
	}

	.actions {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.tag.ok {
		border-color: rgba(21, 128, 61, 0.45);
		background: rgba(21, 128, 61, 0.07);
		color: var(--ok);
	}

	.tag.bad {
		border-color: rgba(220, 38, 38, 0.45);
		background: rgba(220, 38, 38, 0.06);
		color: var(--danger);
	}

	.dot {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--accent);
	}

	main {
		display: grid;
		grid-template-columns: minmax(340px, 440px) minmax(0, 1fr);
		gap: 1rem;
		align-items: start;
	}

	.column {
		display: grid;
		gap: 1rem;
	}

	.panel {
		border: 1px solid var(--border-crisp);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1rem 1.1rem;
	}

	.panel-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		margin-bottom: 0.85rem;
		padding-bottom: 0.6rem;
		border-bottom: 1px solid var(--bg-subtle);
	}

	.panel-head h2,
	.panel-title {
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}

	.panel-title {
		margin-bottom: 0.6rem;
	}

	.telemetry {
		margin-top: 1rem;
	}

	.muted {
		color: var(--text-muted);
	}

	.error {
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	@media (max-width: 980px) {
		main {
			grid-template-columns: 1fr;
		}
	}
</style>
