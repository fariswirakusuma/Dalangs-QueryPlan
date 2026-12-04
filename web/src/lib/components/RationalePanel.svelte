<script lang="ts">
	// Architectural rationale: why this plan, which index order, what it costs on
	// writes, and which candidates the Wasm engine accepted or rejected.
	import type { RunResult } from '#lib/agents/orchestrator';
	import Panel from './Panel.svelte';

	let { result, onAskPeer }: { result: RunResult; onAskPeer: () => void } = $props();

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

	const tradeoffs = $derived(uniq(result.summary.tradeoffs).filter((t) => t !== result.projection.write_overhead_tradeoff));
	const verifySteps = $derived(uniq(result.summary.verification_steps));
	// A model-supplied DDL string can end in `;;`; one terminator is enough.
	const tidyDdl = (value: unknown): string =>
		typeof value === 'string' ? value.replace(/;;+/g, ';') : '';
	const modeLabel = $derived(
		result.mode === 'deterministic' ? 'Deterministic' : result.mode === 'mixed' ? 'Mixed' : 'AGENTIC NETWORK · LLM'
	);
</script>

<Panel
	title="Architectural Rationale & Trade-Offs"
	info="The orchestrator's synthesis of accepted and rejected index candidates, with the verification steps it recommends."
>
	<div class="rationale">
		<div class="mode" class:llm={result.mode !== 'deterministic'}>{modeLabel}</div>
		<h3>Executive diagnosis</h3>
		<p>{result.summary.executive_diagnosis}</p>

		<h3>Index column-order reasoning</h3>
		{#if result.projection.recommended_indexes.length > 0}
			<ul>
				{#each result.projection.recommended_indexes as idx}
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
		<p>{result.projection.write_overhead_tradeoff}</p>
		{#if tradeoffs.length > 0}
			<ul>
				{#each tradeoffs as t}
					<li>{t}</li>
				{/each}
			</ul>
		{/if}

		{#if result.projection.query_rewrite_suggestion}
			<h3>Query rewrite suggestion</h3>
			<p>{result.projection.query_rewrite_suggestion}</p>
		{/if}

		{#if result.summary.accepted_candidates?.length || result.summary.rejected_candidates?.length}
			<h3>Candidate verification (Wasm-scored)</h3>
			<ul>
				{#each result.summary.accepted_candidates ?? [] as c}
					<li><strong>Accepted</strong> — {String((c.index as { name?: string } | undefined)?.name ?? (c.ddl ? tidyDdl(c.ddl) : 'candidate'))}: {String(c.reason ?? '')}</li>
				{/each}
				{#each result.summary.rejected_candidates ?? [] as c}
					<li><strong>Rejected</strong> — {String((c.index as { name?: string } | undefined)?.name ?? (c.ddl ? tidyDdl(c.ddl) : 'candidate'))}: {String(c.reason ?? '')}</li>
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

		{#if result.summary.dba_audit_required}
			<div class="dba-audit" role="note">
				<p><strong>DBA audit recommended:</strong> {result.summary.dba_audit_reason}</p>
				<button class="secondary dba-btn" onclick={onAskPeer}>Ask DBA Policy Peer</button>
			</div>
		{/if}
	</div>
</Panel>

<style>
	.mode {
		display: inline-block;
		margin-bottom: 0.5rem;
		border: 1px solid #6ee7b7;
		border-radius: 999px;
		background: #ecfdf5;
		padding: 0.1rem 0.5rem;
		color: #047857;
		font-family: var(--mono);
		font-size: 11px;
	}
	.mode.llm {
		border-color: #c7d2fe;
		background: #eef2ff;
		color: #4338ca;
	}
	h3 {
		margin: 0.8rem 0 0.25rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	h3:first-of-type {
		margin-top: 0;
	}
	p {
		margin: 0;
		font-size: 12px;
		line-height: 1.5;
	}
	ul {
		margin: 0.3rem 0 0;
		padding-left: 1.1rem;
		font-size: 12px;
		display: grid;
		gap: 0.2rem;
	}
	li {
		overflow-wrap: anywhere;
	}
	.mono {
		font-family: var(--mono);
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		font-size: 12px;
	}
	.dba-audit {
		margin-top: 0.85rem;
		padding: 0.65rem 0.75rem;
		border: 1px solid #f59e0b;
		border-radius: 6px;
		background: #fffbeb;
	}
	.dba-audit p {
		margin: 0 0 0.5rem;
		font-size: 12.5px;
	}
	.dba-btn {
		font-size: 12px;
		padding: 0.35rem 0.6rem;
	}
</style>
