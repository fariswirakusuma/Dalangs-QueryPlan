<script lang="ts">
	import { formatDuration } from '#lib/format';

	let {
		agents,
		status,
		startedAt = {},
		models = {},
		label = 'Agent pipeline'
	}: {
		agents: string[];
		status: Record<string, 'active' | 'done' | 'failed' | 'fallback'>;
		startedAt?: Record<string, number>;
		models?: Record<string, string>;
		label?: string;
	} = $props();

	// A model turn can stream for a minute; show that it is still moving.
	let now = $state(0);
	$effect(() => {
		if (!Object.values(status).includes('active')) return;
		now = performance.now();
		const timer = setInterval(() => (now = performance.now()), 1000);
		return () => clearInterval(timer);
	});
	const elapsed = (agent: string): number | null => {
		const since = startedAt[agent];
		return since === undefined ? null : Math.max(0, (now - since) / 1000);
	};
	// 'local Wasm' and 'fallback · …' are the local path, not generative reasoning.
	const isLlm = (agent: string) => {
		const model = models[agent] ?? '';
		return model !== '' && !model.startsWith('local') && !model.startsWith('fallback');
	};
</script>

<ol class="pipeline" aria-label={label}>
	{#each agents as agent, index (agent)}
		{@const seconds = status[agent] === 'active' ? elapsed(agent) : null}
		<li class="node" class:llm={isLlm(agent)} data-status={status[agent] ?? 'pending'}>
			<span class="dot" aria-hidden="true"></span>
			<span class="stack">
				<span class="name">
					{agent}
					{#if status[agent] === 'done'}
						<span class="check" aria-hidden="true">✓</span>
					{:else if status[agent] === 'fallback'}
						<span class="fallback-tag" aria-hidden="true">⚠ fallback</span>
					{/if}
					{#if seconds !== null}
						<span class="elapsed">{formatDuration(seconds * 1000)}</span>
					{/if}
				</span>
				{#if models[agent]}
					<span class="model" title={models[agent]}>{models[agent]}</span>
				{/if}
			</span>
			{#if index < agents.length - 1}
				<span class="edge" aria-hidden="true">→</span>
			{/if}
		</li>
	{/each}
</ol>

<style>
	.pipeline {
		display: flex;
		flex-wrap: nowrap;
		overflow-x: auto;
		align-items: flex-start;
		gap: 0.4rem;
		list-style: none;
		margin: 0 0 0.85rem;
		padding: 0 0 2px;
	}

	.node {
		display: inline-flex;
		align-items: flex-start;
		gap: 0.4rem;
		min-width: 0;
	}

	.stack {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		min-width: 0;
	}

	.name {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		overflow: hidden;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.1rem 0.45rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
		white-space: nowrap;
		transition:
			color 160ms ease,
			border-color 160ms ease,
			background-color 160ms ease,
			transform 160ms var(--ease-out-soft);
	}

	.model {
		max-width: 150px;
		overflow: hidden;
		padding-left: 0.15rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9.5px;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.dot {
		width: 7px;
		height: 7px;
		margin-top: 0.35rem;
		border-radius: 50%;
		background: var(--border-strong);
		transition: background-color 120ms ease;
	}

	.edge {
		margin-top: 0.3rem;
		color: var(--border-strong);
		font-size: 11px;
	}

	.elapsed {
		color: var(--accent-hover);
		font-family: var(--mono);
		font-size: 10.5px;
		font-variant-numeric: tabular-nums;
	}

	.check {
		color: var(--ok);
		font-size: 10px;
		font-weight: 700;
		animation: check-in 220ms var(--ease-out-soft) both;
	}

	/* Active: pulse the dot, sweep a soft shimmer through the pill. */
	.node[data-status='active'] .dot {
		background: var(--accent);
		animation: pulse 1.2s ease-in-out infinite;
	}

	.node[data-status='active'] .name {
		border-color: var(--accent);
		background:
			linear-gradient(100deg, transparent 20%, rgba(255, 255, 255, 0.75) 48%, transparent 76%),
			var(--accent-soft);
		background-size: 220% 100%;
		color: var(--accent-hover);
		animation: shimmer 1.7s linear infinite;
	}

	.node[data-status='active'] .edge {
		color: var(--accent);
		animation: edge-flow 900ms ease-in-out infinite;
	}

	/* Locked states: colour is the result, not decoration. */
	.node[data-status='done'] .dot {
		background: var(--ok);
	}

	.node[data-status='done'] .name {
		border-color: rgba(21, 128, 61, 0.4);
		color: var(--ok);
	}

	/* A degraded step ran locally. Amber + an explicit label, never a green
	   check: the model did not produce this answer. */
	.node[data-status='fallback'] .dot {
		background: var(--warn);
	}

	.node[data-status='fallback'] .name {
		border-color: rgba(180, 83, 9, 0.45);
		background: rgba(251, 191, 36, 0.12);
		color: var(--warn);
	}

	.fallback-tag {
		color: var(--warn);
		font-size: 9.5px;
		font-weight: 700;
		letter-spacing: 0.02em;
		white-space: nowrap;
	}

	.node[data-status='failed'] .dot {
		background: var(--warn);
	}

	.node[data-status='failed'] .name {
		border-color: rgba(180, 83, 9, 0.4);
		color: var(--warn);
	}

	/* A slot backed by a model is generative reasoning: indigo, not the local
	   teal the deterministic path uses. */
	.node.llm[data-status='active'] .dot {
		background: #4f46e5;
	}
	.node.llm[data-status='active'] .name {
		border-color: #6366f1;
		background:
			linear-gradient(100deg, transparent 20%, rgba(255, 255, 255, 0.75) 48%, transparent 76%),
			#eef2ff;
		color: #4338ca;
	}
	.node.llm[data-status='active'] .edge {
		color: #6366f1;
	}
	.node.llm[data-status='done'] .dot {
		background: #4f46e5;
	}
	.node.llm[data-status='done'] .name {
		border-color: rgba(99, 102, 241, 0.45);
		color: #4338ca;
	}

	@keyframes pulse {
		0%,
		100% {
			opacity: 1;
		}
		50% {
			opacity: 0.4;
		}
	}

	@keyframes shimmer {
		from {
			background-position: 180% 0;
		}
		to {
			background-position: -80% 0;
		}
	}

	@keyframes edge-flow {
		0%,
		100% {
			opacity: 0.35;
			transform: translateX(0);
		}
		50% {
			opacity: 1;
			transform: translateX(2px);
		}
	}

	@keyframes check-in {
		from {
			opacity: 0;
			transform: scale(0.5);
		}
		to {
			opacity: 1;
			transform: scale(1);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.node[data-status='active'] .dot,
		.node[data-status='active'] .name,
		.node[data-status='active'] .edge,
		.check {
			animation: none;
		}
	}
</style>
