<script lang="ts">
	import type { RunResult } from '#lib/agent/runtime';

	let { result }: { result: RunResult | null } = $props();

	const rows = (value: number) => {
		if (value >= 1000) return value.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (value >= 1) return value.toFixed(2);
		return value === 0 ? '0' : value.toPrecision(2);
	};
</script>

{#if !result}
	<p class="muted">Run a query to see the estimated plan, the projected plan, and where the cost sits.</p>
{:else}
	<div class="head">
		<div class="paths">
			<span class="tag">{result.plan.before.root.op}</span>
			<span class="muted">→</span>
			<span class="tag ok">{result.plan.after.root.op}</span>
		</div>
		<span class="tag" class:ok={result.plan.deltaPercent > 0} class:warn={result.plan.deltaPercent <= 0}>
			{result.plan.deltaPercent.toFixed(1)}% cheaper
		</span>
	</div>

	<p class="summary">{result.summary.plan_summary}</p>

	<div class="table-scroll">
		<table>
			<thead>
				<tr>
					<th>Plan</th>
					<th>Access path</th>
					<th class="num">Rows</th>
					<th class="num">Pages</th>
					<th class="num">Cost</th>
				</tr>
			</thead>
			<tbody>
				<tr>
					<td>before</td>
					<td class="path">
						{result.plan.before.root.op} · {result.plan.before.root.relation}
						{#if result.plan.before.root.index}<span class="muted"> on {result.plan.before.root.index}</span>{/if}
					</td>
					<td class="num">{rows(result.plan.before.root.rows)}</td>
					<td class="num">{rows(result.plan.before.root.pages)}</td>
					<td class="num">{rows(result.plan.before.total)}</td>
				</tr>
				<tr>
					<td>after</td>
					<td class="path">
						{result.plan.after.root.op} · {result.plan.after.root.relation}
						{#if result.plan.after.root.index}<span class="muted"> on {result.plan.after.root.index}</span>{/if}
					</td>
					<td class="num">{rows(result.plan.after.root.rows)}</td>
					<td class="num">{rows(result.plan.after.root.pages)}</td>
					<td class="num">{rows(result.plan.after.total)}</td>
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

	.tag {
		display: inline-flex;
		align-items: center;
		border: 1px solid var(--line-strong);
		border-radius: 999px;
		padding: 0.15rem 0.45rem;
		color: var(--muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.tag.ok {
		border-color: rgba(200, 245, 106, 0.45);
		background: var(--accent-dim);
		color: var(--accent);
	}

	.tag.warn {
		border-color: rgba(255, 180, 84, 0.45);
		color: var(--warn);
	}

	.summary {
		margin: 0.6rem 0;
	}

	.detail {
		margin: 0.3rem 0 0;
		font-size: 12px;
	}

	.muted {
		color: var(--muted);
	}

	.table-scroll {
		overflow-x: auto;
	}

	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 13px;
	}

	th,
	td {
		border-bottom: 1px solid var(--line);
		padding: 0.35rem 0.4rem;
		text-align: left;
	}

	th {
		color: var(--muted);
		font-size: 11px;
		font-weight: 600;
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

	h3 {
		margin: 0.9rem 0 0.3rem;
		color: var(--muted);
		font-size: 12px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	pre {
		margin: 0;
		border: 1px solid var(--line);
		border-radius: 6px;
		background: var(--bg);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
	}

	ul {
		margin: 0.3rem 0 0;
		padding-left: 1.1rem;
		font-size: 12px;
	}
</style>
