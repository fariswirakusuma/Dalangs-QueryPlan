<script lang="ts">
	// Overview tab: the guided launchpad, then the raw contract/runtime state.
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import AgentPipeline from './AgentPipeline.svelte';
	import Panel from './Panel.svelte';

	let {
		session,
		onOpenWorkbench,
		onRunDemo,
		onOpenTelemetry,
		onLaunchPreset
	}: {
		session: PlaygroundSession;
		onOpenWorkbench: () => void;
		onRunDemo: () => void;
		onOpenTelemetry: () => void;
		onLaunchPreset: (name: string) => void;
	} = $props();

	const presetCopy: Record<string, { blurb: string; meta: string }> = {
		ecommerce: { blurb: '5M orders · multi-table JOIN & filter latency', meta: '4 tables' },
		airlines: { blurb: 'Flights + bookings · date ranges & aggregations', meta: '3 tables' },
		campus: { blurb: 'Students + courses · nested loops & index projection', meta: '3 tables' },
		warehouse: { blurb: 'star schema · 99M-row facts & deep joins', meta: '67 tables' }
	};

	const agentCopy: Record<string, string> = {
		query_orchestrator: 'Orchestrates the analysis flow and calls the other agents',
		plan_detector: 'Detects slow table scans and join bottlenecks',
		index_projector: 'Designs the optimal index recommendations'
	};

	function fmt2(value: unknown): string {
		if (value === null || value === undefined || value === '—') return '—';
		const n = Number(value);
		if (!Number.isFinite(n)) return String(value);
		return n.toFixed(2);
	}

	const limits = $derived(
		session.network
			? [
					['max_delegation_depth', session.network.limits.max_delegation_depth],
					['max_agent_invocations', session.network.limits.max_agent_invocations],
					['max_turns', session.network.limits.max_turns],
					['max_remote_calls', session.network.limits.max_remote_calls]
				]
			: []
	);
</script>

<article class="banner">
	<div class="banner-body">
		<h2>Simulate SQL plan costs and find the best index — in the browser.</h2>
		<p>
			Dalangs runs the query planner locally as Go WebAssembly. No SQL, no row data, and no credentials
			leave this tab. Pick a schema, write or load a query, and see the cost before and after every index
			the engine recommends.
		</p>
		<div class="banner-actions">
			<button class="btn-primary" onclick={onOpenWorkbench}>Launch Query Workbench</button>
			<button class="btn-secondary" onclick={onRunDemo}>Run Interactive Demo</button>
		</div>
	</div>
</article>

<div class="steps">
	<article class="step">
		<span class="step-no">01</span>
		<h3>Schema</h3>
		<p>Pick a preset or add tables and index candidates.</p>
	</article>
	<article class="step">
		<span class="step-no">02</span>
		<h3>Analyze &amp; Project</h3>
		<p>Run the Wasm planner, spot the bottleneck, see the cheaper plan.</p>
	</article>
	<article class="step">
		<span class="step-no">03</span>
		<h3>Export DDL</h3>
		<p>Copy the recommended index DDL straight into your database.</p>
	</article>
</div>

