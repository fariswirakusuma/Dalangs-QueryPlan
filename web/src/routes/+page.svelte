<script lang="ts">
	import { onMount } from 'svelte';
	import AgentPipeline from '#lib/components/AgentPipeline.svelte';
	import DalangsLogo from '#lib/components/DalangsLogo.svelte';
	import AgentTrace from '#lib/components/AgentTrace.svelte';
	import CatalogEditor from '#lib/components/CatalogEditor.svelte';
	import ConsentModal from '#lib/components/ConsentModal.svelte';
	import PlanDiffView from '#lib/components/PlanDiffView.svelte';
	import SettingsDialog from '#lib/components/SettingsDialog.svelte';
	import SqlWorkbench from '#lib/components/SqlWorkbench.svelte';
	import TelemetryPanel from '#lib/components/TelemetryPanel.svelte';
	import { PlaygroundSession } from '#lib/agents/session.svelte';

	// The route owns markup and form state only. Every runtime decision lives in
	// PlaygroundSession, which talks to the wasm bridge and the agent runtime.
	const session = new PlaygroundSession();

	type Tab = 'overview' | 'optimization' | 'telemetry';
	let tab = $state<Tab>('optimization');
	let settingsOpen = $state(false);

	onMount(() => {
		void session.boot();
		return () => session.dispose();
	});

	const runtimeLabel = $derived(
		session.inferenceTarget === 'none'
			? 'deterministic · no credential'
			: `inference · ${session.inferenceTarget}${session.agentSlotCount > 0 ? ` · ${session.agentSlotCount} slot${session.agentSlotCount === 1 ? '' : 's'}` : ''}`
	);

	const tabs: { id: Tab; label: string }[] = [
		{ id: 'overview', label: 'Overview' },
		{ id: 'optimization', label: 'Query Optimization' },
		{ id: 'telemetry', label: 'Telemetry & Audit' }
	];

	function launchPreset(name: string) {
		session.selectPreset(name);
		tab = 'optimization';
	}

	async function runDemo() {
		session.selectPreset('ecommerce');
		tab = 'optimization';
		await session.computePlan();
	}

	const presetCopy: Record<string, { blurb: string; meta: string }> = {
		ecommerce: { blurb: '5M orders · multi-table JOIN & filter latency', meta: '4 tables' },
		airlines: { blurb: 'Flights + bookings · date ranges & aggregations', meta: '3 tables' },
		campus: { blurb: 'Students + courses · nested loops & index projection', meta: '3 tables' },
		warehouse: { blurb: 'star schema · 99M-row facts & deep joins', meta: '67 tables' }
	};

	const agentCopy: Record<string, string> = {
		query_orchestrator: 'Orchestrates the analysis flow and calls the other agents',
		plan_detector: 'Detects slow table scans and join bottlenecks',
		index_projector: 'Designs the optimal index recommendations'
	};

	function fmt2(value: unknown): string {
		if (value === null || value === undefined || value === '—') return '—';
		const n = Number(value);
		if (!Number.isFinite(n)) return String(value);
		return n.toFixed(2);
	}

	const uniq = (arr: unknown): string[] => {
		const seen = new Set<string>();
		const out: string[] = [];
		if (!Array.isArray(arr)) return out;
		for (const v of arr) {
			if (typeof v !== 'string') continue;
			const s = v.trim();
			if (!s || seen.has(s)) continue;
			seen.add(s);
			out.push(s);
		}
		return out;
	};

	const limits = $derived(
		session.network
			? [
					['max_delegation_depth', session.network.limits.max_delegation_depth],
					['max_agent_invocations', session.network.limits.max_agent_invocations],
					['max_turns', session.network.limits.max_turns],
					['max_remote_calls', session.network.limits.max_remote_calls]
				]
			: []
	);
</script>

<svelte:head>
	<title>Dalangs QueryPlan — browser SQL plan optimizer</title>
	<meta
		name="description"
		content="Deterministic Go WebAssembly SQL execution plan cost model inside a browser multi-agent runtime."
	/>
</svelte:head>

