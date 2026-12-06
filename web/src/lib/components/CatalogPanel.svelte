<script lang="ts">
	// Catalog panel: scope bar, the single 3-level tree, DDL/CSV/zip import and
	// the table editor. A script that declares more than 256 databases opens the
	// selective mount picker instead of failing the import.
	import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';
	import type { DiscoveredDatabase } from '#lib/types/plan';
	import type { BatchDatabase } from '#lib/types/plan';
	import type { FederatedPreset } from '#lib/catalog/presets';
	import type { CatalogImportFile, CatalogImportMode, CatalogImportResult } from '#lib/catalog/import';
	import { buildCatalogTree, type CatalogTarget } from '#lib/catalog/tree';
	import { dialectLabel } from '#lib/catalog/dialects';
	import CatalogEditor from './CatalogEditor.svelte';
	import CatalogTree from './CatalogTree.svelte';
	import Panel from './Panel.svelte';

	const MOUNT_LIMIT = 256;
	const DIALECTS = ['duckdb', 'postgres', 'mysql', 'sqlite', 'tsql', 'clickhouse'];

	let {
		catalog,
		presets,
		presetName,
		busy,
		discoveredDatabases = undefined,
		federated = undefined,
		databases = undefined,
		onMountDatabases = undefined,
		onSelectPreset,
		onParse,
		onImport = undefined,
		onAttachDatabase = undefined,
		onAddSchema = undefined,
		onAddTable,
		onAddTableSql = undefined,
		onDeleteTable,
		onAddIndex,
		onDeleteIndex
	}: {
		catalog: Catalog;
		presets: Preset[];
		presetName: string;
		busy: boolean;
		discoveredDatabases?: DiscoveredDatabase[];
		/** A 3-level catalog from MCP introspection; wins over the preset shape. */
		federated?: BatchDatabase[];
		/** The fully merged session hierarchy (attached databases included). */
		databases?: BatchDatabase[];
		onMountDatabases?: (names: string[]) => void;
		onSelectPreset: (name: string) => void;
		onParse?: (format: 'sql' | 'csv', content: string) => Promise<string | null>;
		onImport?: (files: CatalogImportFile[], mode: CatalogImportMode) => Promise<CatalogImportResult>;
		onAttachDatabase?: (name: string, dialect: string) => string | null;
		onAddSchema?: (database: string, name: string) => string | null;
		onAddTable: (table: CatalogTable, target?: CatalogTarget) => void;
		/** DDL parsed in Wasm; never executed. */
		onAddTableSql?: (sql: string) => Promise<CatalogImportResult>;
		onDeleteTable: (name: string) => void;
		onAddIndex: (table: string, index: CatalogIndex) => void;
		onDeleteIndex: (table: string, name: string) => void;
	} = $props();

	// A merged session hierarchy wins; otherwise the active published preset may
	// carry the full federation metadata.
	const activeDatabases = $derived(
		databases ??
			federated ??
			(presets.find((preset) => preset.name === presetName) as FederatedPreset | undefined)?.databases
	);
	const tree = $derived(
		buildCatalogTree(catalog.tables ?? [], activeDatabases, presetName || 'catalog', 'postgres')
	);
	const schemaCount = $derived(tree.reduce((total, db) => total + db.schemas.length, 0));
	const tableCount = $derived(
		tree.reduce(
			(total, db) => total + db.schemas.reduce((sum, schema) => sum + schema.tables.length, 0),
			0
		)
	);

	let selected = $state<CatalogTarget | null>(null);
	const active = $derived(resolveTarget(tree, selected));
	const activeDialect = $derived(
		tree.find((database) => database.name === active?.database)?.dialect ?? 'postgres'
	);

	function resolveTarget(
		tree: ReturnType<typeof buildCatalogTree>,
		target: CatalogTarget | null
	): CatalogTarget | null {
		if (target) {
			const database = tree.find((candidate) => candidate.name === target.database);
			const schema = database?.schemas.find((candidate) => candidate.name === target.schema);
			if (database && schema) return target;
		}
		const database = tree[0];
		const schema = database?.schemas[0];
		return database && schema ? { database: database.name, schema: schema.name } : null;
	}

	// + Attach DB
	let attachOpen = $state(false);
	let attachMode = $state<'empty' | 'sql'>('empty');
	let attachName = $state('');
	let attachDialect = $state('duckdb');
	let attachSql = $state('');
	let attachError = $state('');
	let attachNotice = $state('');
	let attachBusy = $state(false);

	function submitAttach(event: SubmitEvent): void {
		event.preventDefault();
		attachError = '';
		attachNotice = '';
		if (!onAttachDatabase) return;
		const name = attachName.trim();
		const error = onAttachDatabase(name, attachDialect);
		if (error) {
			attachError = error;
			return;
		}
		selected = { database: name, schema: 'public' };
		attachName = '';
		attachOpen = false;
	}

	// DDL only: the Wasm parser attaches declared databases/schemas/tables;
	// SELECT and write statements are classified, reported and never executed.
	async function submitAttachSql(event: SubmitEvent): Promise<void> {
		event.preventDefault();
		attachError = '';
		attachNotice = '';
		const sql = attachSql.trim();
		if (!sql) {
			attachError = 'choose or paste a CREATE DATABASE or CREATE TABLE script first';
			return;
		}
		if (!onImport) return;
		attachBusy = true;
		try {
			const result = await onImport([{ name: 'attach.sql', content: sql }], 'merge');
			if (result.error) {
				attachError = result.error;
				return;
			}
			const tables = result.tables ?? 0;
			const parts = [
				tables === 0
					? `Attached ${result.databases} database${result.databases === 1 ? '' : 's'}`
					: `Imported ${tables} table${tables === 1 ? '' : 's'}`
			];
			if (result.dialect) parts.push(dialectLabel(result.dialect));
			if (tables > 0 && result.databases > 0) {
				parts.push(`${result.databases} database${result.databases === 1 ? '' : 's'}`);
			}
			attachNotice = `${parts.join(' · ')}.`;
			attachSql = '';
			attachOpen = false;
		} catch (error) {
			attachError = error instanceof Error ? error.message : String(error);
		} finally {
			attachBusy = false;
		}
	}

	// A chosen .sql file fills the textarea for review; Attach from SQL submits.
	async function loadAttachFile(event: Event): Promise<void> {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		attachError = '';
		attachNotice = '';
		try {
			attachSql = await file.text();
		} catch (error) {
			attachError = error instanceof Error ? error.message : String(error);
		} finally {
			input.value = '';
		}
	}

	// + Add Schema
	let schemaOpen = $state(false);
	let schemaName = $state('');
	let schemaError = $state('');

	function submitSchema(event: SubmitEvent): void {
		event.preventDefault();
		schemaError = '';
		if (!onAddSchema || !active) return;
		const name = schemaName.trim();
		const error = onAddSchema(active.database, name);
		if (error) {
			schemaError = error;
			return;
		}
		selected = { database: active.database, schema: name };
		schemaName = '';
		schemaOpen = false;
	}

	let mountOpen = $state(true);
	let mountSelection = $state<string[]>([]);
	let mountedFor = $state('');

	$effect(() => {
		const declared = discoveredDatabases;
		if (!declared || declared.length <= MOUNT_LIMIT) return;
		const key = declared.map((database) => database.name).join('\u0000');
		if (mountedFor === key) return;
		mountedFor = key;
		mountSelection = declared.slice(0, MOUNT_LIMIT).map((database) => database.name);
		mountOpen = true;
	});

	function toggleMount(name: string): void {
		if (mountSelection.includes(name)) {
			mountSelection = mountSelection.filter((candidate) => candidate !== name);
		} else if (mountSelection.length < MOUNT_LIMIT) {
			mountSelection = [...mountSelection, name];
		}
	}

	function confirmMount(): void {
		onMountDatabases?.(mountSelection);
		mountOpen = false;
	}
