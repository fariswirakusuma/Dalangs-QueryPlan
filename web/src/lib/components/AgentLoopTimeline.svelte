<script lang="ts">
	// Agent loop panel: which agent is running, the reasoning each one produced
	// this run, and any provider failure that forced a deterministic fallback.
	import type { TraceStep } from '#lib/agents/orchestrator';
	import AgentPipeline from './AgentPipeline.svelte';
	import AgentTrace from './AgentTrace.svelte';
	import Panel from './Panel.svelte';

	let {
		agents,
		status,
		trace,
		invocations,
		toolCalls,
		fallbackReason = ''
	}: {
		agents: string[];
		status: Record<string, 'active' | 'done' | 'failed'>;
		trace: TraceStep[];
		invocations: number;
		toolCalls: number;
		fallbackReason?: string;
	} = $props();

	const tag = $derived(
		fallbackReason
			? 'deterministic fallback'
			: trace.length > 0
				? `${invocations} invocations · ${toolCalls} tools`
				: '0 invocations · local Wasm only'
	);
</script>

<Panel title="Agent loop" {tag}>
	<AgentPipeline {agents} {status} />
	{#if fallbackReason}
		<p class="llm-error" role="status">
			<strong>Deterministic Fallback (LLM error: {fallbackReason})</strong> — no model turn completed, so every step
			below came from the local Wasm plan.
		</p>
	{/if}
	<AgentTrace {trace} />
</Panel>

<style>
	.llm-error {
		margin: 0 0 0.6rem;
		border: 1px solid #f59e0b;
		border-left: 3px solid #b45309;
		border-radius: 6px;
		background: #fffbeb;
		padding: 0.55rem 0.7rem;
		color: #78350f;
		font-size: 12px;
		line-height: 1.45;
		overflow-wrap: anywhere;
	}
</style>