<header class="w-full bg-[#131C2E] text-[#F8FAFC] border-b border-[#1E293B]">
	<div class="shell header-inner h-14 flex items-center justify-between">
		<div class="flex items-center gap-3">
			<DalangsLogo />
			<span class="text-base font-semibold tracking-tight text-[#F8FAFC]">Dalangs QueryPlan</span>
			<span class="header-subtitle hidden sm:inline-block text-xs font-mono text-[#94A3B8] border-l border-[#334155] pl-3">Browser-Native Multi-Agent SQL Optimizer</span>
		</div>
		<div class="flex items-center gap-3">
			<span
				class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-mono
					{session.status === 'ready'
						? 'border-[#99F6E4] bg-[#F0FDFA] text-[#0F766E]'
						: session.status === 'error'
							? 'border-[#FCA5A5] bg-[#FEF2F2] text-[#DC2626]'
							: 'border-[#334155] bg-[#1E293B] text-[#94A3B8]'}"
			>
				{session.status === 'ready' ? 'network validated' : session.status}
			</span>
			<span class="runtime-badge inline-flex items-center rounded-full border border-[#334155] bg-[#1E293B] px-2.5 py-0.5 text-xs font-mono text-[#E2E8F0]">
				{runtimeLabel}
			</span>
			<button
				class="header-btn"
				onclick={() => (settingsOpen = true)}
			>
				Inference
			</button>
			<button
				class="header-btn disabled:opacity-40 disabled:cursor-not-allowed"
				onclick={() => session.discoverMcp()}
				disabled={session.status !== 'ready'}
			>
				MCP
			</button>
		</div>
	</div>
</header>

