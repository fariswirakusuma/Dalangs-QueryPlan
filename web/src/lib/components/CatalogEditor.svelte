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

<div class="stack">
	<div>
		<label for="preset">Catalog preset</label>
		<select id="preset" value={presetName} onchange={(event) => onSelectPreset(event.currentTarget.value)}>
			{#each presets as preset (preset.name)}
				<option value={preset.name}>{preset.display_name ?? preset.name}</option>
			{/each}
			<option value="custom">custom (parsed)</option>
		</select>
	</div>

	<div class="scroll-x">
		<table>
			<thead>
				<tr>
					<th>Table</th>
					<th class="num">Rows</th>
					<th class="num">Columns</th>
					<th class="num">Indexes</th>
				</tr>
			</thead>
			<tbody>
				{#each catalog.tables as table (table.name)}
					<tr>
						<td class="mono">{table.name}</td>
						<td class="num">{table.rows.toLocaleString('en-US')}</td>
						<td class="num">{table.columns.length}</td>
						<td class="num">{table.indexes?.length ?? 0}</td>
					</tr>
				{:else}
					<tr><td colspan="4" class="muted">No tables loaded.</td></tr>
				{/each}
			</tbody>
		</table>
	</div>

	<form class="stack" onsubmit={submit}>
		<div class="row">
			<div style="flex: 1 1 8rem">
				<label for="format">Replace catalog from DDL or CSV</label>
				<select id="format" bind:value={format}>
					<option value="sql">SQL DDL</option>
					<option value="csv">CSV (one table)</option>
				</select>
			</div>
		</div>
		<label class="small muted" for="source">
			Parsed inside the Web Worker. Never sent to a model.
		</label>
		<textarea id="source" bind:value={source} placeholder={sample[format]} spellcheck="false"></textarea>
		<div class="row">
			<button type="submit" disabled={parsing || busy}>{parsing ? 'Parsing…' : 'Parse catalog'}</button>
			<button type="button" class="ghost small" onclick={() => (source = sample[format])}>Use sample</button>
		</div>
		{#if parseError}
			<p class="error" role="alert">{parseError}</p>
		{/if}
	</form>
</div>
