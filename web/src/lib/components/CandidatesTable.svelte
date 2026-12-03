<script lang="ts">
	// The ranked index candidates: what each one would cost and what it buys.
	import type { CatalogIndex } from '#lib/types/catalog';
	import type { PlanCandidate } from '#lib/types/plan';

	let {
		candidates,
		onApplyIndex
	}: {
		candidates: PlanCandidate[];
		onApplyIndex?: (index: CatalogIndex) => void;
	} = $props();

	const fmtSize = (kb: number) => (kb >= 1024 ? `${(kb / 1024).toFixed(1)} MB` : `${kb.toFixed(1)} KB`);
</script>

{#if candidates.length}
	<h3>Ranked index candidates</h3>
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
						<td class="ddl-cell"><code>{c.ddl}</code></td>
						<td class="num font-mono tabular-nums">{c.costReductionPct.toFixed(1)}%</td>
						<td class="num font-mono tabular-nums">{fmtSize(c.estimatedSizeKb)}</td>
						<td class="num font-mono tabular-nums">+{c.writeOverheadPct.toFixed(1)}%</td>
						<td><button class="apply-btn" onclick={() => onApplyIndex?.(c.index)}>Apply to Catalog</button></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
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
	.apply-btn {
		border: 1px solid #10B981;
		border-radius: 6px;
		background: rgba(16, 185, 129, 0.14);
		color: #34D399;
		padding: 0.25rem 0.5rem;
		font-size: 11px;
		font-weight: 600;
		cursor: pointer;
		white-space: nowrap;
	}
	.apply-btn:hover {
		background: rgba(16, 185, 129, 0.24);
	}
</style>
