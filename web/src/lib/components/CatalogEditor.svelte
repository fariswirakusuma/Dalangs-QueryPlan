<script lang="ts">
	import type { Catalog, Preset } from '#lib/contracts/rpc';

	let {
		catalog,
		presets,
		presetName,
		busy,
		onSelectPreset,
		onParse
	}: {
		catalog: Catalog;
		presets: Preset[];
		presetName: string;
		busy: boolean;
		onSelectPreset: (name: string) => void;
		onParse: (format: 'sql' | 'csv', content: string) => Promise<string | null>;
	} = $props();

	let format = $state<'sql' | 'csv'>('sql');
	let source = $state('');
	let parseError = $state('');
	let parsing = $state(false);

	const sample = {
		sql: 'CREATE TABLE events (\n  id BIGINT PRIMARY KEY,\n  visitor_id BIGINT NOT NULL,\n  kind TEXT NOT NULL\n);',
		csv: 'id,visitor_id,kind\n1,42,signup\n2,42,upgrade\n3,7,visit\n'
	};

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy || parsing) return;
		parsing = true;
		parseError = (await onParse(format, source)) ?? '';
		parsing = false;
	}
</script>

<div>
	<label for="preset">Catalog preset</label>
	<select id="preset" value={presetName} onchange={(event) => onSelectPreset(event.currentTarget.value)}>
		{#each presets as preset (preset.name)}
			<option value={preset.name}>{preset.display_name ?? preset.name}</option>
		{/each}
		<option value="custom">custom (parsed)</option>
	</select>
</div>

<div class="table-scroll">
	<table>
		<thead>
			<tr>
				<th>Table</th>
				<th class="num font-mono tabular-nums">Rows</th>
				<th class="num font-mono tabular-nums">Columns</th>
				<th class="num font-mono tabular-nums">Indexes</th>
			</tr>
		</thead>
		<tbody>
			{#each catalog.tables as table (table.name)}
				<tr>
					<td class="name">{table.name}</td>
					<td class="num font-mono tabular-nums">{table.rows.toLocaleString('en-US')}</td>
					<td class="num font-mono tabular-nums">{table.columns.length}</td>
					<td class="num font-mono tabular-nums">{table.indexes?.length ?? 0}</td>
				</tr>
			{:else}
				<tr><td colspan="4" class="muted">No tables loaded.</td></tr>
			{/each}
		</tbody>
	</table>
</div>

<form onsubmit={submit}>
	<label for="format" class="spaced">Replace catalog from DDL or CSV</label>
	<select id="format" bind:value={format}>
		<option value="sql">SQL DDL</option>
		<option value="csv">CSV (one table)</option>
	</select>

	<p class="hint">Parsed inside the Web Worker. Never sent to a model.</p>
	<textarea id="source" bind:value={source} placeholder={sample[format]} spellcheck="false"></textarea>

	<div class="mt-2 flex flex-wrap items-center gap-2">
		<button
			type="submit"
			class="bg-white hover:bg-[#F1F5F9] text-[#1E293B] border border-[#CBD5E1] font-medium px-3 py-2 rounded-[6px] text-xs transition-colors disabled:opacity-55 disabled:cursor-not-allowed"
			disabled={parsing || busy}
		>
			{parsing ? 'Parsing…' : 'Parse catalog'}
		</button>
		<button
			type="button"
			class="bg-white hover:bg-[#F1F5F9] text-[#1E293B] border border-[#CBD5E1] font-medium px-3 py-2 rounded-[6px] text-xs transition-colors"
			onclick={() => (source = sample[format])}
		>
			Use sample
		</button>
	</div>

	{#if parseError}
		<p class="error" role="alert">{parseError}</p>
	{/if}
</form>

<style>
	.table-scroll {
		margin: 0.75rem 0;
		overflow-x: auto;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
	}

	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 13px;
	}

	th,
	td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.4rem 0.5rem;
		text-align: left;
	}

	tbody tr:last-child td {
		border-bottom: 0;
	}

	th {
		background: var(--bg-subtle);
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

	tbody tr:hover td {
		background: var(--accent-soft);
	}

	.name {
		font-family: var(--mono);
	}

	.muted {
		color: var(--text-muted);
	}

		.spaced {
		margin-top: 0.75rem;
	}

	.hint {
		margin: 0.4rem 0;
		color: var(--text-muted);
		font-size: 12px;
	}



	.error {
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}
</style>
