<script lang="ts">
	import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';

	let {
		catalog,
		presets,
		presetName,
		busy,
		onSelectPreset,
		onParse,
		onAddTable,
		onDeleteTable,
		onAddIndex,
		onDeleteIndex
	}: {
		catalog: Catalog;
		presets: Preset[];
		presetName: string;
		busy: boolean;
		onSelectPreset: (name: string) => void;
		onParse: (format: 'sql' | 'csv', content: string) => Promise<string | null>;
		onAddTable: (table: CatalogTable) => void;
		onDeleteTable: (name: string) => void;
		onAddIndex: (table: string, index: CatalogIndex) => void;
		onDeleteIndex: (table: string, name: string) => void;
	} = $props();

	let format = $state<'sql' | 'csv'>('sql');
	let source = $state('');
	let parseError = $state('');
	let parsing = $state(false);

	// Add-table form.
	let addingTable = $state(false);
	let newName = $state('');
	let newRows = $state(10000);
	let newColumns = $state('id, created_at');
	let newIndexCols = $state('');
	let tableError = $state('');

	// Add-index form.
	let addingIndex = $state(false);
	let indexTable = $state('');
	let indexName = $state('');
	let indexCols = $state('');
	let indexError = $state('');

	const sample = {
		sql: 'CREATE TABLE events (\n  id BIGINT PRIMARY KEY,\n  visitor_id BIGINT NOT NULL,\n  kind TEXT NOT NULL\n);',
		csv: 'id,visitor_id,kind\n1,42,signup\n2,42,upgrade\n3,7,visit\n'
	};

	const indexes = $derived(
		catalog.tables.flatMap((table) =>
			(table.indexes ?? []).map((index) => ({ table: table.name, index }))
		)
	);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy || parsing) return;
		parsing = true;
		parseError = (await onParse(format, source)) ?? '';
		parsing = false;
	}

	function submitTable(event: SubmitEvent) {
		event.preventDefault();
		tableError = '';
		const name = newName.trim();
		const columns = newColumns.split(',').map((column) => column.trim()).filter(Boolean);
		if (!name) return (tableError = 'table name is required');
		if (catalog.tables.some((table) => table.name === name)) return (tableError = `"${name}" already exists`);
		if (columns.length === 0) return (tableError = 'add at least one column');
		const rows = Number(newRows) > 0 ? Number(newRows) : 1;
		const idx = newIndexCols.split(',').map((column) => column.trim()).filter(Boolean);
		onAddTable({
			name,
			rows,
			columns: columns.map((column) => ({ name: column, distinct: rows })),
			indexes: idx.length ? [{ name: `idx_${name}_${idx.join('_')}`, table: name, columns: idx }] : []
		});
		newName = '';
		newRows = 10000;
		newColumns = 'id, created_at';
		newIndexCols = '';
		addingTable = false;
	}

	function submitIndex(event: SubmitEvent) {
		event.preventDefault();
		indexError = '';
		const table = indexTable || catalog.tables[0]?.name || '';
		const columns = indexCols.split(',').map((column) => column.trim()).filter(Boolean);
		if (!table) return (indexError = 'add a table first');
		if (columns.length === 0) return (indexError = 'index needs at least one column');
		const name = indexName.trim() || `idx_${table}_${columns.join('_')}`;
		onAddIndex(table, { name, table, columns });
		indexName = '';
		indexCols = '';
		addingIndex = false;
	}

	function onFormKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			addingTable = false;
			addingIndex = false;
		}
	}
</script>

