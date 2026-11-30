<script lang="ts">
	import type { RunResult } from '#lib/agents/runtime';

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
	<div class="stack">
		<div class="row" style="justify-content: space-between">
			<div class="row">
				<span class="tag">{result.plan.before.root.op}</span>
				<span class="muted">→</span>
				<span class="tag ok">{result.plan.after.root.op}</span>
			</div>
			<span class="tag {result.plan.deltaPercent > 0 ? 'ok' : 'warn'}">
				{result.plan.deltaPercent.toFixed(1)}% cheaper
			</span>
		</div>

		<p>{result.summary.plan_summary}</p>

		<div class="scroll-x">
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
						<td class="mono">
							{result.plan.before.root.op} · {result.plan.before.root.relation}
							{#if result.plan.before.root.index}<span class="muted"> on {result.plan.before.root.index}</span>{/if}
						</td>
						<td class="num">{rows(result.plan.before.root.rows)}</td>
						<td class="num">{rows(result.plan.before.root.pages)}</td>
						<td class="num">{rows(result.plan.before.total)}</td>
					</tr>
					<tr>
						<td>after</td>
						<td class="mono">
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

		<div>
			<h3 class="small muted">Lowered plan spec</h3>
			<pre class="code">{JSON.stringify(result.plan.spec, null, 2)}</pre>
		</div>

		<div>
			<h3 class="small muted">Bottleneck · {result.bottleneck.bottleneck}</h3>
			<p class="small">{result.bottleneck.detail}</p>
		</div>

		{#if result.summary.recommendations.length > 0}
			<div>
				<h3 class="small muted">Recommendations</h3>
				<ul class="small" style="margin: 0.3rem 0 0; padding-left: 1.1rem">
					{#each result.summary.recommendations as item}
						<li>{item}</li>
					{/each}
				</ul>
			</div>
		{/if}

		{#if result.summary.export_sql}
			<div>
				<h3 class="small muted">Exported DDL</h3>
				<pre class="code">{result.summary.export_sql.trim()}</pre>
			</div>
		{/if}
	</div>
{/if}
