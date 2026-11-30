<script lang="ts">
	import type { TraceStep } from '#lib/agents/runtime';

	let { trace }: { trace: TraceStep[] } = $props();
</script>

{#if trace.length === 0}
	<p class="muted small">Agent invocations appear here, with the mode each one ran in.</p>
{:else}
	<ol class="trace">
		{#each trace as step (step.agent + step.depth)}
			<li>
				<div class="row" style="justify-content: space-between">
					<span class="mono">{step.agent}</span>
					<span class="row" style="gap: 0.35rem">
						<span class="tag">{step.mode}</span>
						<span class="tag">depth {step.depth}</span>
						<span class="tag">{step.ms.toFixed(1)} ms</span>
					</span>
				</div>
				<p class="small muted mono ellipsis">{step.summary}</p>
			</li>
		{/each}
	</ol>
{/if}

<style>
	.trace {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}

	.trace li {
		border-left: 2px solid var(--line-strong);
		padding-left: 0.7rem;
	}

	.trace li:first-child {
		border-left-color: var(--accent);
	}

	.ellipsis {
		margin: 0.2rem 0 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
