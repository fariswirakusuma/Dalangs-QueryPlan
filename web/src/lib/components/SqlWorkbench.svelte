<script lang="ts">
	import type { PeerResult } from '#lib/agents/orchestrator';
	import type { RunError } from '#lib/agents/errors';
	import type { BatchResult, DialectDetection, SqlDialect } from '#lib/types/plan';
	import { dialectLabel } from '#lib/catalog/dialects';

	let {
		value,
		oninput,
		peerUrl = '',
		onPeerUrlInput = () => {},
		running,
		canAsk,
		error,
		peer,
		mcpNote,
		scenarios,
		agenticFallback = false,
		fallbackReason = '',
		batch = null,
		batchError = null,
		statements = [],
		statementIndex = 0,
		onStatementChange = () => {},
		dialect = null,
		dialectOverride = 'auto',
		onDialectChange = () => {},
		presetDialect = 'postgres',
		onCompute,
		onRun,
		onCancel,
		onAsk,
		onAuditMigration = () => {},
		onOpenSettings,
		onSaveQuery,
		onDeleteQuery,
		onLoadQuery
	}: {
		value: string;
		oninput: (value: string) => void;
		peerUrl?: string;
		onPeerUrlInput?: (value: string) => void;
		running: boolean;
		canAsk: boolean;
		error: RunError | null;
		peer: PeerResult | null;
		mcpNote: string;
		scenarios: { label: string; sql: string }[];
		agenticFallback?: boolean;
		fallbackReason?: string;
		batch?: BatchResult | null;
		batchError?: string | null;
		statements?: string[];
		statementIndex?: number;
		onStatementChange?: (index: number) => void;
		dialect?: DialectDetection | null;
		dialectOverride?: 'auto' | SqlDialect;
		onDialectChange?: (value: 'auto' | SqlDialect) => void;
		presetDialect?: string;
		onCompute: () => void;
		onRun: () => void;
		onCancel: () => void;
		onAsk: () => void | Promise<void>;
		onAuditMigration?: () => void | Promise<void>;
		onOpenSettings: () => void;
		onSaveQuery: () => void;
		onDeleteQuery: (index: number) => void;
		onLoadQuery: (index: number) => void;
	} = $props();

	const DIALECT_OPTIONS: { value: 'auto' | SqlDialect; label: string }[] = [
		{ value: 'auto', label: 'Auto' },
		{ value: 'postgres', label: 'PostgreSQL' },
		{ value: 'mysql', label: 'MySQL' },
		{ value: 'duckdb', label: 'DuckDB' },
		{ value: 'sqlite', label: 'SQLite' },
		{ value: 'tsql', label: 'SQL Server' }
	];
	const pill = $derived(
		dialectOverride !== 'auto'
			? `OVERRIDE: ${dialectLabel(dialectOverride).toUpperCase()}`
			: dialect
				? `DETECTED: ${dialectLabel(dialect.dialect).toUpperCase()}`
				: `AUTO · ${dialectLabel(presetDialect).toUpperCase()} CATALOG`
	);
	// A pill with no cue behind it says so in the tooltip instead of printing a
	// meaningless 0%. Cues live in the tooltip only.
	const cues = $derived(dialectOverride === 'auto' ? (dialect?.cues ?? []) : []);
	const confidence = $derived(
		dialectOverride === 'auto' && dialect && dialect.confidence > 0
			? Math.round(dialect.confidence * 100)
			: null
	);
	const cueTitle = $derived(
		dialectOverride !== 'auto'
			? 'Dialect chosen manually; the detector is bypassed'
			: cues.length
				? `${confidence !== null ? `${confidence}% · ` : ''}${cues.slice(0, 2).join(' · ')}`
				: 'No dialect cue; catalog default'
	);
	// A compact one-line preview so every statement is distinguishable.
	const statementLabel = (sql: string): string => {
		const flat = sql.replace(/\s+/g, ' ').trim();
		return flat.length > 32 ? `${flat.slice(0, 32)}…` : flat;
	};

	// Ask Peer is never a dead button: without a target it focuses the URL field
	// and explains what to enter, instead of silently disabling.
	let peerHint = $state('');
	let peerBusy = $state(false);
	// Query files replace the editor text; parsing and cost still run in Wasm.
	let queryFile = $state<HTMLInputElement | null>(null);
	async function loadQueryFile(event: Event): Promise<void> {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		try {
			oninput(await file.text());
		} finally {
			input.value = '';
		}
	}

	async function askPeer() {
		peerHint = '';
		if (!canAsk) {
			peerHint = 'Enter a peer network URL first, then click Consult Peer Agent.';
			document.getElementById('peer-url')?.focus();
			return;
		}
		peerBusy = true;
		try {
			await onAsk();
		} finally {
			peerBusy = false;
		}
	}
