<script lang="ts">
	// Plain-language migration safety workspace. The Go Wasm classifier owns the
	// verdict; this panel only formats it for readers who are not DBAs.
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import Panel from './Panel.svelte';

	let { session }: { session: PlaygroundSession } = $props();

	const riskLabel = $derived(
		session.migrationResult?.risk === 'destructive'
			? 'DESTRUCTIVE'
			: session.migrationResult?.risk === 'caution'
				? 'REVIEW'
				: 'READ-ONLY'
	);
</script>

<main class="grid items-start gap-4 lg:grid-cols-12">
	<div class="grid min-w-0 gap-4 lg:col-span-7">
		<Panel as="article" title="Migration safety audit" tag="deterministic · never executes SQL">
			<p class="lede">
				Paste a migration or schema script to see whether it is read-only, changes schema/data, or
				contains destructive statements. No database connection is needed and nothing is run.
			</p>
			<label class="field-label" for="migration-sql">Migration SQL</label>
			<textarea
				id="migration-sql"
				class="sql-input"
				rows="12"
				spellcheck="false"
				placeholder="ALTER TABLE orders ADD COLUMN archived_at timestamptz;
DROP TABLE old_orders;"
				value={session.migrationSql}
				oninput={(event) => (session.migrationSql = event.currentTarget.value)}
				disabled={session.migrationBusy}
			></textarea>
			<div class="actions">
				<button
					type="button"
					class="primary"
					onclick={() => void session.auditMigration()}
					disabled={session.migrationBusy}
				>
					{session.migrationBusy ? 'Auditing…' : 'Audit migration'}
				</button>
				<button
					type="button"
					class="ghost"
					onclick={() => {
						session.migrationSql = '';
						session.migrationResult = null;
						session.migrationError = '';
					}}
					disabled={session.migrationBusy}
				>
					Clear
				</button>
			</div>
			{#if session.migrationError}
				<p class="error" role="alert">{session.migrationError}</p>
			{/if}
		</Panel>
	</div>

	<div class="grid min-w-0 gap-4 lg:col-span-5">
		<Panel title="What this means" tag="plain-language summary">
			{#if session.migrationResult}
				<div class={`risk risk-${session.migrationResult.risk}`}>{riskLabel}</div>
				<p class="headline">{session.migrationResult.headline}</p>
				<ul class="summary">
					{#each session.migrationResult.summary as line (line)}
						<li>{line}</li>
					{/each}
				</ul>
				<div class="counts">
					<span><b>{session.migrationResult.counts.read}</b> read</span>
					<span><b>{session.migrationResult.counts.write}</b> write</span>
					<span><b>{session.migrationResult.counts.destructive}</b> destructive</span>
				</div>
				<ol class="findings">
					{#each session.migrationResult.findings as finding (`${finding.index}-${finding.kind}`)}
						<li class={`finding ${finding.classification}`}>
							<span class="finding-kind">#{finding.index + 1} · {finding.kind}</span>
							<span>{finding.label}</span>
							{#if finding.risk}<small>{finding.risk}</small>{/if}
						</li>
					{/each}
				</ol>
			{:else}
				<p class="muted">
					No audit yet. The result appears here in plain language: risk level, statement counts,
					and what to review before applying the migration.
				</p>
			{/if}
		</Panel>
	</div>
</main>

<style>
	.lede {
		margin: 0 0 0.75rem;
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.45;
	}
	.field-label {
		display: block;
		margin-bottom: 0.3rem;
		font-size: 11px;
		font-weight: 600;
	}
	.sql-input {
		width: 100%;
		min-height: 220px;
		resize: vertical;
		font-family: var(--mono);
		font-size: 12px;
		line-height: 1.5;
	}
	.actions {
		display: flex;
		gap: 0.5rem;
		margin-top: 0.6rem;
	}
	.error {
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}
	.muted {
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.5;
	}
	.risk {
		display: inline-block;
		margin-bottom: 0.55rem;
		padding: 0.18rem 0.45rem;
		border: 1px solid currentColor;
		font-family: var(--mono);
		font-size: 10px;
		letter-spacing: 0.05em;
	}
	.risk-safe {
		color: #0f766e;
	}
	.risk-caution {
		color: #b45309;
	}
	.risk-destructive {
		color: #b91c1c;
	}
	.headline {
		margin: 0 0 0.5rem;
		font-size: 13px;
		font-weight: 600;
		line-height: 1.4;
	}
	.summary {
		margin: 0 0 0.65rem;
		padding-left: 1rem;
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.45;
	}
	.counts {
		display: flex;
		gap: 0.75rem;
		margin-bottom: 0.65rem;
		font-size: 11px;
	}
	.findings {
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.finding {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		padding: 0.45rem 0.55rem;
		border-left: 2px solid var(--border-crisp);
		font-size: 11.5px;
		line-height: 1.35;
	}
	.finding.destructive {
		border-left-color: #b91c1c;
	}
	.finding.write {
		border-left-color: #b45309;
	}
	.finding.read {
		border-left-color: #0f766e;
	}
	.finding-kind {
		font-family: var(--mono);
		font-size: 10px;
		color: var(--text-muted);
	}
</style>
