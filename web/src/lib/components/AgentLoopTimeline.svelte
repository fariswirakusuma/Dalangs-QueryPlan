<script lang="ts">
	// Agent loop panel: which agent is running, the reasoning each one produced
	// this run, and any provider failure that forced a deterministic fallback.
	import type { TraceStep } from '#lib/agents/orchestrator';
	import type { NetworkDefinition } from '#lib/types/agent';
	import AgentPipeline from './AgentPipeline.svelte';
	import AgentTrace from './AgentTrace.svelte';
	import Panel from './Panel.svelte';

	let {
		agents,
		status,
		startedAt = {},
		models = {},
		limits,
		trace,
		invocations,
		toolCalls,
		running = false,
		fallbackReason = '',
		stageNames = [],
		stages = {}
	}: {
		agents: string[];
		status: Record<string, 'active' | 'done' | 'failed'>;
		startedAt?: Record<string, number>;
		models?: Record<string, string>;
		limits?: NetworkDefinition['limits'];
		trace: TraceStep[];
		invocations: number;
		toolCalls: number;
		running?: boolean;
		fallbackReason?: string;
		/** Six-stage Profile 0.3 run order, rendered with the same pills. */
		stageNames?: string[];
		stages?: Record<string, 'active' | 'done' | 'failed'>;
	} = $props();

	// A deterministic compute leaves no trace and no invocations, so the pills
	// must stay neutral instead of replaying statuses from an earlier run.
	const visibleStatus = $derived(running || trace.length > 0 ? status : {});
	const started = $derived(Object.keys(status).length);
	const maxDepth = $derived(trace.reduce((max, step) => Math.max(max, step.depth), 0));
	const activeAgent = $derived(agents.find((agent) => status[agent] === 'active'));
	const activeModel = $derived(activeAgent ? (models[activeAgent] ?? '') : '');

	const tag = $derived(
		running
			? `${started} of ${agents.length} agents started`
			: trace.length > 0
				? `${invocations} invocations${limits ? ` / ${limits.max_agent_invocations}` : ''} · ${toolCalls} tools · depth ${maxDepth}${limits ? ` / ${limits.max_delegation_depth}` : ''}`
				: '0 invocations · local Wasm only'
	);
</script>

<Panel
	title="Agent loop"
	{tag}
	info="One card per agent: model or fallback mode, depth, tool calls, and the exact provider error when a step degrades."
>
	{#if stageNames.length > 0}
		<AgentPipeline agents={stageNames} status={stages} label="Profile 0.3 run lifecycle" />
	{/if}
	<AgentPipeline {agents} status={visibleStatus} {startedAt} {models} />
	{#if running}
		<p class="live" role="status">
			{#if activeAgent}
				{activeModel.startsWith('local')
					? `Running local Wasm for ${activeAgent}…`
					: `Streaming response from ${activeModel || 'the model'}…`}
			{:else}
				Starting the run…
			{/if}
		</p>
	{/if}
	{#if fallbackReason}
		<p class="llm-error" role="status">
			<strong>Deterministic Fallback (LLM error: {fallbackReason})</strong> — the failed step ran from the local Wasm
			plan instead. The provider message is shown verbatim.
		</p>
	{/if}
	<AgentTrace {trace} />
</Panel>

<style>
	.live {
		margin: 0 0 0.6rem;
		color: #334155;
		font-size: 12px;
		line-height: 1.5;
	}
	.live::after {
		content: '';
		display: inline-block;
		width: 5px;
		height: 11px;
		margin-left: 5px;
		border-radius: 1px;
		background: var(--accent);
		vertical-align: -1px;
		animation: blink 1s steps(2, start) infinite;
	}
	@keyframes blink {
		50% {
			opacity: 0;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.live::after {
			animation: none;
		}
	}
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
