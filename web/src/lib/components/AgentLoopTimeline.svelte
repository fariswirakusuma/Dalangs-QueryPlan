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
		startedAt = {},
		trace,
		invocations,
		toolCalls,
		running = false,
		fallbackReason = ''
	}: {
		agents: string[];
		status: Record<string, 'active' | 'done' | 'failed'>;
		startedAt?: Record<string, number>;
		trace: TraceStep[];
		invocations: number;
		toolCalls: number;
		running?: boolean;
		fallbackReason?: string;
	} = $props();

	// A deterministic compute leaves no trace and no invocations, so the pills
	// must stay neutral instead of replaying statuses from an earlier run.
	const visibleStatus = $derived(running || trace.length > 0 ? status : {});
	const started = $derived(Object.keys(status).length);

	const tag = $derived(
		running
			? `${started} of ${agents.length} agents started`
			: trace.length > 0
				? `${invocations} invocations · ${toolCalls} tools`
				: '0 invocations · local Wasm only'
	);
</script>

<Panel
	title="Agent loop"
	{tag}
	info="One card per agent: model or fallback mode, depth, tool calls, and the exact provider error when a step degrades."
>
	<AgentPipeline {agents} status={visibleStatus} {startedAt} />
	{#if fallbackReason}
		<p class="llm-error" role="status">
			<strong>Deterministic Fallback (LLM error: {fallbackReason})</strong> — the failed step ran from the local Wasm
			plan instead. The provider message is shown verbatim.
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
