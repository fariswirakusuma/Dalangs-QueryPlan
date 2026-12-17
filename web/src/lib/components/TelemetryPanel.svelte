<script lang="ts">
	import type { MetricDefinition, MetricValue } from '#lib/types/telemetry';
	import { formatDuration } from '#lib/format';

	let {
		rows,
		unknown = []
	}: {
		rows: { definition: MetricDefinition; value: MetricValue | undefined }[];
		unknown?: string[];
	} = $props();

	type Group = 'all' | 'wasm' | 'agent' | 'security';
	let group = $state<Group>('all');

	function show(value: MetricValue | undefined): string {
		// An em dash marks a metric this run did not measure.
		if (value === undefined) return '—';
		if (typeof value === 'number') {
			return Number.isInteger(value) ? value.toLocaleString('en-US') : value.toFixed(2);
		}
		return value;
	}

	const valueOf = (name: string): MetricValue | undefined =>
		rows.find((r) => r.definition.name === name)?.value;

	const measured = (name: string): number | undefined => {
		const v = valueOf(name);
		return typeof v === 'number' && Number.isFinite(v) ? v : undefined;
	};

	const groups: { id: Group; label: string; phases: Set<string> }[] = [
		{ id: 'all', label: 'All', phases: new Set() },
		{ id: 'wasm', label: 'Wasm', phases: new Set(['local_site_action', 'wasm_internals', 'os_env', 'io_ipc']) },
		{ id: 'agent', label: 'Agent Loop', phases: new Set(['agent_loop', 'io_network', 'render']) },
		{ id: 'security', label: 'Security & Consent', phases: new Set(['consent', 'trust_boundary', 'outcome']) }
	];

	const visible = $derived.by(() => {
		if (group === 'all') return rows;
		const phases = groups.find((g) => g.id === group)?.phases ?? new Set();
		return rows.filter((r) => phases.has(r.definition.phase) && r.value !== undefined);
	});

	const fmtMs = (n: number) => formatDuration(n);
	const fmtMb = (n: number) => `${(n / (1024 * 1024)).toFixed(1)} MB`;

	// The card header is a duration like every legend row, so it uses the same
	// helper instead of printing the raw millisecond number.
	const total = $derived(measured('agent_loop_total_ms'));
	const ttft = $derived(measured('llm_ttft_ms'));

	// Only emitted parts take a segment. Summing them is bar geometry; every
	// number a reader sees is the emitted value, and nothing is subtracted from
	// a total. orchestration_overhead_ms is declared but not yet emitted.
	const latency = $derived.by(() => {
		const parts = [
			{ label: 'Wasm Compute', name: 'wasm_exec_duration_ms', color: '#0D9488' },
			{ label: 'JS-Wasm Bridge', name: 'js_wasm_bridge_overhead_ms', color: '#64748B' },
			{ label: 'LLM Inference', name: 'llm_stream_duration_ms', color: '#7C3AED' },
			{ label: 'Orchestration Overhead', name: 'orchestration_overhead_ms', color: '#F59E0B' }
		].flatMap((part) => {
			const ms = measured(part.name);
			return ms === undefined ? [] : [{ ...part, ms }];
		});
		return { parts, scale: parts.reduce((sum, part) => sum + part.ms, 0) };
	});

	// A 64 KiB page is the unit the module emits, so the byte figure is a unit
	// conversion of that value, and the page count stays visible beside it.
	const memory = $derived.by(() => {
		const budget = 256 * 1024 * 1024;
		const pages = measured('wasm_linear_memory_pages');
		const bytesDetail = (name: string) => {
			const value = measured(name);
			return value === undefined ? '—' : fmtMb(value);
		};
		return {
			budget,
			parts: [
				{
					label: 'Wasm linear',
					bytes: pages === undefined ? 0 : pages * 65536,
					detail: pages === undefined ? '—' : `${pages.toLocaleString('en-US')} pages, ${fmtMb(pages * 65536)}`,
					color: '#0D9488'
				},
				{ label: 'Wasm heap', bytes: measured('wasm_heap_alloc_bytes') ?? 0, detail: bytesDetail('wasm_heap_alloc_bytes'), color: '#14B8A6' },
				{ label: 'JS heap', bytes: measured('js_heap_used_bytes') ?? 0, detail: bytesDetail('js_heap_used_bytes'), color: '#6366F1' }
			]
		};
	});

	// One plain-English line for the metrics a reviewer is most likely to scan.
	const HINTS: Record<string, string> = {
		wasm_exec_duration_ms: 'Go Wasm work for this call',
		js_wasm_bridge_overhead_ms: 'JS ↔ Web Worker message overhead',
		wasm_linear_memory_pages: 'Wasm linear memory (64 KiB pages)',
		wasm_heap_alloc_bytes: 'Go heap allocated inside the Wasm module',
		js_heap_used_bytes: 'JS heap in use after the run',
		llm_ttft_ms: 'Wait for the first model token',
		llm_stream_duration_ms: 'Full model stream, including TTFT',
		agent_loop_total_ms: 'Whole agent run, start to finish',
		main_thread_blocking_ms: 'Long tasks on the UI thread',
		batch_statements_count: 'Statements the module analyzed in one batch call',
		plan_summary_bytes: 'PLAN SUMMARY payload size the module reported',
		catalog_import_files_count: 'Files read in one catalog import',
		catalog_import_databases_count: 'Databases found by that import, mount candidates included',
		export_receipt_status: 'Whether the audit receipt was produced: ready, blocked, or unknown',
		mcp_calls_count: 'Metadata-only MCP calls actually made',
		destructive_statements_blocked_count: 'Destructive statements halted by the confirmation gate',
		sly_data_filtered_fields_count: 'Private fields removed for the peer',
		tool_call_count: 'Tool calls executed in this run'
	};
