<script lang="ts">
	// Query panel: the SQL editor, the run controls and the peer/consent notes.
	import type { PeerResult } from '#lib/agents/orchestrator';
	import type { RunError } from '#lib/agents/errors';
	import type { BatchResult, DialectDetection, SqlDialect } from '#lib/types/plan';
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
		batch,
		batchError,
		statements,
		statementIndex,
		onStatementChange,
		dialect,
		dialectOverride,
		onDialectChange,
		presetDialect,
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
		batch: BatchResult | null;
		batchError: string | null;
		statements: string[];
		statementIndex: number;
		onStatementChange: (index: number) => void;
		dialect: DialectDetection | null;
		dialectOverride: 'auto' | SqlDialect;
		onDialectChange: (value: 'auto' | SqlDialect) => void;
		presetDialect: string;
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
		{batch}
		{batchError}
		{statements}
		{statementIndex}
		{onStatementChange}
		{dialect}
		{dialectOverride}
		{onDialectChange}
		{presetDialect}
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