</script>

<div class="scenarios">
	{#each scenarios as scenario, index (index)}
		<span class="chip">
			<button class="chip-load" type="button" onclick={() => onLoadQuery(index)} title={scenario.sql}>
				{scenario.label}
			</button>
			<button
				class="chip-del"
				type="button"
				onclick={() => onDeleteQuery(index)}
				aria-label={`Delete scenario ${scenario.label}`}
				title="Delete scenario"
			>
				×
			</button>
		</span>
	{/each}
	<button class="chip-add" type="button" onclick={onSaveQuery}>+ Save query</button>
</div>

<div class="sql-toolbar">
	<div class="toolbar-left">
		<label for="dialect-select">Dialect</label>
		<select
			id="dialect-select"
			value={dialectOverride}
			onchange={(event) => onDialectChange(event.currentTarget.value as 'auto' | SqlDialect)}
			disabled={running}
		>
			{#each DIALECT_OPTIONS as option (option.value)}
				<option value={option.value}>{option.label}</option>
			{/each}
		</select>
		<span class="dialect-pill" data-testid="dialect-pill" title={cueTitle}>
			{pill}
			{#if confidence !== null}<span class="pct">{confidence}%</span>{/if}
		</span>
	</div>
	<div class="toolbar-actions">
		<div class="toolbar-primary">
			<button class="btn-compute" onclick={onCompute} disabled={running}>
				Compute Plan
			</button>
			<button class="btn-agentic" onclick={onRun} disabled={running}>
				Run Agentic Reasoning
			</button>
			<button
				class="btn-soft"
				type="button"
				onclick={() => void onAuditMigration()}
				disabled={running || value.trim() === ''}
				title="Send the active SQL statement to Migration Safety and audit it"
			>
				Audit as migration
			</button>
			<button class="btn-soft" type="button" onclick={() => queryFile?.click()} disabled={running}>
				Load query .sql
			</button>
			<input
				id="query-file"
				bind:this={queryFile}
				type="file"
				accept=".sql,text/plain"
				hidden
				onchange={loadQueryFile}
			/>
		</div>
		<div class="toolbar-secondary">
			{#if running}
				<button class="btn-stop" onclick={onCancel}>Stop Run</button>
			{/if}
			<button class="btn-peer" onclick={askPeer} disabled={running || peerBusy}>
				{peerBusy ? 'Consulting Peer…' : 'Consult Peer Agent'}
			</button>
			<span class="shortcut-hint">Ctrl + Enter runs Compute Plan</span>
		</div>
	</div>
</div>

<label for="sql">SQL query</label>
<textarea
	id="sql"
	value={value}
	oninput={(event) => oninput(event.currentTarget.value)}
	onkeydown={(event) => {
		if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
			event.preventDefault();
			onCompute();
		}
	}}
	spellcheck="false"
	rows="7"
></textarea>

{#if statements.length > 1}
	<label class="statement-picker" for="statement-select">
		<span>Statement</span>
		<select
			id="statement-select"
			value={statementIndex}
			onchange={(event) => onStatementChange(Number(event.currentTarget.value))}
			disabled={running}
		>
			{#each statements as statement, index (index)}
				<option value={index}>{index + 1} · {statementLabel(statement)}</option>
			{/each}
		</select>
	</label>
{/if}
{#if statements.length > 1}
	<p class="statement-hint">
		Batch grounds all {statements.length} statements; the plan shows statement {statementIndex + 1}.
	</p>
{/if}
<p class="run-hint">
	<strong>Compute Plan</strong>: local Wasm. <strong>Run Agentic Reasoning</strong>: 3-agent LLM loop.
</p>
{#if running}
	<div class="run-progress" role="progressbar" aria-label="Agent run in progress"><span></span></div>
{/if}

<div class="peer-input-row">
	<label for="peer-url">Peer network URL (optional cross-origin manifest/base)</label>
	<input
		id="peer-url"
		type="url"
		value={peerUrl}
		oninput={(event) => onPeerUrlInput(event.currentTarget.value)}
		placeholder="https://peer.example/agents/network"
		spellcheck="false"
		disabled={running}
	/>
	{#if peerHint}<p class="peer-hint" role="status">{peerHint}</p>{/if}
</div>

{#if agenticFallback}
	<div class="fallback-banner" role="status" class:llm-error={fallbackReason}>
		<p class="fallback-title">
			{fallbackReason ? `Deterministic Fallback (LLM error: ${fallbackReason})` : 'Deterministic fallback active'}
		</p>
		<p class="fallback-detail">
			{fallbackReason
				? 'The configured endpoint failed, so this run came from the local Wasm plan and heuristics. The provider message above is shown verbatim.'
				: 'Run Agentic Reasoning ran without an active inference key/endpoint, so results came from local deterministic heuristics. Configure an inference provider for LLM reasoning.'}
		</p>
		<div class="fallback-actions">
			<button class="secondary" onclick={onOpenSettings}>Configure OpenRouter (:free models) in Inference</button>
		</div>
	</div>
{/if}

{#if error}
	<div class="error" role="alert" data-kind={error.kind}>
		<p class="error-title">{error.title}</p>
		<p class="error-detail">{error.detail}</p>
		{#if error.hint}
			<p class="error-hint">{error.hint}</p>
		{/if}
		{#if error.canComputeLocally}
			<div class="error-actions">
				<button class="secondary" onclick={onOpenSettings}>Open Inference settings</button>
				<button class="secondary" onclick={onCompute} disabled={running}>Compute Plan</button>
			</div>
		{/if}
	</div>
{/if}

{#if peer}
	<div class="peer">
		<div class="peer-head">
			<span class="tag" class:ok={peer.outcome === 'answered'} class:warn={peer.outcome === 'unknown_outcome'} class:bad={peer.outcome !== 'answered' && peer.outcome !== 'unknown_outcome'}>
				peer · {peer.outcome}
			</span>
			{#if peer.keySent === false}
				<span class="tag key-guard">BYOK key not sent</span>
			{/if}
			<span class="source">source: {peer.source}</span>
		</div>
		{#if peer.detail}<p class="detail">{peer.detail}</p>{/if}
		{#if peer.keySent === false}
			<p class="key-line">
				The peer ran locally on the caller's router. No BYOK credential was sent to the peer origin.
			</p>
		{/if}
		{#if peer.body}<pre>{JSON.stringify(peer.body, null, 2)}</pre>{/if}
	</div>
{/if}

{#if mcpNote}
	<p class="note">{mcpNote}</p>
{/if}

{#if batchError}
	<p class="note batch-error" role="alert">Batch rejected: {batchError}</p>
{/if}
{#if batch}
	<p class="note">
		Batch: <span class="figure">{batch.statements.length}</span> statement(s),
		<span class="figure">{batch.top_k_summaries.length}</span> summary(ies),
		<span class="figure">{batch.plan_summary_bytes}</span> summary bytes.
	</p>
{/if}

<style>

	/* Two distinct paths: the local one works offline, the agentic one needs a
	   provider. The primary colour marks the one that always answers. */

	.scenarios {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.4rem;
		margin-bottom: 0.6rem;
	}

	.chip {
		display: inline-flex;
		align-items: center;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.05rem 0.1rem 0.05rem 0.35rem;
	}

	.chip-load,
	.chip-del,
	.chip-add {
		border: 0;
		background: transparent;
		box-shadow: none;
		cursor: pointer;
	}

	.chip-load {
		padding: 0.25rem 0.35rem;
		color: var(--text-primary);
		font-family: var(--mono);
		font-size: 11px;
	}

	.chip-del {
		width: 1.5rem;
		height: 1.5rem;
		color: var(--text-muted);
		font-size: 14px;
		line-height: 1;
		border-radius: 50%;
	}

	.chip-del:hover {
		background: rgba(220, 38, 38, 0.08);
		color: var(--danger);
	}

	.chip-add {
		border: 1px dashed var(--border-strong);
		border-radius: 999px;
		padding: 0.2rem 0.6rem;
		color: var(--text-muted);
		font-size: 11px;
	}

	.chip-add:hover {
		color: var(--text-primary);
		border-color: var(--text-primary);
	}

	.sql-toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.4rem 0.6rem;
		margin-bottom: 0.55rem;
		padding: 0.3rem 0.45rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: rgb(241 245 249 / 0.6);
	}
	.toolbar-left {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.4rem;
		min-width: 0;
	}
	.toolbar-actions {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
		margin-left: auto;
		min-width: 0;
	}
	.toolbar-primary,
	.toolbar-secondary {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		align-items: center;
		justify-content: flex-end;
	}
	.sql-toolbar label {
		margin-bottom: 0;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}
	.sql-toolbar select {
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: var(--bg-surface);
		color: var(--text-primary);
		font-family: var(--mono);
		font-size: 11px;
		padding: 0.15rem 0.3rem;
	}
	.dialect-pill {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
		white-space: nowrap;
	}
	.dialect-pill .pct {
		color: var(--text-primary);
		font-variant-numeric: tabular-nums;
	}

	.toolbar-actions button {
		cursor: pointer;
		transition:
			background-color 0.15s ease,
			color 0.15s ease,
			border-color 0.15s ease,
			box-shadow 0.15s ease,
			transform 0.15s var(--ease-out-soft);
	}

	.run-progress {
		position: relative;
		height: 3px;
		margin-top: 0.55rem;
		overflow: hidden;
		border-radius: 999px;
		background: #e2e8f0;
	}
	.run-progress span {
		position: absolute;
		top: 0;
		bottom: 0;
		width: 38%;
		border-radius: inherit;
		background: linear-gradient(90deg, transparent, #0f766e, #14b8a6, transparent);
		animation: run-sweep 1.25s ease-in-out infinite;
	}
	@keyframes run-sweep {
		from {
			left: -40%;
		}
		to {
			left: 100%;
		}
	}

	.toolbar-actions button:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	.statement-picker {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.statement-picker select {
		max-width: 16rem;
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: var(--bg-surface);
		color: var(--text-primary);
		font-family: var(--mono);
		font-size: 11px;
		font-weight: 400;
		letter-spacing: 0;
		text-transform: none;
		padding: 0.15rem 0.3rem;
	}

	.statement-hint {
		margin: 0.4rem 0 0;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	.btn-compute {
		border-radius: 4px;
		background-color: #0f766e;
		color: #ffffff;
		border: 1px solid #0b5d57;
		font-size: 12.5px;
		font-weight: 700;
		letter-spacing: 0.01em;
		padding: 0.5rem 0.9rem;
		box-shadow:
			inset 0 1px 0 rgba(255, 255, 255, 0.18),
			0 3px 0 #0b5d57;
	}

	.btn-compute:hover:not(:disabled) {
		background-color: #115e59;
	}

	.btn-compute:active:not(:disabled) {
		transform: translateY(2px);
		box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.18);
	}

	.btn-compute:focus-visible {
		outline: 2px solid #0d9488;
		outline-offset: 2px;
	}

	.btn-agentic {
		border-radius: 4px;
		background-color: #0f172a;
		color: #f8fafc;
		border: 1px solid #334155;
		font-size: 12.5px;
		font-weight: 700;
		letter-spacing: 0.01em;
		padding: 0.5rem 0.9rem;
		box-shadow:
			inset 0 1px 0 rgba(255, 255, 255, 0.06),
			0 3px 0 #020617;
	}

	.btn-agentic:hover:not(:disabled) {
		background-color: #1e293b;
		border-color: #0d9488;
	}

	.btn-agentic:active:not(:disabled) {
		transform: translateY(2px);
		box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.06);
	}

	.tag.key-guard {
		border-color: #10B981;
		background: #ECFDF5;
		color: #0F766E;
	}
	.key-line {
		margin: 0.35rem 0 0;
		color: #475569;
		font-size: 12px;
		line-height: 1.45;
	}
	.btn-stop {
		background-color: #dc2626;
		color: #ffffff;
		border: 1px solid #b91c1c;
		border-radius: 4px;
		font-size: 12.5px;
		font-weight: 600;
		padding: 0.32rem 0.6rem;
		box-shadow:
			inset 0 1px 0 rgba(255, 255, 255, 0.18),
			0 2px 0 #7f1d1d;
	}

	.btn-stop:hover:not(:disabled) {
		background-color: #b91c1c;
		border-color: #b91c1c;
	}

	.btn-soft,
	.btn-peer {
		background-color: #ffffff;
		color: #1e293b;
		border: 1px solid #cbd5e1;
		border-radius: 4px;
		font-size: 12.5px;
		font-weight: 600;
		padding: 0.32rem 0.6rem;
		box-shadow:
			inset 0 1px 0 #fff,
			0 2px 0 #e2e8f0;
	}

	.btn-soft:hover:not(:disabled),
	.btn-peer:hover:not(:disabled) {
		background-color: #ffffff;
		border-color: #0f766e;
		color: #0f766e;
	}

	.batch-error {
		color: var(--danger);
		font-family: var(--mono);
		white-space: pre-wrap;
	}

	.shortcut-hint {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}
	.run-hint {
		margin: 0.45rem 0 0;
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.45;
	}
	.run-hint strong {
		color: var(--text-primary);
		font-weight: 600;
	}
	.peer-hint {
		margin: 0.3rem 0 0;
		color: var(--warn);
		font-family: var(--mono);
		font-size: 11.5px;
	}

	.peer-input-row {
		display: grid;
		gap: 0.25rem;
		margin-top: 0.6rem;
	}

	.peer-input-row label {
		font-size: 11px;
		color: var(--text-muted);
	}

	.peer-input-row input {
		width: 100%;
		font-family: var(--mono);
		font-size: 11.5px;
		padding: 0.4rem 0.55rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		color: var(--text-primary);
	}

	@media (max-width: 768px) {
		.toolbar-actions button {
			min-height: 44px;
		}

		.chip-load,
		.chip-del,
		.chip-add {
			min-height: 44px;
		}
	}






	.fallback-banner {
		margin-top: 0.75rem;
		border: 1px solid #CBD5E1;
		border-left: 3px solid #475569;
		border-radius: 6px;
		background: #F8FAFC;
		padding: 0.7rem 0.8rem;
	}
	.fallback-title { margin: 0; color: #334155; font-size: 13px; font-weight: 650; }
	.llm-error { border-color: #F59E0B; border-left-color: #B45309; background: #FFFBEB; }
	.llm-error .fallback-title { color: #92400E; }
	.llm-error .fallback-detail { color: #78350F; }
	.fallback-detail { margin: 0.25rem 0 0; color: #475569; font-size: 12px; line-height: 1.45; }
	.fallback-actions { display: flex; gap: 0.5rem; flex-wrap: wrap; margin-top: 0.6rem; }

	.error {
		margin-top: 0.75rem;
		border: 1px solid rgba(220, 38, 38, 0.45);
		border-left: 3px solid var(--danger);
		border-radius: 6px;
		background: rgba(220, 38, 38, 0.05);
		padding: 0.7rem 0.8rem;
	}

	.error[data-kind='cancelled'] {
		border-color: var(--border-crisp);
		border-left-color: var(--border-strong);
		background: var(--bg-subtle);
	}

	.error-title {
		margin: 0;
		color: var(--danger);
		font-size: 13px;
		font-weight: 650;
	}

	.error[data-kind='cancelled'] .error-title {
		color: var(--text-muted);
	}

	.error-detail {
		margin: 0.25rem 0 0;
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	.error-hint {
		margin: 0.35rem 0 0;
		color: var(--text-muted);
		font-size: 12px;
	}

	.error-actions {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		margin-top: 0.6rem;
	}

	.peer {
		display: grid;
		gap: 0.4rem;
		margin-top: 0.8rem;
		padding-top: 0.8rem;
		border-top: 1px solid var(--border-crisp);
	}

	.peer-head {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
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

	.tag.ok {
		border-color: rgba(21, 128, 61, 0.45);
		background: rgba(21, 128, 61, 0.07);
		color: var(--ok);
	}

	.tag.bad {
		border-color: rgba(220, 38, 38, 0.45);
		background: rgba(220, 38, 38, 0.06);
		color: var(--danger);
	}

	.tag.warn {
		border-color: rgba(180, 83, 9, 0.45);
		background: rgba(180, 83, 9, 0.07);
		color: var(--warn);
	}

	.source {
		color: var(--text-muted);
		font-size: 11px;
	}

	.detail {
		margin: 0;
		font-size: 12px;
	}

	.peer pre {
		margin: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
	}

	.note {
		margin: 0.6rem 0 0;
		color: var(--text-muted);
		font-size: 11px;
	}
	.figure {
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
		color: var(--text-primary);
	}
</style>
