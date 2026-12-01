<script lang="ts">
	import type { RunResult } from '#lib/agent/runtime';

	let { result }: { result: RunResult | null } = $props();

	const rows = (value: number) => {
		if (value >= 1000) return value.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (value >= 1) return value.toFixed(2);
		return value === 0 ? '0' : value.toPrecision(2);
	};

	// Bars are relative to the more expensive plan so the shrink is the message.
	const width = (value: number, max: number) => (max <= 0 ? 0 : Math.max(2, (value / max) * 100));
</script>

{#if !result}
	<div class="kpi-grid">
		<div class="kpi">
			<span class="kpi-label">Baseline cost</span>
			<span class="kpi-value font-mono tabular-nums">—</span>
		</div>
		<div class="kpi">
			<span class="kpi-label">Projected cost</span>
			<span class="kpi-value font-mono tabular-nums">—</span>
		</div>
		<div class="kpi">
			<span class="kpi-label">Estimated savings</span>
			<span class="kpi-value font-mono tabular-nums">—</span>
		</div>
	</div>
	<p class="muted">Run a query to see the estimated plan, the projected plan, and where the cost sits.</p>
{:else}
	<div class="head">
		<div class="paths">
			<span class="tag">{result.plan.before.root.op}</span>
			<span class="arrow" aria-hidden="true">→</span>
			<span class="tag ok">{result.plan.after.root.op}</span>
		</div>
		<span class="delta" class:down={result.plan.deltaPercent > 0}>
			{result.plan.deltaPercent.toFixed(1)}% cheaper
		</span>
	</div>

	<p class="summary">{result.summary.plan_summary}</p>

	<div class="bars">
		<div class="bar-row">
			<span class="bar-label">before</span>
			<div class="track">
				<div class="fill before" style="width: {width(result.plan.before.total, result.plan.before.total)}%"></div>
			</div>
			<span class="bar-value">{rows(result.plan.before.total)}</span>
		</div>
		<div class="bar-row">
			<span class="bar-label">after</span>
			<div class="track">
				<div class="fill after" style="width: {width(result.plan.after.total, result.plan.before.total)}%"></div>
			</div>
			<span class="bar-value">{rows(result.plan.after.total)}</span>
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
						{result.plan.before.root.op} · {result.plan.before.root.relation}
						{#if result.plan.before.root.index}<span class="muted"> on {result.plan.before.root.index}</span>{/if}
					</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.before.root.rows)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.before.root.pages)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.before.total)}</td>
				</tr>
				<tr>
					<td>after</td>
					<td class="path">
						{result.plan.after.root.op} · {result.plan.after.root.relation}
						{#if result.plan.after.root.index}<span class="muted"> on {result.plan.after.root.index}</span>{/if}
					</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.after.root.rows)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.after.root.pages)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.after.total)}</td>
				</tr>
			</tbody>
		</table>
	</div>

	<h3>Lowered plan spec</h3>
	<pre>{JSON.stringify(result.plan.spec, null, 2)}</pre>

	<h3>Bottleneck · {result.bottleneck.bottleneck}</h3>
	<p class="detail">{result.bottleneck.detail}</p>

	{#if result.summary.recommendations.length > 0}
		<h3>Recommendations</h3>
		<ul>
			{#each result.summary.recommendations as item}
				<li>{item}</li>
			{/each}
		</ul>
	{/if}

	{#if result.summary.export_sql}
		<h3>Exported DDL</h3>
		<pre>{result.summary.export_sql.trim()}</pre>
	{/if}
{/if}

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

	/* Cost comparison: the shrink is the story, so it animates on one easing. */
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
		transition: width 280ms cubic-bezier(0.16, 1, 0.3, 1);
	}

	.fill.before {
		background: var(--border-strong);
	}

	.fill.after {
		background: var(--accent);
	}

	.muted {
		color: var(--text-muted);
	}

	.kpi-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
		gap: 0.5rem;
		margin-bottom: 0.75rem;
	}

	.kpi {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.5rem 0.6rem;
	}

	.kpi-label {
		color: var(--text-muted);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.kpi-value {
		color: var(--text-primary);
		font-size: 18px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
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

	.detail {
		margin: 0.3rem 0 0;
		font-size: 12px;
	}

	h3 {
		margin: 0.9rem 0 0.3rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	pre {
		margin: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
		max-width: 100%;
		box-sizing: border-box;
		white-space: pre-wrap;
		word-break: break-word;
	}

	ul {
		margin: 0.3rem 0 0;
		padding-left: 1.1rem;
		font-size: 12px;
		overflow-wrap: anywhere;
	}

	@media (prefers-reduced-motion: reduce) {
		.fill {
			transition: none;
		}
	}
</style>