<div class="page">

	{#if session.status === 'error'}
		<section class="panel">
			<h2 class="panel-title">Fail-closed</h2>
			<p class="error" role="alert">{session.problem}</p>
		</section>
	{:else if session.status === 'loading'}
		<section class="panel">
			<p class="muted">Loading the published network, telemetry contract, and presets…</p>
		</section>
	{:else}
		<div class="tabs" role="tablist" aria-label="Workspace">
			{#each tabs as entry (entry.id)}
				<button
					role="tab"
					id={`tab-${entry.id}`}
					aria-selected={tab === entry.id}
					aria-controls={`panel-${entry.id}`}
					class:active={tab === entry.id}
					onclick={() => (tab = entry.id)}
				>
					{entry.label}
				</button>
			{/each}
		</div>

		<div id="panel-overview" role="tabpanel" aria-labelledby="tab-overview" hidden={tab !== 'overview'}>
			<!-- Guided launchpad: value proposition first, raw state second. -->
			<article class="banner">
				<div class="banner-body">
					<h2>Simulate SQL plan costs and find the best index — in the browser.</h2>
					<p>
						Dalangs runs the query planner locally as Go WebAssembly. No SQL, no row data, and no
						credentials leave this tab. Pick a schema, write or load a query, and see the cost before
						and after every index the engine recommends.
					</p>
					<div class="banner-actions">
						<button class="btn-primary" onclick={() => (tab = 'optimization')}>Launch Query Workbench</button>
						<button class="btn-secondary" onclick={runDemo}>Run Interactive Demo</button>
					</div>
				</div>
			</article>

			<div class="steps">
				<article class="step">
					<span class="step-no">01</span>
					<h3>Schema</h3>
					<p>Pick a preset or add tables and index candidates.</p>
				</article>
				<article class="step">
					<span class="step-no">02</span>
					<h3>Analyze &amp; Project</h3>
					<p>Run the Wasm planner, spot the bottleneck, see the cheaper plan.</p>
				</article>
				<article class="step">
					<span class="step-no">03</span>
					<h3>Export DDL</h3>
					<p>Copy the recommended index DDL straight into your database.</p>
				</article>
			</div>

			<div class="cards">
				<article class="panel">
					<div class="panel-head"><h2>Contract set</h2></div>
					<p class="status" class:ok={session.contractOk}>
						{session.contractOk
							? 'agent-manifest.json and dalangs_network.json agree'
							: `${session.contractChecks.length} contract check(s) failed`}
					</p>
					{#if !session.contractOk}
						<ul class="problems">
							{#each session.contractChecks as problem}
								<li>{problem}</li>
							{/each}
						</ul>
					{/if}
					<dl class="facts">
						<dt>Front agent</dt>
						<dd>{session.network?.front_agent ?? '—'}</dd>
						<dt>Agents</dt>
						<dd>{session.agentNames.join(', ') || '—'}</dd>
					</dl>
					<details class="tech">
						<summary>Technical contract &amp; runtime specs</summary>
						<ul class="facts-list">
							{#each limits as [name, value]}
								<li><code>{name}</code> <span>{value}</span></li>
							{/each}
							<li><code>agent-manifest.json</code> <span>{session.contractOk ? 'valid' : 'invalid'}</span></li>
						</ul>
					</details>
				</article>

				<article class="panel">
					<div class="panel-head"><h2>Agent graph</h2></div>
					<AgentPipeline agents={session.agentNames} status={session.agentStatus} />
					<ul class="agents">
						{#each session.network?.agents ?? [] as agent (agent.name)}
							<li>
								<span class="agent-name">{agent.name}</span>
								<span class="agent-desc">{agentCopy[agent.name] ?? agent.role}</span>
								<span class="agent-links">
									{agent.allow_delegation.length > 0
										? `→ ${agent.allow_delegation.join(', ')}`
										: 'no delegation'}
								</span>
							</li>
						{/each}
					</ul>
				</article>

				<article class="panel">
					<div class="panel-head">
						<h2>Wasm worker</h2>
						<span class="tag" class:ok={session.workerReady}>{session.workerReady ? 'ready' : 'booting'}</span>
					</div>
					<dl class="facts">
						<dt>Boot latency</dt>
						<dd>{fmt2(session.metric('wasm_exec_duration_ms'))} ms</dd>
						<dt>Memory footprint</dt>
						<dd>{fmt2((Number(session.metric('wasm_linear_memory_pages') ?? 0) * 64) / 1024)} MB ({session.metric('wasm_linear_memory_pages') ?? '—'} pages)</dd>
						<dt>Bridge overhead</dt>
						<dd>{fmt2(session.metric('js_wasm_bridge_overhead_ms'))} ms</dd>
						<dt>Heap allocated</dt>
						<dd>{fmt2((Number(session.metric('wasm_heap_alloc_bytes') ?? 0) / 1024 / 1024))} MB</dd>
					</dl>
					<button class="secondary" onclick={() => (tab = 'telemetry')}>Open telemetry</button>
				</article>
			</div>

			<article class="panel presets">
				<div class="panel-head">
					<h2>Quick launch</h2>
					<span class="tag">preset → query workspace</span>
				</div>
				<div class="preset-buttons">
					{#each session.presets as preset (preset.name)}
						{@const copy = presetCopy[preset.name] ?? { blurb: `${preset.tables.length} tables`, meta: `${preset.tables.length} tables` }}
						<button class="preset" onclick={() => launchPreset(preset.name)}>
							<span class="preset-name">{preset.display_name ?? preset.name}</span>
							<span class="preset-blurb">{copy.blurb}</span>
							<span class="preset-meta">{copy.meta} · Click to load →</span>
						</button>
					{/each}
				</div>
			</article>
		</div>

		<div id="panel-optimization" role="tabpanel" aria-labelledby="tab-optimization" hidden={tab !== 'optimization'}>
			<main>
				<div class="column">
					<section class="panel">
						<div class="panel-head">
							<h2>Catalog</h2>
							<span class="tag"><i class="dot" aria-hidden="true"></i>{session.presetName || 'preset'}</span>
						</div>
						<CatalogEditor
							catalog={session.catalog}
							presets={session.presets}
							presetName={session.presetName}
							busy={session.running}
							onSelectPreset={(name) => session.selectPreset(name)}
							onParse={(format, content) => session.parseCatalog(format, content)}
							onAddTable={(table) => session.addTable(table)}
							onDeleteTable={(name) => session.deleteTable(name)}
							onAddIndex={(table, index) => session.addIndex(table, index)}
							onDeleteIndex={(table, name) => session.deleteIndex(table, name)}
						/>
					</section>
				</div>

				<div class="column">
					<section class="panel">
						<div class="panel-head">
							<h2>Query</h2>
							<span class="tag">select · joins · where</span>
						</div>
						<SqlWorkbench
							value={session.sql}
							oninput={(value) => (session.sql = value)}
							peerUrl={session.peerUrl}
							onPeerUrlInput={(value) => (session.peerUrl = value)}
							running={session.running}
							canAsk={Boolean(session.result)}
							error={session.error}
							peer={session.peerResult}
							mcpNote={session.mcpNote}
							scenarios={session.scenarios}
							agenticFallback={session.agenticFallback}
							onCompute={() => session.computePlan()}
							onRun={() => session.runAgentic()}
							onCancel={() => session.cancel()}
							onAsk={() => session.askPeer()}
							onOpenSettings={() => (settingsOpen = true)}
							onSaveQuery={() => session.saveQuery()}
							onDeleteQuery={(index) => session.deleteQuery(index)}
							onLoadQuery={(index) => session.loadQuery(index)}
						/>
					</section>

					<section class="panel">
						<div class="panel-head">
							<h2>Plan cost</h2>
							{#if session.result}<span class="tag">{session.result.metrics.ms.toFixed(0)} ms</span>{/if}
						</div>
						<PlanDiffView result={session.result} onApplyIndex={(index) => void session.applyRecommendedIndex(index)} />
					</section>

					{#if session.result && session.result.trace.length > 0}
						{@const tradeoffs = uniq(session.result?.summary.tradeoffs).filter((t) => t !== session.result?.projection.write_overhead_tradeoff)}
						{@const verifySteps = uniq(session.result?.summary.verification_steps)}
						<section class="panel">
							<div class="panel-head">
								<h2>Architectural Rationale &amp; Trade-Offs</h2>
								<span class="tag" class:llm-tag={session.result.mode !== 'deterministic'} class:det-tag={session.result.mode === 'deterministic'}>
									{session.result.mode === 'deterministic' ? 'Deterministic' : session.result.mode === 'mixed' ? 'Mixed' : 'LLM'}
								</span>
							</div>
							<div class="rationale">
								<h3>Executive diagnosis</h3>
								<p>{session.result.summary.executive_diagnosis}</p>

								<h3>Index column-order reasoning</h3>
								{#if session.result.projection.recommended_indexes.length > 0}
									<ul>
										{#each session.result.projection.recommended_indexes as idx}
											{@const rec = idx as Record<string, unknown>}
											<li>
												<strong class="mono">{String(rec.name ?? 'index')}</strong>
												on <span class="mono">{String(rec.table ?? '')}({Array.isArray(rec.columns) ? rec.columns.join(', ') : ''})</span>
												{#if typeof rec.rationale === 'string' && rec.rationale}
													<span class="muted"> — {rec.rationale}</span>
												{/if}
											</li>
										{/each}
									</ul>
								{:else}
									<p class="muted small">No index candidate recommended; existing access path retained.</p>
								{/if}

								<h3>Write-amplification trade-offs</h3>
								<p>{session.result.projection.write_overhead_tradeoff}</p>
								{#if tradeoffs.length > 0}
									<ul>
										{#each tradeoffs as t}
											<li>{t}</li>
										{/each}
									</ul>
								{/if}

								{#if session.result.projection.query_rewrite_suggestion}
									<h3>Query rewrite suggestion</h3>
									<p>{session.result.projection.query_rewrite_suggestion}</p>
								{/if}

								{#if session.result.summary.accepted_candidates?.length || session.result.summary.rejected_candidates?.length}
									<h3>Candidate verification (Wasm-scored)</h3>
									<ul>
										{#each (session.result.summary.accepted_candidates ?? []) as c}
											<li><strong>Accepted</strong> — {String((c.index as any)?.name ?? c.ddl ?? 'candidate')}: {String(c.reason ?? '')}</li>
										{/each}
										{#each (session.result.summary.rejected_candidates ?? []) as c}
											<li><strong>Rejected</strong> — {String((c.index as any)?.name ?? c.ddl ?? 'candidate')}: {String(c.reason ?? '')}</li>
										{/each}
									</ul>
								{/if}

								{#if verifySteps.length > 0}
									<h3>Verification steps</h3>
									<ul>
										{#each verifySteps as step}
											<li>{step}</li>
										{/each}
									</ul>
								{/if}

								{#if session.result.summary.dba_audit_required}
									<div class="dba-audit" role="note">
										<p><strong>DBA audit recommended:</strong> {session.result.summary.dba_audit_reason}</p>
										<button class="secondary dba-btn" onclick={() => void session.askPeer()}>Ask DBA Policy Peer</button>
									</div>
								{/if}
							</div>
						</section>
					{/if}

					<section class="panel">
						<div class="panel-head">
							<h2>Agent loop</h2>
							{#if session.result && session.result.trace.length > 0}
								<span class="tag">
									{session.result.metrics.invocations} invocations · {session.result.metrics.toolCalls} tools
								</span>
							{:else}
								<span class="tag">0 invocations · local Wasm only</span>
							{/if}
						</div>
						<AgentPipeline agents={session.agentNames} status={session.agentStatus} />
						<AgentTrace trace={session.result?.trace ?? []} />
					</section>
				</div>
			</main>
		</div>

		<div id="panel-telemetry" role="tabpanel" aria-labelledby="tab-telemetry" hidden={tab !== 'telemetry'}>
			<section class="panel">
				<div class="panel-head">
					<h2>Wasm telemetry</h2>
					<span class="tag">declared by telemetry.json · values as emitted</span>
				</div>
				<TelemetryPanel rows={session.rows} unknown={session.unknownMetrics} />
			</section>

			<div class="audit">
				<article class="panel">
					<div class="panel-head"><h2>sly_data</h2></div>
					<p class="facts-line">
						policy <code>{session.network?.sly_data.policy}</code>
					</p>
					<table>
						<thead>
							<tr><th>field</th><th>scope</th></tr>
						</thead>
						<tbody>
							{#each session.network?.sly_data.fields ?? [] as field (field.name)}
								<tr><td class="mono">{field.name}</td><td>{field.scope}</td></tr>
							{/each}
						</tbody>
					</table>
					<p class="facts-line">
						filtered fields this run
						<code>{session.metric('sly_data_filtered_fields_count') ?? '—'}</code>
					</p>
				</article>

				<article class="panel">
					<div class="panel-head">
						<h2>Consent audit</h2>
						<span class="tag">{session.consentLog.length} decision(s)</span>
					</div>
					{#if session.consentLog.length === 0}
						<p class="muted small">No consent decision has been taken in this tab.</p>
					{:else}
						<table>
							<thead>
								<tr><th>kind</th><th>target</th><th>decision</th></tr>
							</thead>
							<tbody>
								{#each session.consentLog as entry, index (index)}
									<tr>
										<td class="mono">{entry.kind}</td>
										<td class="target">{entry.target}</td>
										<td class:denied={entry.decision === 'denied'}>{entry.decision}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					{/if}
					<p class="facts-line">
						last outcome <code>{session.metric('operation_outcome_status') ?? '—'}</code>
					</p>
				</article>
			</div>
		</div>
	{/if}
</div>

<ConsentModal request={session.consentRequest} onDecide={(decision) => session.decideConsent(decision)} />

{#if settingsOpen}
	<SettingsDialog
		initial={session.settings}
		agents={session.agentNames}
		onSave={(next) => {
			settingsOpen = false;
			void session.saveSettings(next);
		}}
		onClose={() => (settingsOpen = false)}
	/>
{/if}

<style>
	/* Fluid industrial container: full width up to 1440px with thin,
	   proportional side gutters. No Bootstrap, no fixed 12-column grid. */
	.shell {
		width: 100%;
		max-width: 1440px;
		margin-inline: auto;
		padding-inline: clamp(0.75rem, 2vw, 1.5rem);
	}

	.page {
		box-sizing: border-box;
		width: 100%;
		max-width: 1440px;
		margin-inline: auto;
		padding-inline: clamp(0.75rem, 2vw, 1.5rem);
		padding-block: 1.25rem 3rem;
	}










	.dot {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: #0d9488;
	}

	.header-btn {
		display: inline-flex;
		align-items: center;
		background-color: #1e293b;
		color: #f8fafc;
		border: 1px solid #334155;
		padding: 0.375rem 0.75rem;
		border-radius: 6px;
		font-size: 0.75rem;
		font-weight: 500;
		transition: background-color 0.15s ease;
		cursor: pointer;
	}

	.header-btn:hover:not(:disabled) {
		background-color: #334155;
	}

	/* Tabs: a segmented instrument switch, not navigation. Scrolls sideways
	   instead of overflowing when the labels are wider than the viewport. */
	.tabs {
		display: flex;
		gap: 0.25rem;
		margin-bottom: 1rem;
		border-bottom: 1px solid var(--border-crisp);
		overflow-x: auto;
		white-space: nowrap;
		-webkit-overflow-scrolling: touch;
	}

	.tabs button {
		border: 0;
		border-bottom: 2px solid transparent;
		border-radius: 0;
		background: transparent;
		padding: 0.5rem 0.85rem;
		color: var(--text-muted);
		font-size: 12px;
		font-weight: 600;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		white-space: nowrap;
		flex: 0 0 auto;
	}

	.tabs button:hover:not(.active) {
		color: var(--text-primary);
	}

	.tabs button.active {
		border-bottom-color: #0D9488;
		color: #0F766E;
		font-weight: 600;
	}

	.cards {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr));
		gap: 1rem;
		align-items: start;
	}

	.presets {
		margin-top: 1rem;
	}

	.preset-buttons {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.preset {
		display: grid;
		gap: 0.1rem;
		text-align: left;
		padding: 0.5rem 0.75rem;
	}

	.preset-name {
		font-weight: 600;
	}

	.preset-meta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	main {
		display: grid;
		grid-template-columns: minmax(320px, 380px) minmax(0, 1fr);
		gap: 1rem;
		align-items: start;
	}

	.column {
		display: grid;
		gap: 1rem;
		min-width: 0;
	}

	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.tag.ok {
		border-color: rgba(21, 128, 61, 0.45);
		background: rgba(21, 128, 61, 0.07);
		color: var(--ok);
	}


	.panel {
		box-sizing: border-box;
		width: 100%;
		min-width: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1rem 1.1rem;
		box-shadow: var(--shadow-panel);
	}

	.panel-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		margin-bottom: 0.85rem;
		padding-bottom: 0.6rem;
		border-bottom: 1px solid var(--bg-subtle);
	}

	.panel-head h2,
	.panel-title {
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}

	.panel-title {
		margin-bottom: 0.6rem;
	}

	.status {
		margin: 0 0 0.6rem;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
	}

	.status.ok {
		color: var(--ok);
	}

	.problems {
		margin: 0 0 0.6rem;
		padding-left: 1.1rem;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 11px;
	}

	.facts {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		gap: 0.2rem 0.75rem;
		margin: 0;
		font-size: 12px;
	}

	.facts dt {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	.facts dd {
		margin: 0;
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
		overflow-wrap: anywhere;
	}

	.agents {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.4rem;
	}

	.agents li {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 0.1rem 0.5rem;
		border-left: 2px solid var(--border-crisp);
		padding-left: 0.6rem;
	}

	.agent-name {
		font-family: var(--mono);
		font-size: 12px;
		font-weight: 600;
	}

	.agent-desc {
		color: var(--text-muted);
		font-size: 11.5px;
		line-height: 1.35;
	}

	.agent-links {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	.audit {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
		gap: 1rem;
		margin-top: 1rem;
		align-items: start;
	}

	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 12px;
	}

	th,
	td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.3rem 0.4rem;
		text-align: left;
	}

	th {
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.mono {
		font-family: var(--mono);
	}

	.target {
		font-family: var(--mono);
		font-size: 11px;
		overflow-wrap: anywhere;
	}

	td.denied {
		color: var(--danger);
	}

	.facts-line {
		margin: 0.6rem 0 0;
		color: var(--text-muted);
		font-size: 12px;
	}

	.facts-line code {
		color: var(--text-primary);
	}

	.secondary {
		background: var(--bg-surface);
	}

	.small {
		font-size: 12px;
	}

	.muted {
		color: var(--text-muted);
	}

	.error {
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	@media (max-width: 900px) {
		main {
			grid-template-columns: 1fr;
		}
	}

	@media (max-width: 768px) {
		.header-inner {
			flex-wrap: wrap;
			height: auto;
			padding-block: 0.5rem;
			gap: 0.5rem;
		}

		.header-subtitle,
		.runtime-badge {
			display: none;
		}

		.header-btn {
			min-height: 44px;
		}

		.tabs button {
			min-height: 44px;
		}
	}
	/* Guided launchpad. */
	.banner {
		border: 1px solid #e2e8f0;
		border-left: 4px solid #0d9488;
		border-radius: 8px;
		background: #ffffff;
		padding: 1rem 1.15rem;
		margin-bottom: 1rem;
		box-shadow: var(--shadow-panel);
	}

	.banner-body h2 {
		margin: 0 0 0.35rem;
		color: var(--text-primary);
		font-size: 15px;
		font-weight: 600;
		letter-spacing: -0.01em;
	}

	.banner-body p {
		margin: 0 0 0.75rem;
		color: var(--text-muted);
		font-size: 13px;
		line-height: 1.5;
		max-width: 72ch;
	}

	.banner-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.btn-primary {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid #0f766e;
		border-radius: 6px;
		background: #0d9488;
		color: #ffffff;
		font-size: 13px;
		font-weight: 600;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
		transition: background-color 120ms ease;
	}

	.btn-primary:hover {
		background: #0f766e;
	}

	.btn-secondary {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid #cbd5e1;
		border-radius: 6px;
		background: #ffffff;
		color: #1e293b;
		font-size: 13px;
		font-weight: 600;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
		transition: background-color 120ms ease;
	}

	.btn-secondary:hover {
		background: #f1f5f9;
	}

	.steps {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
		gap: 0.75rem;
		margin-bottom: 1rem;
	}

	.step {
		border: 1px solid var(--border-crisp);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 0.75rem 0.85rem;
	}

	.step-no {
		display: inline-block;
		margin-bottom: 0.25rem;
		color: #0d9488;
		font-family: var(--mono);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
	}

	.step h3 {
		margin: 0 0 0.2rem;
		font-size: 13px;
		font-weight: 600;
	}

	.step p {
		margin: 0;
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.4;
	}

	.tech {
		margin-top: 0.6rem;
		border-top: 1px solid var(--bg-subtle);
		padding-top: 0.4rem;
	}

	.tech summary {
		cursor: pointer;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.tech summary:hover {
		color: var(--text-primary);
	}

	.facts-list {
		list-style: none;
		margin: 0.4rem 0 0;
		padding: 0;
		display: grid;
		gap: 0.2rem;
		font-family: var(--mono);
		font-size: 11px;
	}

	.facts-list li {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		color: var(--text-muted);
	}

	.facts-list code {
		color: var(--text-primary);
	}

	.preset {
		display: grid;
		gap: 0.15rem;
		text-align: left;
		padding: 0.6rem 0.8rem;
		min-width: 12rem;
		transition:
			border-color 120ms ease,
			box-shadow 120ms ease;
	}

	.preset:hover {
		border-color: #0d9488;
		box-shadow: var(--shadow-panel);
	}

	.preset-name {
		font-weight: 600;
		font-size: 13px;
	}

	.preset-blurb {
		color: var(--text-muted);
		font-size: 11.5px;
		line-height: 1.3;
	}

	.preset-meta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.rationale h3 { margin: 0.8rem 0 0.25rem; color: var(--text-muted); font-size: 11px; font-weight: 700; letter-spacing: 0.07em; text-transform: uppercase; }
	.rationale h3:first-child { margin-top: 0; }
	.dba-audit { margin-top: 0.85rem; padding: 0.65rem 0.75rem; border: 1px solid #f59e0b; border-radius: 8px; background: #fffbeb; }
	.dba-audit p { margin: 0 0 0.5rem; font-size: 12.5px; }
	.dba-btn { font-size: 12px; padding: 0.35rem 0.6rem; }
	.rationale p { margin: 0; font-size: 12px; line-height: 1.5; }
	.rationale ul { margin: 0.3rem 0 0; padding-left: 1.1rem; font-size: 12px; display: grid; gap: 0.2rem; }
	.rationale li { overflow-wrap: anywhere; }
	.llm-tag { color: #0F766E; background: #F0FDFA; border-color: #99F6E4; }
	.det-tag { color: #475569; background: #F8FAFC; border-color: #CBD5E1; }

	@media (max-width: 768px) {
		.banner-actions {
			flex-direction: column;
		}

		.btn-primary,
		.btn-secondary {
			width: 100%;
			justify-content: center;
			min-height: 44px;
		}
	}
</style>
