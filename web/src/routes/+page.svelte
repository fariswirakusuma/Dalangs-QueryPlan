<script lang="ts">
	import { onMount } from 'svelte';
	import AgentTrace from '#lib/components/AgentTrace.svelte';
	import CatalogEditor from '#lib/components/CatalogEditor.svelte';
	import ConsentDialog from '#lib/components/ConsentDialog.svelte';
	import PlanView from '#lib/components/PlanView.svelte';
	import SettingsDialog from '#lib/components/SettingsDialog.svelte';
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
			: `inference · ${session.inferenceTarget}`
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
				<p class="small muted">browser-native multi-agent SQL plan optimizer</p>
			</div>
		</div>
		<div class="row">
			<span class="tag {session.status === 'ready' ? 'ok' : session.status === 'error' ? 'bad' : ''}">
				{session.status === 'ready' ? 'network validated' : session.status}
			</span>
			<span class="tag">{runtimeLabel}</span>
			<button class="ghost" onclick={() => (settingsOpen = true)}>Inference</button>
			<button class="ghost" onclick={() => session.discoverMcp()} disabled={session.status !== 'ready'}>MCP</button>
		</div>
	</header>

	{#if session.status === 'error'}
		<section class="panel">
			<h2 class="small muted">Fail-closed</h2>
			<p class="error" role="alert">{session.problem}</p>
		</section>
	{:else if session.status === 'loading'}
		<section class="panel">
			<p class="muted">Loading the published network, telemetry contract, and presets…</p>
		</section>
	{:else}
		<main>
			<div class="stack">
				<section class="panel">
					<div class="panel-head">
						<h2>Catalog</h2>
						<span class="tag">{session.presetName || 'preset'}</span>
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
					<label for="sql">SQL is compiled to a plan spec in the Web Worker</label>
					<textarea id="sql" bind:value={sql} rows="7" spellcheck="false"></textarea>
					<div class="row" style="margin-top: 0.7rem">
						<button class="primary" onclick={() => session.run(sql)} disabled={session.running}>Run plan</button>
						{#if session.running}
							<button class="ghost" onclick={() => session.cancel()}>Cancel</button>
						{/if}
						<button class="ghost" onclick={() => session.askPeer(sql)} disabled={session.running || !session.result}>
							Ask the peer
						</button>
					</div>
					{#if session.errorText}
						<p class="error" role="alert">{session.errorText}</p>
					{/if}
					{#if session.peerResult}
						<div class="peer">
							<span
								class="tag {session.peerResult.outcome === 'answered'
									? 'ok'
									: session.peerResult.outcome === 'unknown_outcome'
										? 'warn'
										: 'bad'}"
							>
								peer · {session.peerResult.outcome}
							</span>
							<span class="small muted">source: {session.peerResult.source}</span>
							{#if session.peerResult.detail}<p class="small">{session.peerResult.detail}</p>{/if}
							{#if session.peerResult.body}<pre class="code">{JSON.stringify(session.peerResult.body, null, 2)}</pre>{/if}
						</div>
					{/if}
					{#if session.mcpNote}
						<p class="small muted">{session.mcpNote}</p>
					{/if}
				</section>
			</div>

			<div class="stack">
				<section class="panel">
					<div class="panel-head">
						<h2>Estimated plan</h2>
						{#if session.result}<span class="tag">{session.result.metrics.ms.toFixed(0)} ms</span>{/if}
					</div>
					<PlanView result={session.result} />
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
					<AgentTrace trace={session.result?.trace ?? []} />
				</section>
			</div>
		</main>

		<section class="panel telemetry">
			<div class="panel-head">
				<h2>Runtime telemetry</h2>
				<span class="tag">declared by telemetry.json · values as emitted</span>
			</div>
			<TelemetryPanel rows={session.rows} unknown={session.unknownMetrics} />
		</section>
	{/if}
</div>

<ConsentDialog request={session.consentRequest} onDecide={(decision) => session.decideConsent(decision)} />

{#if settingsOpen}
	<SettingsDialog
		initial={session.settings}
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
