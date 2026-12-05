<script lang="ts">
	// The optimization workspace: catalog and query on the left, the plan,
	// rationale and agent loop on the right. All state lives in the session.
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import { formatDuration } from '#lib/format';
	import AgentLoopTimeline from './AgentLoopTimeline.svelte';
	import AssistantPanel from './AssistantPanel.svelte';
	import CatalogPanel from './CatalogPanel.svelte';
	import Panel from './Panel.svelte';
	import PlanDiffView from './PlanDiffView.svelte';
	import RationalePanel from './RationalePanel.svelte';
	import SqlEditorPanel from './SqlEditorPanel.svelte';

	let { session, onOpenSettings }: { session: PlaygroundSession; onOpenSettings: () => void } = $props();

	// The pill names the source of the duration: Wasm for the deterministic
	// path, the agentic loop when any model turn contributed.
	const planDuration = $derived(
		session.result
			? `${session.result.mode === 'deterministic' ? 'Wasm' : 'Agentic run'}: ${formatDuration(session.result.metrics.ms)}`
			: undefined
	);
</script>

<main class="grid items-start gap-4 lg:grid-cols-12">
	<div class="grid min-w-0 gap-4 lg:sticky lg:top-4 lg:col-span-5 lg:self-start">
		<CatalogPanel
			catalog={session.catalog}
			presets={session.presets}
			presetName={session.presetName}
			busy={session.running}
			discoveredDatabases={session.discoveredDatabases}
			databases={session.catalogDatabases}
			federated={session.mcpCatalog ?? undefined}
			onMountDatabases={(names) => session.mountDatabases(names)}
			onSelectPreset={(name) => session.selectPreset(name)}
			onParse={(format, content) => session.parseCatalog(format, content)}
			onImport={(files, mode) => session.importCatalog(files, mode)}
			onAttachDatabase={(name, dialect) => session.attachDatabase(name, dialect)}
			onAddSchema={(database, name) => session.addSchema(database, name)}
			onAddTable={(table, target) => session.addTable(table, target)}
			onAddTableSql={(sql) => session.importCatalog([{ name: 'table.sql', content: sql }], 'merge')}
			onDeleteTable={(name) => session.deleteTable(name)}
			onAddIndex={(table, index) => session.addIndex(table, index)}
			onDeleteIndex={(table, name) => session.deleteIndex(table, name)}
		/>

		<SqlEditorPanel
			value={session.sql}
			oninput={(value) => (session.sql = value)}
			peerUrl={session.peerUrl}
			onPeerUrlInput={(value) => (session.peerUrl = value)}
			running={session.running}
			canAsk={Boolean(session.peerUrl.trim() || session.network?.peers.length)}
			error={session.error}
			peer={session.peerResult}
			mcpNote={session.mcpNote}
			scenarios={session.scenarios}
			agenticFallback={session.agenticFallback}
			fallbackReason={session.fallbackReason}
			batch={session.batch}
			batchError={session.batchError}
			statements={session.statements}
			statementIndex={session.statementIndex}
			onStatementChange={(index) => session.setStatement(index)}
			dialect={session.dialect}
			dialectOverride={session.dialectOverride}
			onDialectChange={(value) => session.setDialect(value)}
			presetDialect={session.presetDialect}
			onCompute={() => session.computePlan()}
			onRun={() => session.runAgentic()}
			onCancel={() => session.cancel()}
			onAsk={() => session.askPeer()}
			{onOpenSettings}
			onSaveQuery={() => session.saveQuery()}
			onDeleteQuery={(index) => session.deleteQuery(index)}
			onLoadQuery={(index) => session.loadQuery(index)}
		/>
	</div>

	<div class="grid min-w-0 gap-4 lg:col-span-7">
		<Panel
			title="Plan cost"
			tag={planDuration}
			info="Deterministic Wasm estimate before and after the proposed indexes, including the chosen access path and page reads."
		>
			<PlanDiffView
				result={session.result}
				onApplyIndex={(index) => session.applyRecommendedIndex(index)}
				appliedIndexes={session.appliedIndexes}
				appliedCandidates={session.appliedCandidates}
				summaryBytes={session.batch?.plan_summary_bytes ?? null}
				planSummaries={session.batch?.top_k_summaries ?? []}
			/>
		</Panel>

		{#if session.result && session.result.trace.length > 0}
			<RationalePanel result={session.result} onAskPeer={() => void session.askPeer()} />
		{/if}

		<AssistantPanel
			messages={session.assistantMessages}
			busy={session.assistantBusy}
			error={session.assistantError}
			model={session.assistantModel}
			onAsk={(text) => void session.askAssistant(text)}
			onStop={() => session.cancel()}
			onLoadSql={(sql) => session.loadAssistantSql(sql)}
		/>

		<AgentLoopTimeline
			agents={session.agentNames}
			status={session.agentStatus}
			startedAt={session.agentStartedAt}
			models={session.agentModels}
			limits={session.network?.limits}
			trace={session.running ? [] : (session.result?.trace ?? [])}
			invocations={session.result?.metrics.invocations ?? 0}
			toolCalls={session.result?.metrics.toolCalls ?? 0}
			running={session.running}
			fallbackReason={session.fallbackReason}
			stageNames={[...session.lifecycleStages]}
			stages={session.lifecycleStatus}
		/>
	</div>
</main>
