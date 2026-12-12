<script lang="ts">
	// The cost story: access path change, total cost bars, and the before/after
	// table. The shrink is the message, so the bars are relative to the more
	// expensive plan.
	import type { PlanResult, PlanSummary } from '#lib/types/plan';
	import { REWRITE_BOTTLENECKS, bottleneckLabel, bottleneckTone } from '#lib/format';

	let {
		plan,
		summary,
		bottleneck = '',
		summaryBytes = null,
		planSummaries = []
	}: {
		plan: PlanResult;
		summary: string;
		/** The dominant bottleneck the runtime detected for this plan. */
		bottleneck?: string;
		/** plan_summary_bytes reported by the module, never recomputed here. */
		summaryBytes?: number | null;
		/** The PlanSummary payload the module returned for this run. */
		planSummaries?: PlanSummary[];
	} = $props();

	const rows = (value: number) => {
		if (value >= 1000) return value.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (value >= 1) return value.toFixed(2);
		return value === 0 ? '0' : value.toPrecision(2);
	};

	const width = (value: number, max: number) => (max <= 0 ? 0 : Math.max(2, (value / max) * 100));
	// A rewrite that removes one index probe is a real, tiny win; do not round it
	// to a misleading 0.0%.
	const deltaText = (value: number) =>
		value > 0 && value < 0.01 ? `${value.toPrecision(2)}%` : `${value.toFixed(1)}%`;
	// A rejected candidate changes nothing; showing identical before/after
	// columns and a "0.0% cheaper" badge reads like a failed run.
	const changed = $derived(plan.deltaPercent > 0.005);
	// A rewrite finding can shave only a fraction of a percent while still
	// needing action, so keep its baseline/projected strip visible. A
	// non-sargable filter or a DuckDB zone-map lookup has no costed candidate
	// yet still needs the DBA to act; it must never read "No change proposed".
	const actionable = $derived(
		plan.deltaPercent > 0 ||
			REWRITE_BOTTLENECKS.has(bottleneck) ||
			bottleneck === 'non_sargable_predicate' ||
			bottleneck === 'missing_index'
	);
	const rewriteRecommended = $derived(
		REWRITE_BOTTLENECKS.has(bottleneck) || bottleneck === 'non_sargable_predicate'
	);
	const bottleneckText = $derived(bottleneckLabel(bottleneck));
	const bottleneckKind = $derived(bottleneckTone(bottleneck));

	// One disclosure holds what the two raw dumps used to show: the module's
	// PlanSummary payload, the detected dialect and the lowered spec.
	const raw = $derived({
		detected_dialect: plan.detected_dialect,
		dialect_confidence: plan.dialect_confidence,
		dialect_cues: plan.dialect_cues,
		features: plan.features,
		bottleneck_kind: plan.bottleneck_kind,
		bottleneck_detail: plan.bottleneck_detail,
		plan_summary: planSummaries,
		plan_spec: plan.spec
	});
</script>

<div class="head">
	{#if changed}
		<div class="paths">
			<span class="tag">{plan.before.root.op}</span>
			<span class="arrow" aria-hidden="true">→</span>
			<span class="tag ok">{plan.after.root.op}</span>
		</div>
		<span class="delta down">{plan.deltaPercent.toFixed(1)}% cheaper</span>
	{:else}
		<span class="tag">{plan.before.root.op}</span>
		<span class="delta" class:warn={actionable}>{actionable ? (rewriteRecommended ? 'Rewrite recommended' : 'Action recommended') : 'No change proposed'}</span>
	{/if}
</div>

<p class="summary">{summary}</p>

<dl class="metrics" aria-label="Plan metrics">
	<div class="metric">
		<dt>{changed || actionable ? 'Baseline Cost' : 'Current Cost'}</dt>
		<dd class="font-mono tabular-nums">{rows(plan.before.total)}</dd>
	</div>
	{#if changed || actionable}
		<div class="metric">
			<dt>Projected Cost</dt>
			<dd class="font-mono tabular-nums">{rows(plan.after.total)}</dd>
		</div>
		<div class="metric">
			<dt>Delta %</dt>
			<dd class="font-mono tabular-nums reduction">{deltaText(plan.deltaPercent)}</dd>
		</div>
	{/if}
	<div class="metric">
		<dt>Bottleneck</dt>
		<dd class="bottleneck {bottleneckKind}">{bottleneckText}</dd>
	</div>
	<div class="metric">
		<dt>Summary Bytes</dt>
		<dd class="font-mono tabular-nums">{summaryBytes === null ? '—' : summaryBytes.toLocaleString('en-US')}</dd>
	</div>
</dl>

<details class="raw">
	<summary>Inspect raw PlanSummary JSON</summary>
	<pre>{JSON.stringify(raw, null, 2)}</pre>
</details>

<div class="bars">
	{#if changed}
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
	{:else}
		<div class="bar-row">
			<span class="bar-label">current</span>
			<div class="track">
				<div class="fill after" style="width: 100%"></div>
			</div>
			<span class="bar-value">{rows(plan.before.total)}</span>
		</div>
	{/if}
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
				<td>{changed ? 'before' : 'current'}</td>
				<td class="path">
					{plan.before.root.op} · {plan.before.root.relation}
					{#if plan.before.root.index}<span class="muted"> on {plan.before.root.index}</span>{/if}
				</td>
				<td class="num font-mono tabular-nums">{rows(plan.before.root.rows)}</td>
				<td class="num font-mono tabular-nums">{rows(plan.before.root.pages)}</td>
				<td class="num font-mono tabular-nums">{rows(plan.before.total)}</td>
			</tr>
			{#if changed}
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
			{/if}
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
	.delta.warn {
		color: #b45309;
		font-weight: 600;
	}
	.summary {
		margin: 0.6rem 0 0.75rem;
	}
	.metrics {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(112px, 1fr));
		gap: 0.4rem;
		margin: 0 0 0.55rem;
		padding: 0;
	}
	.metric {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		border: 1px solid rgba(203, 213, 225, 0.8);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.4rem 0.5rem;
		min-width: 0;
	}
	.metric dt {
		color: var(--text-muted);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.04em;
	}
	.metric dd {
		margin: 0;
		color: var(--text-primary);
		font-size: 13px;
		font-weight: 600;
	}
	.metric dd.reduction {
		color: #047857;
	}
	.metric dd.bottleneck {
		font-family: var(--mono);
		font-size: 10.5px;
		font-weight: 600;
		letter-spacing: 0.02em;
		white-space: nowrap;
		color: #475569;
	}
	.metric dd.bottleneck.bad {
		color: #be123c;
	}
	.metric dd.bottleneck.warn {
		color: #b45309;
	}
	.metric dd.bottleneck.ok {
		color: #0f766e;
	}
	.raw {
		margin: 0 0 0.85rem;
	}
	.raw summary {
		cursor: pointer;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		user-select: none;
	}
	.raw summary:hover {
		color: var(--text-primary);
	}
	.raw pre {
		margin: 0.4rem 0 0;
		max-height: 16rem;
		overflow: auto;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.6rem 0.7rem;
		font-size: 11px;
		line-height: 1.45;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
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
