<script lang="ts">
	// The cost story: access path change, total cost bars, and the before/after
	// table. The shrink is the message, so the bars are relative to the more
	// expensive plan.
	import type { PlanResult } from '#lib/types/plan';

	let { plan, summary }: { plan: PlanResult; summary: string } = $props();

	const rows = (value: number) => {
		if (value >= 1000) return value.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (value >= 1) return value.toFixed(2);
		return value === 0 ? '0' : value.toPrecision(2);
	};

	const width = (value: number, max: number) => (max <= 0 ? 0 : Math.max(2, (value / max) * 100));
</script>

<div class="head">
	<div class="paths">
		<span class="tag">{plan.before.root.op}</span>
		<span class="arrow" aria-hidden="true">→</span>
		<span class="tag ok">{plan.after.root.op}</span>
	</div>
	<span class="delta" class:down={plan.deltaPercent > 0}>{plan.deltaPercent.toFixed(1)}% cheaper</span>
</div>

<p class="summary">{summary}</p>

<div class="bars">
	<div class="bar-row">
		<span class="bar-label">before</span>
		<div class="track">
			<div class="fill before" style="width: {width(plan.before.total, plan.before.total)}%"></div>
		</div>
		<span class="bar-value">{rows(plan.before.total)}</span>
	</div>
	<div class="bar-row">
		<span class="bar-label">after</span>
		<div class="track">
			<div class="fill after" style="width: {width(plan.after.total, plan.before.total)}%"></div>
		</div>
		<span class="bar-value">{rows(plan.after.total)}</span>
	</div>
</div>

<div class="table-scroll">
	<table>
		<thead>
			<tr>
				<th>Plan</th>
				<th>Access path</th>
				<th class="num font-mono tabular-nums">Rows</th>
				<th class="num font-mono tabular-nums">Pages</th>
				<th class="num font-mono tabular-nums">Cost</th>
			</tr>
		</thead>
		<tbody>
			<tr>
				<td>before</td>
				<td class="path">
					{plan.before.root.op} · {plan.before.root.relation}
					{#if plan.before.root.index}<span class="muted"> on {plan.before.root.index}</span>{/if}
				</td>
				<td class="num font-mono tabular-nums">{rows(plan.before.root.rows)}</td>
				<td class="num font-mono tabular-nums">{rows(plan.before.root.pages)}</td>
				<td class="num font-mono tabular-nums">{rows(plan.before.total)}</td>
			</tr>
			<tr>
				<td>after</td>
				<td class="path">
					{plan.after.root.op} · {plan.after.root.relation}
					{#if plan.after.root.index}<span class="muted"> on {plan.after.root.index}</span>{/if}
				</td>
				<td class="num font-mono tabular-nums">{rows(plan.after.root.rows)}</td>
				<td class="num font-mono tabular-nums">{rows(plan.after.root.pages)}</td>
				<td class="num font-mono tabular-nums">{rows(plan.after.total)}</td>
			</tr>
		</tbody>
	</table>
</div>

<style>
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	.paths {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.arrow {
		color: var(--border-strong);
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
	.delta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 12px;
		font-variant-numeric: tabular-nums;
	}
	.delta.down {
		color: var(--ok);
		font-weight: 600;
	}
	.summary {
		margin: 0.6rem 0 0.75rem;
	}
	.bars {
		display: grid;
		gap: 0.35rem;
		margin-bottom: 0.9rem;
	}
	.bar-row {
		display: grid;
		grid-template-columns: 3.5rem minmax(0, 1fr) 6.5rem;
		align-items: center;
		gap: 0.5rem;
	}
	.bar-label,
	.bar-value {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		font-variant-numeric: tabular-nums;
	}
	.bar-value {
		color: var(--text-primary);
		text-align: right;
	}
	.track {
		height: 8px;
		border-radius: 2px;
		background: var(--bg-subtle);
		overflow: hidden;
	}
	.fill {
		height: 100%;
		transform-origin: left center;
		transition: width 280ms cubic-bezier(0.16, 1, 0.3, 1);
		animation: grow 620ms var(--ease-out-soft) both;
	}
	.fill.before {
		background: linear-gradient(90deg, #94a3b8, #cbd5e1);
	}
	.fill.after {
		background: linear-gradient(90deg, var(--accent), #14b8a6);
		box-shadow: 0 0 0 1px rgba(15, 118, 110, 0.08), 0 0 12px rgba(15, 118, 110, 0.18);
	}
	@keyframes grow {
		from {
			transform: scaleX(0);
		}
		to {
			transform: scaleX(1);
		}
	}
	.muted {
		color: var(--text-muted);
	}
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
	.path {
		font-family: var(--mono);
	}
	@media (prefers-reduced-motion: reduce) {
		.fill {
			animation: none;
			transition: none;
		}
	}
</style>
