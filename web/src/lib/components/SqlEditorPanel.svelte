<script lang="ts">
	// Query panel: the SQL editor, the run controls and the peer/consent notes.
	import type { PeerResult } from '#lib/agents/orchestrator';
	import type { RunError } from '#lib/agents/errors';
	import Panel from './Panel.svelte';
	import SqlWorkbench from './SqlWorkbench.svelte';

	let {
		value,
		oninput,
		peerUrl,
		onPeerUrlInput,
		running,
		canAsk,
		error,
		peer,
		mcpNote,
		scenarios,
		agenticFallback,
		fallbackReason,
		onCompute,
		onRun,
		onCancel,
		onAsk,
		onOpenSettings,
		onSaveQuery,
		onDeleteQuery,
		onLoadQuery
	}: {
		value: string;
		oninput: (value: string) => void;
		peerUrl: string;
		onPeerUrlInput: (value: string) => void;
		running: boolean;
		canAsk: boolean;
		error: RunError | null;
		peer: PeerResult | null;
		mcpNote: string;
		scenarios: { label: string; sql: string }[];
		agenticFallback: boolean;
		fallbackReason: string;
		onCompute: () => void;
		onRun: () => void;
		onCancel: () => void;
		onAsk: () => void;
		onOpenSettings: () => void;
		onSaveQuery: () => void;
		onDeleteQuery: (index: number) => void;
		onLoadQuery: (index: number) => void;
	} = $props();
</script>

<Panel title="Query" tag="select · joins · where" info="SQL text and saved queries. Ctrl+Enter computes the plan in the Wasm worker; the agentic run uses the same SQL.">
	<SqlWorkbench
		{value}
		{oninput}
		{peerUrl}
		{onPeerUrlInput}
		{running}
		{canAsk}
		{error}
		{peer}
		{mcpNote}
		{scenarios}
		{agenticFallback}
		{fallbackReason}
		{onCompute}
		{onRun}
		{onCancel}
		{onAsk}
		{onOpenSettings}
		{onSaveQuery}
		{onDeleteQuery}
		{onLoadQuery}
	/>
</Panel>
