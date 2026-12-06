<script lang="ts">
	// The launchpad is a workbench snapshot, not a landing hero: the live state
	// of the session first, then the three-step workflow.
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import { bottleneckLabel, bottleneckTone } from '#lib/format';
	import { dialectLabel } from '#lib/catalog/dialects';
	import DalangsLogo from './DalangsLogo.svelte';

	let {
		session,
		onOpenWorkbench,
		onRunDemo
	}: {
		session: PlaygroundSession;
		onOpenWorkbench: () => void;
		onRunDemo: () => void;
	} = $props();

	const catalogName = $derived(
		session.presets.find((preset) => preset.name === session.presetName)?.display_name ||
			session.presetName ||
			'no catalog'
	);
	const run = $derived(session.result);
	const changed = $derived((run?.plan.deltaPercent ?? 0) > 0.005);
	const cost = (value: number) => value.toLocaleString('en-US', { maximumFractionDigits: 0 });
</script>

<article class="banner">
	<div class="brandline">
		<span class="brand-mark"><DalangsLogo size={40} /></span>
		<div>
			<span class="eyebrow">Dalangs QueryPlan</span>
			<h2>Simulate SQL plan costs and find the best index — in the browser.</h2>
		</div>
	</div>
	<p class="pitch">
		TinyGo Wasm runs cost estimation in a worker; only PlanSummary metadata and explicit chat SQL reach
		your LLM router, while row data, sly_data, and BYOK keys stay local.
	</p>
	<dl class="status-strip" aria-label="Workbench status">
		<div><dt>Catalog</dt><dd>{catalogName}</dd></div>
		<div><dt>Tables</dt><dd>{session.catalog.tables.length}</dd></div>
		<div><dt>Dialect</dt><dd>{dialectLabel(session.resolvedDialect)}</dd></div>
		<div><dt>Agent slots</dt><dd>{session.agentSlotCount}</dd></div>
		<div><dt>Wasm worker</dt><dd>{session.workerReady ? 'ready' : 'booting'}</dd></div>
	</dl>
	<div class="banner-actions">
		<button class="btn-primary" onclick={onOpenWorkbench}>Launch Query Workbench</button>
		<button class="btn-secondary" onclick={onRunDemo}>Run Interactive Demo</button>
	</div>
</article>

