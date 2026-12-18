<script lang="ts">
	import type { Catalog, CatalogIndex, Preset } from '#lib/types/catalog';
	import {
		readCatalogFiles,
		type CatalogImportFile,
		type CatalogImportMode,
		type CatalogImportResult
	} from '#lib/catalog/import';
	import { dialectLabel } from '#lib/catalog/dialects';

	let {
		catalog,
		presets,
		presetName,
		busy,
		onSelectPreset,
		onParse = undefined,
		onImport = undefined,
		onAddIndex,
		onDeleteIndex
	}: {
		catalog: Catalog;
		presets: Preset[];
		presetName: string;
		busy: boolean;
		onSelectPreset: (name: string) => void;
		onParse?: (format: 'sql' | 'csv', content: string) => Promise<string | null>;
		onImport?: (files: CatalogImportFile[], mode: CatalogImportMode) => Promise<CatalogImportResult>;
		onAddIndex: (table: string, index: CatalogIndex) => void;
		onDeleteIndex: (table: string, name: string) => void;
	} = $props();

	let format = $state<'sql' | 'csv'>('sql');
	let source = $state('');
	let mode = $state<CatalogImportMode>('replace');
	let tab = $state<'paste' | 'upload'>('paste');
	let files = $state<File[]>([]);
	let dragging = $state(false);
	let importing = $state(false);
	let importError = $state('');
	let importNotice = $state<CatalogImportResult | null>(null);
	// One line: what landed, the engine, and what was skipped without running.
	const importStatus = $derived.by(() => {
		const notice = importNotice;
		if (!notice) return '';
		const count = notice.tables ?? 0;
		const parts = [
			count === 0
				? `Attached ${notice.databases} database${notice.databases === 1 ? '' : 's'}`
				: `Imported ${count} table${count === 1 ? '' : 's'}`
		];
		if (notice.dialect) parts.push(dialectLabel(notice.dialect));
		if (count > 0 && notice.databases > 0) {
			parts.push(`${notice.databases} database${notice.databases === 1 ? '' : 's'}`);
		}
		if (notice.destructive) {
			parts.push('contains destructive statements — ignored, nothing executed');
		} else if (notice.ignored) {
			parts.push(`${notice.ignored} workload statement(s) — ignored, nothing executed`);
		}
		return `${parts.join(' · ')}.`;
	});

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

	async function runImport(entries: CatalogImportFile[]): Promise<void> {
		if (busy || importing) return;
		if (entries.length === 0) {
			importError = 'no .sql or .csv files were found';
			return;
		}
		importing = true;
		importError = '';
		importNotice = null;
		try {
			if (onImport) {
				const result = await onImport(entries, mode);
				importError = result.error ?? '';
				importNotice = result.error ? null : result;
			} else if (onParse && entries.length === 1) {
				const kind = entries[0].name.toLowerCase().endsWith('.csv') ? 'csv' : 'sql';
				importError = (await onParse(kind, entries[0].content)) ?? '';
			} else {
				importError = 'bulk import is unavailable';
			}
		} catch (error) {
			importError = error instanceof Error ? error.message : String(error);
		} finally {
			importing = false;
		}
	}

	async function submitPaste(event: SubmitEvent): Promise<void> {
		event.preventDefault();
		if (!source.trim()) {
			importError = 'paste a DDL or CSV statement first';
			return;
		}
		await runImport([{ name: `pasted.${format === 'csv' ? 'csv' : 'sql'}`, content: source }]);
	}

	async function submitUpload(event: SubmitEvent): Promise<void> {
		event.preventDefault();
		if (files.length === 0) {
			importError = 'choose a .sql, .csv or .zip file';
			return;
		}
		importing = true;
		importError = '';
		try {
			const entries = await readCatalogFiles(files);
			importing = false;
			await runImport(entries);
		} catch (error) {
			importError = error instanceof Error ? error.message : String(error);
		} finally {
			importing = false;
		}
	}

	function addFiles(next: File[]): void {
		const accepted = next.filter((file) => /\.(sql|csv|zip)$/i.test(file.name));
		if (accepted.length === 0) {
			importError = 'choose a .sql, .csv or .zip file';
			return;
		}
		files = accepted;
		importError = '';
	}

	function onDrop(event: DragEvent): void {
		event.preventDefault();
		dragging = false;
		addFiles([...(event.dataTransfer?.files ?? [])]);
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
	<summary>Import or attach schema</summary>

	<div class="mode-toggle" role="group" aria-label="Import mode">
		<button
			class="mode"
			class:active={mode === 'replace'}
			type="button"
			aria-pressed={mode === 'replace'}
			onclick={() => (mode = 'replace')}
		>
			Replace catalog
		</button>
		<button
			class="mode"
			class:active={mode === 'merge'}
			type="button"
			aria-pressed={mode === 'merge'}
			onclick={() => (mode = 'merge')}
		>
			Add to catalog
		</button>
	</div>

	<div class="tabs" role="tablist" aria-label="Import source">
		<button
			class="tab"
			class:active={tab === 'paste'}
			type="button"
			role="tab"
			aria-selected={tab === 'paste'}
			onclick={() => (tab = 'paste')}
		>
			Paste
		</button>
		<button
			class="tab"
			class:active={tab === 'upload'}
			type="button"
			role="tab"
			aria-selected={tab === 'upload'}
			onclick={() => (tab = 'upload')}
		>
			Upload files
		</button>
	</div>

	{#if tab === 'paste'}
		<form onsubmit={submitPaste}>
			<label for="format">Source</label>
			<select id="format" bind:value={format}>
				<option value="sql">SQL schema (DDL or CREATE TABLE AS SELECT)</option>
				<option value="csv">CSV (one table)</option>
			</select>
			<textarea
				id="source"
				bind:value={source}
				placeholder={sample[format]}
				spellcheck="false"
				rows="4"
			></textarea>
			<div class="action-row">
				<button type="submit" class="btn-soft" disabled={importing || busy}>
					{importing ? 'Importing…' : 'Import catalog'}
				</button>
				<button type="button" class="btn-soft" onclick={() => (source = sample[format])}>
					Use sample
				</button>
			</div>
		</form>
	{:else}
		<form onsubmit={submitUpload}>
			<label
				class="dropzone"
				class:dragging
				ondragover={(event) => {
					event.preventDefault();
					dragging = true;
				}}
				ondragleave={() => (dragging = false)}
				ondrop={onDrop}
			>
				<input
					id="catalog-files"
					type="file"
					accept=".sql,.csv,.zip"
					multiple
					onchange={(event) => {
						addFiles([...(event.currentTarget.files ?? [])]);
						event.currentTarget.value = '';
					}}
				/>
				<span class="drop-title">Drop or choose files</span>
				<span class="drop-hint">.sql, .csv, .zip</span>
			</label>
			{#if files.length > 0}
				<ul class="file-list">
					{#each files as file (file.name)}
						<li>
							<span class="file-name">{file.name}</span>
							<span class="file-size">{Math.ceil(file.size / 1024)} KB</span>
						</li>
					{/each}
				</ul>
			{/if}
			<div class="action-row">
				<button type="submit" class="btn-soft" disabled={importing || busy || files.length === 0}>
					{importing ? 'Importing…' : 'Import files'}
				</button>
			</div>
		</form>
	{/if}

	<p class="hint">
		Parsed inside the Web Worker; ATTACH URIs lose userinfo and credential params before they
		leave this page. One engine per import. More than 16 declared databases opens the mount
		picker.
	</p>
	{#if importStatus}
		<p class="import-ok" role="status">{importStatus}</p>
	{/if}
	{#if importError}
		<p class="error" role="alert">{importError}</p>
	{/if}
</details>

<style>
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
	.chip-del:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.chip-del {
		width: 1.6rem;
		height: 1.6rem;
		border: 1px solid transparent;
		border-radius: 4px;
		background: transparent;
		box-shadow: none;
		color: var(--text-muted);
		font-size: 15px;
		line-height: 1;
		cursor: pointer;
		transition:
			background-color 120ms ease,
			color 120ms ease,
			border-color 120ms ease;
	}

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
		/* A jumbo catalog (DuckDB 20-DB/800-table) declares hundreds of indexes;
		   cap the list so the left column cannot dwarf the plan panel. */
		max-height: 16rem;
		overflow-y: auto;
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

	.import summary:hover {
		color: var(--text-primary);
	}

	.import summary::before {
		content: "▸";
		font-size: 10px;
		transition: transform 120ms ease;
	}

	.import[open] summary::before {
		transform: rotate(90deg);
	}

	.import summary::-webkit-details-marker {
		display: none;
	}

	.import form {
		margin-top: 0.4rem;
	}

	.mode-toggle,
	.tabs {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem;
		margin: 0.35rem 0;
	}

	.mode,
	.tab {
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: #ffffff;
		padding: 0.3rem 0.55rem;
		color: var(--text-muted);
		font-size: 11px;
		cursor: pointer;
	}

	.mode.active,
	.tab.active {
		border-color: #0f766e;
		background: rgba(13, 148, 136, 0.1);
		color: #0f766e;
		font-weight: 600;
	}

	.dropzone {
		display: grid;
		gap: 0.15rem;
		place-items: center;
		margin-top: 0.4rem;
		border: 1px dashed var(--border-strong);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 1rem;
		cursor: pointer;
		text-align: center;
	}

	.dropzone.dragging {
		border-color: var(--accent);
		background: var(--accent-soft);
	}

	.dropzone input {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0, 0, 0, 0);
	}

	.drop-title {
		color: var(--text-primary);
		font-size: 12px;
		font-weight: 600;
	}

	.drop-hint {
		color: var(--text-muted);
		font-size: 11px;
	}

	.file-list {
		list-style: none;
		display: grid;
		gap: 0.15rem;
		margin: 0.4rem 0 0;
		padding: 0;
	}

	.file-list li {
		display: flex;
		justify-content: space-between;
		gap: 0.5rem;
		font-family: var(--mono);
		font-size: 11px;
	}

	.file-name {
		overflow-wrap: anywhere;
	}

	.file-size {
		color: var(--text-muted);
	}

	.import-ok {
		margin: 0.35rem 0 0;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 11.5px;
	}

	.error {
		margin: 0.4rem 0 0;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	@media (max-width: 768px) {
		.btn-soft,
		.btn-primary,
		.mode,
		.tab {
			min-height: 44px;
		}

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