</script>

<div class="viz-grid">
	<section class="viz-card">
		<div class="viz-head">
			<h3>Execution Latency Breakdown</h3>
			<span class="viz-total num" title="agent_loop_total_ms">{total === undefined ? '—' : fmtMs(total)}</span>
		</div>
		<div class="bar-track" role="img" aria-label="Execution latency breakdown">
			{#each latency.parts as p}
				{#if p.ms > 0}
					<div class="seg" style="width:{(p.ms / latency.scale) * 100}%;background:{p.color}" title="{p.label}: {fmtMs(p.ms)}"></div>
				{/if}
			{/each}
		</div>
		<div class="legend">
			{#each latency.parts as p}
				<span class="legend-item"><i style="background:{p.color}"></i><span class="legend-label">{p.label}</span> <span class="num">{fmtMs(p.ms)}</span></span>
			{/each}
			{#if ttft !== undefined}
				<span class="legend-item"><i style="background:#A78BFA"></i><span class="legend-label">LLM TTFT</span> <span class="num">{fmtMs(ttft)}</span></span>
			{/if}
		</div>
	</section>

	<section class="viz-card">
		<div class="viz-head">
			<h3>Batch Analysis</h3>
			<span class="viz-total">as emitted by the module</span>
		</div>
		<table class="kv">
			<tbody>
				<tr><th>Statements</th><td class="num">{show(valueOf('batch_statements_count'))}</td></tr>
				<tr><th>PlanSummary bytes</th><td class="num">{show(valueOf('plan_summary_bytes'))}</td></tr>
				<tr><th>Import files</th><td class="num">{show(valueOf('catalog_import_files_count'))}</td></tr>
				<tr><th>Import databases</th><td class="num">{show(valueOf('catalog_import_databases_count'))}</td></tr>
			</tbody>
		</table>
	</section>

	<section class="viz-card">
		<div class="viz-head">
			<h3>MCP &amp; Safety</h3>
			<span class="viz-total">events that happened</span>
		</div>
		<table class="kv">
			<tbody>
				<tr><th>MCP calls</th><td class="num">{show(valueOf('mcp_calls_count'))}</td></tr>
				<tr><th>Destructive blocked</th><td class="num">{show(valueOf('destructive_statements_blocked_count'))}</td></tr>
				<tr><th>Export receipt</th><td class="num">{show(valueOf('export_receipt_status'))}</td></tr>
			</tbody>
		</table>
	</section>

	<section class="viz-card">
		<div class="viz-head">
			<h3>Memory Footprint Gauge</h3>
			<span class="viz-total num">budget 256 MB</span>
		</div>
		<div class="bar-track" role="img" aria-label="Memory footprint against 256 MB budget">
			{#each memory.parts as p}
				{#if p.bytes > 0}
					<div class="seg" style="width:{Math.min((p.bytes / memory.budget) * 100, 100)}%;background:{p.color}" title="{p.label}: {fmtMb(p.bytes)}"></div>
				{/if}
			{/each}
		</div>
		<div class="legend">
			{#each memory.parts as p}
				<span class="legend-item"><i style="background:{p.color}"></i><span class="legend-label">{p.label}</span> <span class="num">{p.detail}</span></span>
			{/each}
		</div>
	</section>
</div>

<div class="filters" role="tablist" aria-label="Telemetry phase filter">
	{#each groups as g}
		<button class="filter" class:active={group === g.id} role="tab" aria-selected={group === g.id} onclick={() => (group = g.id)}>{g.label}</button>
	{/each}
</div>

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
			{#each visible as row (row.definition.name)}
				<tr>
					<td class="dim">{row.definition.phase}</td>
					<td class="metric">
						<span class="metric-name">{row.definition.name}</span>
						{#if HINTS[row.definition.name]}
							<span class="metric-hint">{HINTS[row.definition.name]}</span>
						{/if}
					</td>
					<td class="dim">{row.definition.emitted_by}</td>
					<td class="dim">{row.definition.unit}</td>
					<td class="num">{show(row.value)}</td>
				</tr>
			{/each}
			{#if visible.length === 0}
				<tr><td colspan="5" class="dim empty">No active metrics in this phase yet.</td></tr>
			{/if}
		</tbody>
	</table>
</div>

<p class="callout">
	An em dash (—) marks a metric this run did not measure: deterministic mode makes no LLM call, and a run
	with no proxy request or consent prompt has nothing to report for those rows.
</p>

{#if unknown.length > 0}
	<p class="error" role="alert">Metrics emitted without a declaration in telemetry.json: {unknown.join(', ')}</p>
{/if}

<style>
	.viz-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr)); gap: 1rem; margin-bottom: 0.85rem; }
	.viz-card { box-sizing: border-box; min-width: 0; border: 0; border-radius: 0; background: transparent; padding: 0; }
	.viz-head { display: flex; justify-content: space-between; gap: 0.5rem; align-items: baseline; margin-bottom: 0.45rem; padding-bottom: 0.35rem; border-bottom: 1px solid var(--border-crisp); }
	.viz-head h3 { margin: 0; font-size: 13px; font-weight: 600; letter-spacing: normal; text-transform: none; color: var(--text-primary); }
	.viz-total { font-size: 11.5px; color: var(--text-muted); }
	.bar-track { display: flex; width: 100%; height: 12px; border-radius: 6px; overflow: hidden; background: #E2E8F0; }
	.seg { height: 100%; min-width: 0; transition: width 200ms ease; }
	.legend { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 0; margin-top: 0.35rem; color: #334155; font-size: 12px; overflow-x: auto; }
	.legend-item { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 0.45rem; border: 0; border-bottom: 1px solid var(--border-crisp); border-radius: 0; background: transparent; padding: 0.32rem 0.1rem; min-width: 0; }
	.legend-item i { width: 9px; height: 9px; border-radius: 2px; display: inline-block; flex: none; }
	.legend-label { white-space: nowrap; }
	.legend-item .num { white-space: nowrap; text-align: right; }
	.kv { width: 100%; border-collapse: collapse; }
	.kv th, .kv td { border: 0; border-bottom: 1px solid var(--border-crisp); padding: 0.34rem 0.1rem; font-size: 12px; text-align: left; white-space: normal; }
	.kv tr:last-child th, .kv tr:last-child td { border-bottom: 0; }
	.kv th { background: transparent; color: var(--text-muted); font-weight: 500; letter-spacing: normal; text-transform: none; }
	.kv td { text-align: right; color: var(--text-primary); }
	.kv td.num { text-align: right; }
	.num { font-family: var(--mono); font-variant-numeric: tabular-nums; }

	.filters { display: flex; flex-wrap: wrap; gap: 0.75rem; margin-bottom: 0.65rem; border-bottom: 1px solid var(--border-crisp); }
	.filter { border: 0; border-bottom: 1px solid transparent; border-radius: 0; background: transparent; box-shadow: none; color: var(--text-muted); padding: 0.3rem 0; font-family: var(--sans); font-size: 12px; font-weight: 500; cursor: pointer; }
	.filter.active { color: #0F766E; font-weight: 600; border-bottom-color: #0F766E; }

	.table-scroll { overflow-x: auto; }
	.table-scroll table { width: 100%; min-width: 680px; border-collapse: collapse; font-size: 12.5px; }
	.table-scroll th, .table-scroll td { border-bottom: 1px solid var(--border-crisp); padding: 0.35rem 0.5rem; text-align: left; white-space: nowrap; }
	.table-scroll tbody tr:last-child td { border-bottom: 0; }
	.table-scroll th { background: transparent; color: var(--text-muted); font-size: 12px; font-weight: 500; letter-spacing: normal; text-transform: none; }
	td.num, th.num { text-align: right; font-family: var(--mono); font-variant-numeric: tabular-nums; }
	.metric { font-family: var(--mono); white-space: normal; min-width: 220px; }
	.metric-name { display: block; }
	.metric-hint { display: block; margin-top: 0.12rem; color: #475569; font-family: var(--sans, inherit); font-size: 11.5px; line-height: 1.4; }
	.dim { color: #334155; font-size: 12px; }
	.empty { text-align: center; padding: 0.8rem; }
	.callout { margin: 0.6rem 0 0; padding: 0; color: var(--text-muted); font-size: 12px; line-height: 1.55; }
	.error { color: var(--danger); font-family: var(--mono); font-size: 12px; white-space: pre-wrap; }
</style>