<div class="snapshot">
	{#if run}
		<span class="snapshot-tag">Last run</span>
		<span class="snapshot-cost">
			{#if changed}
				<span class="mono">{cost(run.plan.before.total)}</span>
				<span class="arrow" aria-hidden="true">→</span>
				<span class="mono">{cost(run.plan.after.total)}</span>
				<span class="delta">{run.plan.deltaPercent.toFixed(1)}% cheaper</span>
			{:else}
				<span class="mono">{cost(run.plan.before.total)}</span>
				<span class="delta">no change</span>
			{/if}
		</span>
		<span class="snapshot-bottleneck {bottleneckTone(run.bottleneck.bottleneck)}">
			{bottleneckLabel(run.bottleneck.bottleneck)}
		</span>
		<button class="snapshot-open" onclick={onOpenWorkbench}>Open workbench</button>
	{:else}
		<span class="snapshot-tag">No plan yet</span>
		<span class="snapshot-empty">Compute Plan in the workbench to see cost before and after.</span>
		<button class="snapshot-open" onclick={onOpenWorkbench}>Open workbench</button>
	{/if}
</div>

<ol class="workflow">
	<li><span class="step-no">01</span><b>Schema</b> pick a preset or add tables and index candidates.</li>
	<li><span class="step-no">02</span><b>Analyze &amp; Project</b> run the Wasm planner, spot the bottleneck, see the cheaper plan.</li>
	<li><span class="step-no">03</span><b>Export DDL</b> copy the recommended index DDL into your database.</li>
</ol>

<style>
	.banner {
		border: 1px solid rgba(203, 213, 225, 0.8);
		border-left: 4px solid #0d9488;
		border-radius: 6px;
		background: #ffffff;
		padding: 0.85rem 1.05rem;
		margin-bottom: 0.75rem;
		box-shadow: var(--shadow-panel);
	}
	.brandline {
		display: flex;
		align-items: center;
		gap: 0.7rem;
		margin-bottom: 0.4rem;
	}
	.brandline > div {
		min-width: 0;
	}
	.brand-mark {
		display: inline-flex;
		flex: 0 0 auto;
		align-items: center;
		justify-content: center;
		width: 52px;
		height: 52px;
		border: 1px solid #cbd5e1;
		border-radius: 6px;
		background: linear-gradient(145deg, #ffffff, #f0fdfa);
		box-shadow: 0 10px 24px -18px rgba(15, 23, 42, 0.55);
	}
	.eyebrow {
		display: block;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.1em;
		text-transform: uppercase;
	}
	h2 {
		margin: 0;
		color: var(--text-primary);
		font-size: 15px;
		font-weight: 600;
		letter-spacing: -0.01em;
	}
	.pitch {
		margin: 0 0 0.6rem;
		color: var(--text-muted);
		font-size: 12.5px;
		line-height: 1.45;
		max-width: 72ch;
	}
	.status-strip {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem 1.25rem;
		margin: 0 0 0.7rem;
		padding: 0.45rem 0;
		border-top: 1px solid var(--bg-subtle);
		border-bottom: 1px solid var(--bg-subtle);
	}
	.status-strip div {
		display: flex;
		align-items: baseline;
		gap: 0.35rem;
		min-width: 0;
	}
	.status-strip dt {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	.status-strip dd {
		margin: 0;
		color: var(--text-primary);
		font-family: var(--mono);
		font-size: 11px;
		font-variant-numeric: tabular-nums;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.banner-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.btn-primary {
		display: inline-flex;
		align-items: center;
		border: 1px solid #0f766e;
		border-radius: 6px;
		background: #0d9488;
		color: #ffffff;
		font-size: 12.5px;
		font-weight: 600;
		padding: 0.45rem 0.85rem;
		cursor: pointer;
		transition:
			background-color 160ms ease,
			box-shadow 160ms ease,
			transform 160ms var(--ease-out-soft);
	}
	.btn-primary:hover {
		background: #0f766e;
		box-shadow: 0 10px 20px -10px rgba(15, 118, 110, 0.7);
		transform: translateY(-1px);
	}
	.btn-secondary {
		display: inline-flex;
		align-items: center;
		border: 1px solid #cbd5e1;
		border-radius: 6px;
		background: #ffffff;
		color: #1e293b;
		font-size: 12.5px;
		font-weight: 600;
		padding: 0.45rem 0.85rem;
		cursor: pointer;
		transition: background-color 120ms ease;
	}
	.btn-secondary:hover {
		background: #f1f5f9;
	}
	.snapshot {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.4rem 0.9rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.45rem 0.7rem;
		margin-bottom: 0.75rem;
		font-size: 11.5px;
	}
	.snapshot-tag {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	.snapshot-cost {
		display: inline-flex;
		align-items: baseline;
		gap: 0.35rem;
		color: var(--text-primary);
		font-variant-numeric: tabular-nums;
	}
	.snapshot-cost .mono {
		font-family: var(--mono);
	}
	.arrow {
		color: var(--border-strong);
	}
	.delta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}
	.snapshot-cost .delta {
		color: var(--ok);
	}
	.snapshot-bottleneck {
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.1rem 0.5rem;
		color: #475569;
		font-family: var(--mono);
		font-size: 10px;
		letter-spacing: 0.02em;
		white-space: nowrap;
	}
	.snapshot-bottleneck.bad {
		border-color: rgba(190, 18, 60, 0.4);
		color: #be123c;
	}
	.snapshot-bottleneck.warn {
		border-color: rgba(180, 83, 9, 0.4);
		color: #b45309;
	}
	.snapshot-bottleneck.ok {
		border-color: rgba(15, 118, 110, 0.4);
		color: #0f766e;
	}
	.snapshot-empty {
		color: var(--text-muted);
		font-size: 11.5px;
	}
	.snapshot-open {
		margin-left: auto;
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: var(--bg-surface);
		padding: 0.2rem 0.55rem;
		color: #1e293b;
		font-size: 11px;
		font-weight: 600;
		cursor: pointer;
	}
	.snapshot-open:hover {
		border-color: #0d9488;
		color: #0f766e;
	}
	.workflow {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem 1rem;
		margin: 0 0 1rem;
		padding: 0;
		list-style: none;
		color: var(--text-muted);
		font-size: 11.5px;
	}
	.workflow li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.3rem;
	}
	.workflow b {
		color: var(--text-primary);
		font-weight: 600;
	}
	.step-no {
		color: #0d9488;
		font-family: var(--mono);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.08em;
	}
	@media (max-width: 768px) {
		.banner-actions {
			flex-direction: column;
		}
		.btn-primary,
		.btn-secondary {
			width: 100%;
			justify-content: center;
			min-height: 44px;
		}
	}
</style>
