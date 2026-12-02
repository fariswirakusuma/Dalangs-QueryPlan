<script lang="ts">
	// The raw runtime state: contract agreement, agent graph, Wasm worker.
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import AgentPipeline from './AgentPipeline.svelte';
	import Panel from './Panel.svelte';

	let { session, onOpenTelemetry }: { session: PlaygroundSession; onOpenTelemetry: () => void } = $props();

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

<style>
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
	.secondary {
		background: var(--bg-surface);
	}
</style>
