<script lang="ts">
	// The ranked index candidates: what each one would cost and what it buys.
	// Applying one asks the session to recompute; the confirmation line shows
	// the recomputed plan's costs, never a projected number invented here.
	import type { ApplyIndexResult } from '#lib/agents/session.svelte';
	import type { CatalogIndex } from '#lib/types/catalog';
	import type { PlanCandidate } from '#lib/types/plan';

	let {
		candidates,
		onApplyIndex,
		baselineCost = 0,
		appliedIndexes = []
	}: {
		candidates: PlanCandidate[];
		onApplyIndex?: (index: CatalogIndex) => ApplyIndexResult | null | Promise<ApplyIndexResult | null>;
		baselineCost?: number;
		appliedIndexes?: string[];
	} = $props();

	const fmtSize = (kb: number) => (kb >= 1024 ? `${(kb / 1024).toFixed(1)} MB` : `${kb.toFixed(1)} KB`);
	const fmtCost = (cost: number) => cost.toFixed(0);

	let applying = $state('');
	let feedback = $state<ApplyIndexResult | null>(null);

	function isApplied(name: string): boolean {
		return appliedIndexes.includes(name);
	}

	async function apply(candidate: PlanCandidate): Promise<void> {
		if (candidate.costReductionPct <= 0 || applying !== '' || isApplied(candidate.index.name)) return;
		applying = candidate.index.name;
		feedback = null;
		try {
			const result = await onApplyIndex?.(candidate.index);
			if (result) feedback = result;
		} finally {
			applying = '';
		}
	}
</script>

<h3>Ranked index candidates</h3>
{#if candidates.length === 0}
	<p class="empty">
		No further index improves this plan · baseline cost {fmtCost(baselineCost)}
	</p>
{:else}
	<div class="table-scroll">
		<table class="candidates">
			<thead>
				<tr>
					<th>DDL</th>
					<th class="num font-mono tabular-nums">Cost reduction</th>
					<th class="num font-mono tabular-nums">Index size</th>
					<th class="num font-mono tabular-nums">Write penalty</th>
					<th>Action</th>
				</tr>
			</thead>
			<tbody>
				{#each candidates as c}
					<tr>
						<td class="ddl-cell" data-label="DDL">
							{#if c.kind}<span class="kind">{c.kind}</span>{/if}<code>{c.ddl}</code>
							{#if c.note}<span class="note">{c.note}</span>{/if}
						</td>
						<td class="num font-mono tabular-nums" data-label="Cost reduction">{c.costReductionPct.toFixed(1)}%</td>
						<td class="num font-mono tabular-nums" data-label="Index size">{fmtSize(c.estimatedSizeKb)}</td>
						<td class="num font-mono tabular-nums" data-label="Write penalty">+{c.writeOverheadPct.toFixed(1)}%</td>
						<td data-label="Action">
							{#if isApplied(c.index.name)}
								<span class="badge">Applied</span>
							{:else}
								{#if c.costReductionPct <= 0 && c.writeOverheadPct > 15}
									<span class="badge rejected">Rejected: write amplification</span>
								{/if}
								<button
									class="apply-btn"
									class:no-gain={c.costReductionPct <= 0}
									onclick={() => void apply(c)}
									disabled={c.costReductionPct <= 0 || applying !== ''}
								>
									{c.costReductionPct <= 0 ? 'no gain on this query' : 'Apply to Catalog'}
								</button>
							{/if}
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}
{#if feedback}
	<p class="feedback" role="status">
		added {feedback.name} to catalog · cost {fmtCost(feedback.before)} → {fmtCost(feedback.after)}
	</p>
{/if}

<style>
	.table-scroll {
		overflow-x: auto;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 12.5px;
	}
	th,
	td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.35rem 0.4rem;
		text-align: left;
	}
	th {
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	.num {
		text-align: right;
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
	}
	h3 {
		margin: 0.9rem 0 0.3rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	.candidates code {
		font-size: 11px;
		white-space: pre-wrap;
		word-break: break-word;
	}
	.ddl-cell {
		max-width: 320px;
	}
	.kind {
		display: inline-block;
		margin-right: 0.35rem;
		border: 1px solid var(--border-crisp);
		border-radius: 4px;
		background: var(--bg-subtle);
		padding: 0 0.25rem;
		color: var(--text-muted);
		font-size: 9.5px;
		font-weight: 700;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		vertical-align: 1px;
	}
	.note {
		display: block;
		margin-top: 0.2rem;
		color: var(--text-muted);
		font-size: 11px;
		line-height: 1.4;
	}
	.apply-btn {
		border: 1px solid #0d9488;
		border-radius: 6px;
		background: #ecfdf5;
		color: #0f766e;
		padding: 0.25rem 0.5rem;
		font-size: 11px;
		font-weight: 600;
		cursor: pointer;
		white-space: nowrap;
	}
	.apply-btn:hover:not(:disabled) {
		background: #ccfbf1;
	}
	.apply-btn:disabled {
		cursor: not-allowed;
		opacity: 0.65;
	}
	.apply-btn.no-gain {
		border-color: var(--border-crisp);
		background: var(--bg-subtle);
		color: var(--text-muted);
	}
	.badge {
		display: inline-block;
		border: 1px solid #0d9488;
		border-radius: 999px;
		background: #ecfdf5;
		padding: 0.1rem 0.45rem;
		color: #0f766e;
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}
	.badge.rejected {
		margin-bottom: 0.25rem;
		border-color: #be123c;
		background: #fff1f2;
		color: #be123c;
	}
	.empty {
		margin: 0.3rem 0 0;
		color: var(--text-muted);
		font-size: 12.5px;
	}
	.feedback {
		margin: 0.4rem 0 0;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 12px;
	}

	/* Phones: one card per candidate, so the DDL gets the full card width. */
	@media (max-width: 700px) {
		.table-scroll {
			overflow-x: visible;
		}
		.candidates,
		.candidates tbody {
			display: block;
		}
		.candidates thead {
			display: none;
		}
		.candidates tr {
			display: grid;
			grid-template-columns: repeat(3, minmax(0, 1fr));
			gap: 0.5rem 0.6rem;
			margin-bottom: 0.6rem;
			border: 1px solid var(--border-crisp);
			border-radius: 6px;
			background: var(--bg-subtle);
			padding: 0.6rem;
		}
		.candidates td {
			display: block;
			min-width: 0;
			border: 0;
			padding: 0;
			line-height: 1.45;
		}
		.candidates td::before {
			content: attr(data-label);
			display: block;
			margin-bottom: 0.15rem;
			color: var(--text-muted);
			font-size: 9.5px;
			font-weight: 700;
			letter-spacing: 0.07em;
			text-transform: uppercase;
		}
		.candidates td.num {
			text-align: left;
		}
		.candidates td.ddl-cell {
			grid-column: 1 / -1;
			max-width: none;
		}
		.candidates td.ddl-cell code {
			font-size: 11.5px;
			line-height: 1.45;
			white-space: pre-wrap;
			overflow-wrap: anywhere;
			word-break: normal;
		}
		.candidates td[data-label='Action'] {
			grid-column: 1 / -1;
			white-space: normal;
		}
		.candidates td[data-label='Action'] .apply-btn {
			width: 100%;
			white-space: normal;
		}
	}
</style>
