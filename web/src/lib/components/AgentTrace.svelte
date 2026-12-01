<script lang="ts">
	import type { TraceStep } from '#lib/agent/runtime';

	let { trace }: { trace: TraceStep[] } = $props();
</script>

{#if trace.length === 0}
	<p class="empty">Agent invocations appear here, with the mode each one ran in.</p>
{:else}
	<ol class="trace">
		{#each trace as step (step.agent + step.depth)}
			<li>
				<div class="head">
					<span class="agent">{step.agent}</span>
					<span class="badges">
						<span class="tag">{step.mode}</span>
						<span class="tag">depth {step.depth}</span>
						<span class="tag">{step.ms.toFixed(1)} ms</span>
					</span>
				</div>
				<p class="summary">{step.summary}</p>
			</li>
		{/each}
	</ol>
{/if}

<style>
	.empty {
		margin: 0;
		color: var(--text-muted);
		font-size: 12px;
	}

	.trace {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}

	.trace li {
		border-left: 2px solid var(--border-crisp);
		padding-left: 0.7rem;
	}

	.trace li:last-child {
		border-left-color: var(--text-muted);
	}

	.trace li:first-child {
		border-left-color: var(--accent);
	}

	.head {
		display: flex;
		justify-content: space-between;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.agent {
		font-family: var(--mono);
	}

	.badges {
		display: flex;
		gap: 0.35rem;
	}

	.tag {
		display: inline-flex;
		align-items: center;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.summary {
		margin: 0.2rem 0 0;
		overflow: hidden;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 12px;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
