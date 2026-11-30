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

<div class="scroll-x">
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
					<td class="muted small">{row.definition.phase}</td>
					<td class="mono">{row.definition.name}</td>
					<td class="muted small">{row.definition.emitted_by}</td>
					<td class="muted small">{row.definition.unit}</td>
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