<div class="cards">
	<Panel as="article" title="Contract set">
		<p class="status" class:ok={session.contractOk}>
			{session.contractOk
				? 'agent-manifest.json and dalangs_network.json agree'
				: `${session.contractChecks.length} contract check(s) failed`}
		</p>
		{#if !session.contractOk}
			<ul class="problems">
				{#each session.contractChecks as problem}
					<li>{problem}</li>
				{/each}
			</ul>
		{/if}
		<dl class="facts">
			<dt>Front agent</dt>
			<dd>{session.network?.front_agent ?? '—'}</dd>
			<dt>Agents</dt>
			<dd>{session.agentNames.join(', ') || '—'}</dd>
		</dl>
		<details class="tech">
			<summary>Technical contract &amp; runtime specs</summary>
			<ul class="facts-list">
				{#each limits as [name, value]}
					<li><code>{name}</code> <span>{value}</span></li>
				{/each}
				<li><code>agent-manifest.json</code> <span>{session.contractOk ? 'valid' : 'invalid'}</span></li>
			</ul>
		</details>
	</Panel>

	<Panel as="article" title="Agent graph">
		<AgentPipeline agents={session.agentNames} status={session.agentStatus} />
		<ul class="agents">
			{#each session.network?.agents ?? [] as agent (agent.name)}
				<li>
					<span class="agent-name">{agent.name}</span>
					<span class="agent-desc">{agentCopy[agent.name] ?? agent.role}</span>
					<span class="agent-links">
						{agent.allow_delegation.length > 0 ? `→ ${agent.allow_delegation.join(', ')}` : 'no delegation'}
					</span>
				</li>
			{/each}
		</ul>
	</Panel>

	<Panel as="article" title="Wasm worker" tag={session.workerReady ? 'ready' : 'booting'}>
		<dl class="facts">
			<dt>Boot latency</dt>
			<dd>{fmt2(session.metric('wasm_exec_duration_ms'))} ms</dd>
			<dt>Memory footprint</dt>
			<dd>
				{fmt2((Number(session.metric('wasm_linear_memory_pages') ?? 0) * 64) / 1024)} MB ({session.metric(
					'wasm_linear_memory_pages'
				) ?? '—'} pages)
			</dd>
			<dt>Bridge overhead</dt>
			<dd>{fmt2(session.metric('js_wasm_bridge_overhead_ms'))} ms</dd>
			<dt>Heap allocated</dt>
			<dd>{fmt2((Number(session.metric('wasm_heap_alloc_bytes') ?? 0) / 1024 / 1024))} MB</dd>
		</dl>
		<button class="secondary" onclick={onOpenTelemetry}>Open telemetry</button>
	</Panel>
</div>

<Panel as="article" title="Quick launch" tag="preset → query workspace">
	<div class="preset-buttons">
		{#each session.presets as preset (preset.name)}
			{@const copy = presetCopy[preset.name] ?? {
				blurb: `${preset.tables.length} tables`,
				meta: `${preset.tables.length} tables`
			}}
			<button class="preset" onclick={() => onLaunchPreset(preset.name)}>
				<span class="preset-name">{preset.display_name ?? preset.name}</span>
				<span class="preset-blurb">{copy.blurb}</span>
				<span class="preset-meta">{copy.meta} · Click to load →</span>
			</button>
		{/each}
	</div>
</Panel>

<style>
	.banner {
		border: 1px solid #e2e8f0;
		border-left: 4px solid #0d9488;
		border-radius: 8px;
		background: #ffffff;
		padding: 1rem 1.15rem;
		margin-bottom: 1rem;
		box-shadow: var(--shadow-panel);
	}
	.banner-body h2 {
		margin: 0 0 0.35rem;
		color: var(--text-primary);
		font-size: 15px;
		font-weight: 600;
		letter-spacing: -0.01em;
	}
	.banner-body p {
		margin: 0 0 0.75rem;
		color: var(--text-muted);
		font-size: 13px;
		line-height: 1.5;
		max-width: 72ch;
	}
	.banner-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.btn-primary {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid #0f766e;
		border-radius: 6px;
		background: #0d9488;
		color: #ffffff;
		font-size: 13px;
		font-weight: 600;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
		transition: background-color 120ms ease;
	}
	.btn-primary:hover {
		background: #0f766e;
	}
	.btn-secondary {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid #cbd5e1;
		border-radius: 6px;
		background: #ffffff;
		color: #1e293b;
		font-size: 13px;
		font-weight: 600;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
		transition: background-color 120ms ease;
	}
	.btn-secondary:hover {
		background: #f1f5f9;
	}
	.steps {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
		gap: 0.75rem;
		margin-bottom: 1rem;
	}
	.step {
		border: 1px solid var(--border-crisp);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 0.75rem 0.85rem;
	}
	.step-no {
		display: inline-block;
		margin-bottom: 0.25rem;
		color: #0d9488;
		font-family: var(--mono);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
	}
	.step h3 {
		margin: 0 0 0.2rem;
		font-size: 13px;
		font-weight: 600;
	}
	.step p {
		margin: 0;
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.4;
	}
	.cards {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr));
		gap: 1rem;
		align-items: start;
	}
	.status {
		margin: 0 0 0.6rem;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
	}
	.status.ok {
		color: var(--ok);
	}
	.problems {
		margin: 0 0 0.6rem;
		padding-left: 1.1rem;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 11px;
	}
	.facts {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		gap: 0.2rem 0.75rem;
		margin: 0;
		font-size: 12px;
	}
	.facts dt {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}
	.facts dd {
		margin: 0;
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
		overflow-wrap: anywhere;
	}
	.agents {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.4rem;
	}
	.agents li {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 0.1rem 0.5rem;
		border-left: 2px solid var(--border-crisp);
		padding-left: 0.6rem;
	}
	.agent-name {
		font-family: var(--mono);
		font-size: 12px;
		font-weight: 600;
	}
	.agent-desc {
		color: var(--text-muted);
		font-size: 11.5px;
		line-height: 1.35;
	}
	.agent-links {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}
	.tech {
		margin-top: 0.6rem;
		border-top: 1px solid var(--bg-subtle);
		padding-top: 0.4rem;
	}
	.tech summary {
		cursor: pointer;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}
	.tech summary:hover {
		color: var(--text-primary);
	}
	.facts-list {
		list-style: none;
		margin: 0.4rem 0 0;
		padding: 0;
		display: grid;
		gap: 0.2rem;
		font-family: var(--mono);
		font-size: 11px;
	}
	.facts-list li {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		color: var(--text-muted);
	}
	.facts-list code {
		color: var(--text-primary);
	}
	.preset-buttons {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	.preset {
		display: grid;
		gap: 0.15rem;
		text-align: left;
		padding: 0.6rem 0.8rem;
		min-width: 12rem;
		transition:
			border-color 120ms ease,
			box-shadow 120ms ease;
	}
	.preset:hover {
		border-color: #0d9488;
		box-shadow: var(--shadow-panel);
	}
	.preset-name {
		font-weight: 600;
		font-size: 13px;
	}
	.preset-blurb {
		color: var(--text-muted);
		font-size: 11.5px;
		line-height: 1.3;
	}
	.preset-meta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}
	.secondary {
		background: var(--bg-surface);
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
