<script lang="ts">
	import type { MetricDefinition, MetricValue } from '#lib/contracts/telemetry';

	let {
		rows,
		unknown = []
	}: {
		rows: { definition: MetricDefinition; value: MetricValue | undefined }[];
		unknown?: string[];
	} = $props();

	function show(value: MetricValue | undefined): string {
		if (value === undefined) return '—';
		if (typeof value === 'number') {
			return Number.isInteger(value) ? value.toLocaleString('en-US') : value.toFixed(2);
		}
		return value;
	}
</script>

<div class="table-scroll">
	<table>
		<thead>
			<tr>
				<th>Phase</th>
				<th>Metric</th>
				<th>Emitter</th>
				<th>Unit</th>
				<th class="num">Value</th>
			</tr>
		</thead>
		<tbody>
			{#each rows as row (row.definition.name)}
				<tr>
					<td class="dim">{row.definition.phase}</td>
					<td class="metric">{row.definition.name}</td>
					<td class="dim">{row.definition.emitted_by}</td>
					<td class="dim">{row.definition.unit}</td>
					<td class="num">{show(row.value)}</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

{#if unknown.length > 0}
	<p class="error" role="alert">
		Metrics emitted without a declaration in telemetry.json: {unknown.join(', ')}
	</p>
{/if}

<style>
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

	.metric {
		font-family: var(--mono);
	}

	.dim {
		color: var(--muted);
		font-size: 12px;
	}

	.error {
		color: var(--bad);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}
</style>