</script>

<Panel
	title="Catalog"
	tag={presetName || 'preset'}
	info="Table statistics and indexes the deterministic Wasm cost model reads; presets are static JSON."
>
	<div class="scope-bar">
		<div class="scope-counts">
			<strong>{tree.length}</strong> {tree.length === 1 ? 'Database' : 'Databases'}
			<span class="dot">·</span>
			<strong>{schemaCount}</strong> {schemaCount === 1 ? 'Schema' : 'Schemas'}
			<span class="dot">·</span>
			<strong>{tableCount}</strong> {tableCount === 1 ? 'Table' : 'Tables'}
		</div>
		<div class="scope-actions">
			{#if onAttachDatabase}
				<button
					class="btn-mini"
					type="button"
					aria-expanded={attachOpen}
					onclick={() => {
						attachOpen = !attachOpen;
						attachError = '';
					}}
				>
					+ Attach DB
				</button>
			{/if}
			{#if onAddSchema}
				<button
					class="btn-mini"
					type="button"
					disabled={!active}
					aria-expanded={schemaOpen}
					onclick={() => {
						schemaOpen = !schemaOpen;
						schemaError = '';
					}}
				>
					+ Add Schema
				</button>
			{/if}
		</div>
	</div>

	{#if attachNotice}
		<p class="attach-note" role="status">{attachNotice}</p>
	{/if}

	{#if active}
		<nav class="scope-crumb" aria-label="Active catalog scope">
			<span>DB: <strong>{active.database}</strong></span>
			<span class="dialect">[{activeDialect}]</span>
			<span class="arrow" aria-hidden="true">→</span>
			<span>Schema: <strong>{active.schema}</strong></span>
		</nav>
	{/if}

	{#if attachOpen && onAttachDatabase}
		<form class="inline-form" onsubmit={attachMode === 'sql' ? submitAttachSql : submitAttach}>
			<div class="mode-toggle" role="group" aria-label="Attach mode">
				<button
					class="mode"
					class:active={attachMode === 'empty'}
					type="button"
					aria-pressed={attachMode === 'empty'}
					onclick={() => {
						attachMode = 'empty';
						attachError = '';
					}}
				>
					Empty database
				</button>
				<button
					class="mode"
					class:active={attachMode === 'sql'}
					type="button"
					aria-pressed={attachMode === 'sql'}
					disabled={!onImport}
					onclick={() => {
						attachMode = 'sql';
						attachError = '';
					}}
				>
					From SQL
				</button>
			</div>
			{#if attachMode === 'empty'}
				<label for="attach-name">Database name</label>
				<input id="attach-name" bind:value={attachName} placeholder="warehouse" />
				<label for="attach-dialect">Dialect</label>
				<select id="attach-dialect" bind:value={attachDialect}>
					{#each DIALECTS as option (option)}
						<option value={option}>{option}</option>
					{/each}
				</select>
			{:else}
				<label for="attach-sql">SQL script</label>
				<input
					id="attach-file"
					class="file-input"
					type="file"
					accept=".sql,text/plain"
					onchange={loadAttachFile}
				/>
				<label class="btn-mini file-label" for="attach-file">Choose .sql file</label>
				<textarea
					id="attach-sql"
					bind:value={attachSql}
					rows="4"
					spellcheck="false"
					placeholder={'CREATE DATABASE warehouse;\nCREATE SCHEMA warehouse.public;\nCREATE TABLE warehouse.public.orders (id INT PRIMARY KEY, customer_id BIGINT);'}
				></textarea>
				<p class="hint">
					Declared databases, schemas and tables are attached. SELECT/write statements are ignored;
					nothing is executed.
				</p>
			{/if}
			{#if attachError}<p class="error" role="alert">{attachError}</p>{/if}
			<div class="form-actions">
				{#if attachMode === 'sql'}
					<button class="btn-primary" type="submit" disabled={attachBusy}>
						{attachBusy ? 'Attaching…' : 'Attach from SQL'}
					</button>
				{:else}
					<button class="btn-primary" type="submit">Attach database</button>
				{/if}
				<button
					class="btn-soft"
					type="button"
					disabled={attachBusy}
					onclick={() => (attachOpen = false)}
				>
					Cancel
				</button>
			</div>
		</form>
	{/if}

	{#if schemaOpen && onAddSchema && active}
		<form class="inline-form" onsubmit={submitSchema}>
			<label for="schema-name">Schema name in {active.database}</label>
			<input id="schema-name" bind:value={schemaName} placeholder="analytics" />
			{#if schemaError}<p class="error" role="alert">{schemaError}</p>{/if}
			<div class="form-actions">
				<button class="btn-primary" type="submit">Add schema</button>
				<button class="btn-soft" type="button" onclick={() => (schemaOpen = false)}>Cancel</button>
			</div>
		</form>
	{/if}

	<CatalogTree
		{catalog}
		databases={activeDatabases}
		fallbackDatabase={presetName || 'catalog'}
		activeDatabase={active?.database}
		activeSchema={active?.schema}
		onTarget={(database, schema) => (selected = { database, schema })}
		onDeleteTable={onDeleteTable}
		onAddTable={(target, table) => onAddTable(table, target)}
		{onAddTableSql}
	/>

	<CatalogEditor
		{catalog}
		{presets}
		{presetName}
		{busy}
		{onSelectPreset}
		{onParse}
		{onImport}
		{onAddIndex}
		{onDeleteIndex}
	/>
</Panel>

{#if discoveredDatabases && discoveredDatabases.length > MOUNT_LIMIT && mountOpen}
	<div class="mount-backdrop">
		<div
			class="mount-modal"
			role="dialog"
			aria-modal="true"
			aria-labelledby="mount-title"
			aria-describedby="mount-detail"
		>
			<p class="mount-kind">selective database mount</p>
			<h2 id="mount-title">Mount databases</h2>
			<p id="mount-detail" class="mount-detail">
				This import declares {discoveredDatabases.length} databases. Mount at most {MOUNT_LIMIT};
				the rest stay unmounted.
			</p>
			<ul class="mount-list">
				{#each discoveredDatabases as database (database.name)}
					{@const checked = mountSelection.includes(database.name)}
					<li>
						<label class="mount-row">
							<input
								type="checkbox"
								{checked}
								disabled={!checked && mountSelection.length >= MOUNT_LIMIT}
								onchange={() => toggleMount(database.name)}
							/>
							<span class="mount-name">{database.name}</span>
							{#if database.dialect}<span class="mount-dialect">[{database.dialect}]</span>{/if}
						</label>
					</li>
				{/each}
			</ul>
			<div class="mount-actions">
				<button class="mount-cancel" type="button" onclick={() => (mountOpen = false)}>
					Cancel
				</button>
				<button
					class="mount-confirm"
					type="button"
					disabled={mountSelection.length === 0}
					onclick={confirmMount}
				>
					Mount {mountSelection.length} of {discoveredDatabases.length}
				</button>
			</div>
		</div>
	</div>
{/if}

<style>
	.scope-bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		margin-bottom: 0.4rem;
	}

	.scope-counts {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	.scope-counts strong {
		color: var(--text-primary);
	}

	.dot {
		color: var(--border-strong);
	}

	.scope-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem;
	}

	.btn-mini {
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: #ffffff;
		padding: 0.25rem 0.5rem;
		color: #1e293b;
		font-size: 11px;
		font-weight: 500;
		cursor: pointer;
	}

	.btn-mini:hover:not(:disabled) {
		background: #f1f5f9;
		border-color: #94a3b8;
	}

	.btn-mini:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	.scope-crumb {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.3rem;
		margin-bottom: 0.5rem;
		border-bottom: 1px dashed var(--border-crisp);
		padding-bottom: 0.4rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.scope-crumb strong {
		color: var(--text-primary);
		font-weight: 600;
	}

	.scope-crumb .dialect {
		color: var(--text-muted);
	}

	.arrow {
		color: var(--border-strong);
	}

	.inline-form {
		display: grid;
		gap: 0.3rem;
		margin-bottom: 0.6rem;
		border: 1px dashed var(--border-strong);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
	}

	.inline-form label {
		color: var(--text-muted);
		font-size: 10.5px;
	}

	.inline-form input,
	.inline-form select {
		font-size: 13px;
	}

	.inline-form textarea {
		min-height: 5.5rem;
		resize: vertical;
		font-family: var(--mono);
		font-size: 12px;
	}

	.file-input {
		position: absolute;
		width: 1px;
		height: 1px;
		opacity: 0;
		pointer-events: none;
	}

	.file-label {
		justify-self: start;
		display: inline-flex;
		align-items: center;
		cursor: pointer;
	}

	.mode-toggle {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem;
	}

	.mode {
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: #ffffff;
		padding: 0.25rem 0.55rem;
		color: var(--text-muted);
		font-size: 11px;
		cursor: pointer;
	}

	.mode.active {
		border-color: #0f766e;
		background: rgba(13, 148, 136, 0.1);
		color: #0f766e;
		font-weight: 600;
	}

	.mode:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	.hint {
		margin: 0;
		color: var(--text-muted);
		font-size: 11px;
		line-height: 1.4;
	}

	.attach-note {
		margin: 0 0 0.4rem;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 11px;
	}

	.form-actions {
		display: flex;
		gap: 0.5rem;
		margin-top: 0.2rem;
	}

	.btn-soft,
	.btn-primary {
		display: inline-flex;
		align-items: center;
		font-size: 12px;
		font-weight: 500;
		padding: 0.45rem 0.75rem;
		border-radius: 6px;
		cursor: pointer;
	}

	.btn-soft {
		background-color: #ffffff;
		color: #1e293b;
		border: 1px solid #cbd5e1;
	}

	.btn-primary {
		background-color: #0d9488;
		color: #ffffff;
		border: 1px solid #0f766e;
	}

	.btn-soft:focus-visible,
	.btn-primary:focus-visible,
	.btn-mini:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.error {
		margin: 0.2rem 0 0;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
	}

	.mount-backdrop {
		position: fixed;
		inset: 0;
		z-index: 60;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: rgba(17, 24, 39, 0.45);
		backdrop-filter: blur(2px);
	}

	.mount-modal {
		width: min(520px, 100%);
		max-height: min(80vh, 640px);
		overflow: auto;
		border: 1px solid var(--border-strong);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1.2rem;
		box-shadow: 0 18px 48px rgba(17, 24, 39, 0.18);
	}

	.mount-kind {
		display: inline-flex;
		margin: 0 0 0.5rem;
		border: 1px solid rgba(13, 148, 136, 0.45);
		border-radius: 999px;
		background: rgba(13, 148, 136, 0.08);
		padding: 0.15rem 0.5rem;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 11px;
	}

	.mount-modal h2 {
		margin: 0 0 0.4rem;
		color: var(--text-primary);
		font-size: 17px;
	}

	.mount-detail {
		margin: 0 0 0.75rem;
		color: var(--text-muted);
		font-size: 12.5px;
		line-height: 1.45;
	}

	.mount-list {
		list-style: none;
		display: grid;
		gap: 0.15rem;
		margin: 0 0 0.9rem;
		padding: 0;
		max-height: 45vh;
		overflow: auto;
	}

	.mount-row {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		border-radius: 4px;
		padding: 0.3rem 0.4rem;
		cursor: pointer;
	}

	.mount-row:hover {
		background: var(--bg-subtle);
	}

	.mount-name {
		font-family: var(--mono);
		font-size: 12px;
	}

	.mount-dialect {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.mount-actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
	}

	.mount-cancel,
	.mount-confirm {
		border-radius: 6px;
		padding: 0.45rem 0.75rem;
		font-size: 12px;
		font-weight: 600;
		cursor: pointer;
	}

	.mount-cancel {
		border: 1px solid var(--border-crisp);
		background: var(--bg-surface);
		color: var(--text-primary);
	}

	.mount-confirm {
		border: 1px solid #0f766e;
		background: #0d9488;
		color: #ffffff;
	}

	.mount-confirm:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	@media (max-width: 768px) {
		.btn-mini,
		.btn-soft,
		.btn-primary,
		.mount-cancel,
		.mount-confirm {
			min-height: 44px;
		}
	}
</style>