<div>
	<label for="preset">Template</label>
	<select id="preset" value={presetName} onchange={(event) => onSelectPreset(event.currentTarget.value)}>
		{#each presets as preset (preset.name)}
			<option value={preset.name}>{preset.display_name ?? preset.name}</option>
		{/each}
		<option value="empty">Empty template</option>
		<option value="custom">custom (edited)</option>
	</select>
</div>

<details class="flat-tables">
	<summary>Table list ({catalog.tables.length})</summary>
	<div class="table-scroll">
		<table>
			<thead>
				<tr>
					<th>Table</th>
					<th class="num">Rows</th>
					<th class="num">Cols</th>
					<th class="num">Idx</th>
					<th class="actions-col"><span class="sr-only">Delete</span></th>
				</tr>
			</thead>
			<tbody>
				{#each catalog.tables as table (table.name)}
					<tr>
						<td class="name">{table.name}</td>
						<td class="num font-mono tabular-nums">{table.rows.toLocaleString('en-US')}</td>
						<td class="num font-mono tabular-nums">{table.columns.length}</td>
						<td class="num font-mono tabular-nums">{table.indexes?.length ?? 0}</td>
						<td class="actions-col">
							<button
								class="row-del"
								type="button"
								onclick={() => onDeleteTable(table.name)}
								aria-label={`Delete table ${table.name}`}
								title="Delete table"
							>
								×
							</button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="5" class="muted">No tables. Add one below or pick a template.</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</details>

<div class="action-row">
	<button class="btn-soft" type="button" onclick={() => (addingTable = !addingTable)} aria-expanded={addingTable}>
		<span class="btn-icon" aria-hidden="true">+</span> Add table
	</button>
	<span class="row-meta">{catalog.tables.length} table{catalog.tables.length === 1 ? '' : 's'}</span>
</div>

{#if addingTable}
	<form class="inline-form" onsubmit={submitTable}>
		<label for="new-name">Table name</label>
		<input id="new-name" bind:value={newName} placeholder="orders" />
		<label for="new-rows">Estimated rows</label>
		<input id="new-rows" type="number" min="1" bind:value={newRows} />
		<label for="new-cols">Columns (comma separated)</label>
		<input id="new-cols" bind:value={newColumns} placeholder="id, total_cents, customer_id" />
		<label for="new-idx">Index columns (optional)</label>
		<input id="new-idx" bind:value={newIndexCols} placeholder="customer_id" />
		{#if tableError}<p class="error" role="alert">{tableError}</p>{/if}
		<div class="action-row">
			<button class="btn-primary" type="submit">Add table</button>
			<button class="btn-soft" type="button" onclick={() => (addingTable = false)}>Cancel</button>
		</div>
	</form>
{/if}

<div class="section-row">
	<h3 class="section-head">Index candidates</h3>
	<span class="count">{indexes.length}</span>
</div>
{#if indexes.length > 0}
	<ul class="chips">
		{#each indexes as { table, index } (`${table}.${index.name}`)}
			<li class="chip">
				<span class="chip-body">
					<code>{index.name}</code>
					<span class="chip-meta">{table}: {index.columns.join(', ')}</span>
				</span>
				<button
					class="chip-del"
					type="button"
					onclick={() => onDeleteIndex(table, index.name)}
					aria-label={`Delete index ${index.name}`}
					title="Delete index"
				>
					×
				</button>
			</li>
		{/each}
	</ul>
{:else}
	<p class="hint">No index candidates yet. The plan projects one after Compute.</p>
{/if}

<div class="action-row">
	<button
		class="btn-soft"
		type="button"
		onclick={() => (addingIndex = !addingIndex)}
		disabled={catalog.tables.length === 0}
		aria-expanded={addingIndex}
	>
		<span class="btn-icon" aria-hidden="true">+</span> Add index
	</button>
</div>

{#if addingIndex}
	<form class="inline-form" onsubmit={submitIndex}>
		<label for="idx-table">Table</label>
		<select id="idx-table" bind:value={indexTable}>
			{#each catalog.tables as table (table.name)}
				<option value={table.name}>{table.name}</option>
			{/each}
		</select>
		<label for="idx-name">Index name (optional)</label>
		<input id="idx-name" bind:value={indexName} placeholder={`idx_${indexTable || 'table'}_column`} />
		<label for="idx-cols">Columns (comma separated)</label>
		<input id="idx-cols" bind:value={indexCols} placeholder="customer_id" />
		{#if indexError}<p class="error" role="alert">{indexError}</p>{/if}
		<div class="action-row">
			<button class="btn-primary" type="submit">Add index</button>
			<button class="btn-soft" type="button" onclick={() => (addingIndex = false)}>Cancel</button>
		</div>
	</form>
{/if}

<details class="import">
	<summary>Replace catalog from DDL or CSV</summary>
	<form onsubmit={submit}>
		<label for="format">Source format</label>
		<select id="format" bind:value={format}>
			<option value="sql">SQL DDL</option>
			<option value="csv">CSV (one table)</option>
		</select>
		<p class="hint">Parsed inside the Web Worker. Never sent to a model.</p>
		<textarea id="source" bind:value={source} placeholder={sample[format]} spellcheck="false" rows="4"></textarea>
		<div class="action-row">
			<button type="submit" class="btn-soft" disabled={parsing || busy}>
				{parsing ? 'Parsing…' : 'Parse catalog'}
			</button>
			<button type="button" class="btn-soft" onclick={() => (source = sample[format])}>Use sample</button>
		</div>
		{#if parseError}
			<p class="error" role="alert">{parseError}</p>
		{/if}
	</form>
</details>

<style>
	.table-scroll {
		margin: 0.75rem 0;
		overflow-x: auto;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		min-width: 0;
	}

	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 12.5px;
	}

	th,
	td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.4rem 0.55rem;
		text-align: left;
	}

	tbody tr:last-child td {
		border-bottom: 0;
	}

	tbody tr {
		transition: background-color 120ms ease;
	}

	th {
		background: var(--bg-subtle);
		color: var(--text-muted);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.num {
		text-align: right;
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
	}

	.actions-col {
		width: 2rem;
		text-align: center;
	}

	tbody tr:hover td {
		background: var(--accent-soft);
	}

	.name {
		font-family: var(--mono);
		font-weight: 500;
	}

	.muted {
		color: var(--text-muted);
	}

	.hint {
		margin: 0.35rem 0 0.5rem;
		color: var(--text-muted);
		font-size: 12px;
	}

	.section-row {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 1rem 0 0.5rem;
	}

	.section-head {
		margin: 0;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.count {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-width: 1.3rem;
		height: 1.15rem;
		padding: 0 0.35rem;
		border-radius: 999px;
		border: 1px solid var(--border-crisp);
		background: var(--bg-subtle);
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
		font-variant-numeric: tabular-nums;
	}

	.action-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		margin-top: 0.5rem;
	}

	.row-meta {
		margin-left: auto;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	.btn-icon {
		font-weight: 700;
		margin-right: 0.1rem;
	}

	.btn-soft,
	.btn-primary {
		display: inline-flex;
		align-items: center;
		gap: 0.15rem;
		font-size: 12px;
		font-weight: 500;
		padding: 0.45rem 0.75rem;
		border-radius: 6px;
		cursor: pointer;
		transition:
			background-color 120ms ease,
			border-color 120ms ease,
			color 120ms ease;
	}

	.btn-soft {
		background-color: #ffffff;
		color: #1e293b;
		border: 1px solid #cbd5e1;
	}

	.btn-soft:hover:not(:disabled) {
		background-color: #f1f5f9;
		border-color: #94a3b8;
	}

	.btn-primary {
		background-color: #0d9488;
		color: #ffffff;
		border: 1px solid #0f766e;
	}

	.btn-primary:hover:not(:disabled) {
		background-color: #0f766e;
	}

	.btn-soft:disabled,
	.btn-primary:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	.btn-soft:focus-visible,
	.btn-primary:focus-visible,
	.row-del:focus-visible,
	.chip-del:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.row-del,
	.chip-del {
		width: 1.6rem;
		height: 1.6rem;
		border: 1px solid transparent;
		border-radius: 4px;
		background: transparent;
		color: var(--text-muted);
		font-size: 15px;
		line-height: 1;
		cursor: pointer;
		transition:
			background-color 120ms ease,
			color 120ms ease,
			border-color 120ms ease;
	}

	.row-del:hover,
	.chip-del:hover {
		background: rgba(220, 38, 38, 0.08);
		border-color: rgba(220, 38, 38, 0.4);
		color: var(--danger);
	}

	.chips {
		list-style: none;
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		margin: 0;
		padding: 0;
	}

	.chip {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.15rem 0.15rem 0.15rem 0.5rem;
		font-size: 11px;
		transition:
			border-color 120ms ease,
			box-shadow 120ms ease;
	}

	.chip:hover {
		border-color: var(--border-strong);
		box-shadow: var(--shadow-panel);
	}

	.chip-body {
		display: inline-flex;
		flex-direction: column;
		line-height: 1.3;
	}

	.chip-body code {
		font-family: var(--mono);
		font-size: 11px;
		font-weight: 500;
	}

	.chip-meta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
	}

	.inline-form {
		display: grid;
		gap: 0.3rem;
		margin-top: 0.5rem;
		border: 1px dashed var(--border-strong);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
		animation: reveal 160ms var(--ease-out-soft);
	}

	@keyframes reveal {
		from {
			opacity: 0;
			transform: translateY(-2px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	.inline-form label {
		font-size: 10.5px;
		color: var(--text-muted);
	}

	.inline-form input,
	.inline-form select {
		font-size: 13px;
	}

	.import {
		margin-top: 1rem;
		border-top: 1px solid var(--bg-subtle);
		padding-top: 0.5rem;
	}

	/* The tree above is the primary catalog view; this flat list stays for
	   per-table delete and statistics scanning, collapsed by default. */
	.flat-tables {
		margin-top: 0.75rem;
	}

	.flat-tables summary,
	.import summary {
		cursor: pointer;
		padding: 0.35rem 0;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		list-style: none;
		display: flex;
		align-items: center;
		gap: 0.4rem;
		transition: color 120ms ease;
	}

	.flat-tables summary:hover,
	.import summary:hover {
		color: var(--text-primary);
	}

	.flat-tables summary::before,
	.import summary::before {
		content: "▸";
		font-size: 10px;
		transition: transform 120ms ease;
	}

	.flat-tables[open] summary::before,
	.import[open] summary::before {
		transform: rotate(90deg);
	}

	.flat-tables summary::-webkit-details-marker,
	.import summary::-webkit-details-marker {
		display: none;
	}

	.import form {
		margin-top: 0.4rem;
	}

	.error {
		margin: 0.4rem 0 0;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		padding: 0;
		margin: -1px;
		overflow: hidden;
		clip: rect(0, 0, 0, 0);
		white-space: nowrap;
		border: 0;
	}

	@media (max-width: 768px) {
		.btn-soft,
		.btn-primary {
			min-height: 44px;
		}

		.row-del,
		.chip-del {
			width: 44px;
			height: 44px;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.inline-form {
			animation: none;
		}
	}
</style>
