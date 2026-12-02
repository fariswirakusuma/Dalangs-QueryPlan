<script lang="ts">
	// Agent loop panel: which agent is running, and the reasoning each one
	// produced this run.
	import type { TraceStep } from '#lib/agents/orchestrator';
	import AgentPipeline from './AgentPipeline.svelte';
	import AgentTrace from './AgentTrace.svelte';
	import Panel from './Panel.svelte';

	let {
		agents,
		status,
		trace,
		invocations,
		toolCalls
	}: {
		agents: string[];
		status: Record<string, 'active' | 'done' | 'failed'>;
		trace: TraceStep[];
		invocations: number;
		toolCalls: number;
	} = $props();

	const tag = $derived(
		trace.length > 0 ? `${invocations} invocations · ${toolCalls} tools` : '0 invocations · local Wasm only'
	);
</script>

<Panel title="Agent loop" {tag}>
	<AgentPipeline {agents} {status} />
	<AgentTrace {trace} />
</Panel>
