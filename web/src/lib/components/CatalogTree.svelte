<script lang="ts">
	// The single table list: Database [dialect] -> Schema -> Table, collapsible,
	// with qualified `db.schema.table` labels, per-table delete, and an add-table
	// form that targets the active `db.schema`.
	import type { Catalog, CatalogTable } from '#lib/types/catalog';
	import type { BatchDatabase } from '#lib/types/plan';
	import type { CatalogImportResult } from '#lib/catalog/import';
	import {
		buildCatalogTree,
		findTable,
		qualified,
		type CatalogTableNode,
		type CatalogTarget
	} from '#lib/catalog/tree';

	let {
		catalog,
		databases = undefined,
		fallbackDatabase = 'catalog',
		dialect = 'postgres',
		activeDatabase = undefined,
		activeSchema = undefined,
		onSelect = () => {},
		onTarget = () => {},
		onDeleteTable = undefined,
		onAddTable = undefined,
		onAddTableSql = undefined
	}: {
		catalog: Catalog;
		databases?: BatchDatabase[];
		fallbackDatabase?: string;
		dialect?: string;
		activeDatabase?: string;
		activeSchema?: string;
		onSelect?: (table: CatalogTableNode) => void;
		onTarget?: (database: string, schema: string) => void;
		onDeleteTable?: (name: string) => void;
		onAddTable?: (target: CatalogTarget, table: CatalogTable) => void;
		/** DDL parsed in Wasm; never executed. */
		onAddTableSql?: (sql: string) => Promise<CatalogImportResult>;
	} = $props();

	const tree = $derived(buildCatalogTree(catalog.tables ?? [], databases, fallbackDatabase, dialect));
	const tableCount = $derived(
		tree.reduce(
			(total, db) => total + db.schemas.reduce((sum, schema) => sum + schema.tables.length, 0),
			0
		)
	);

	let selectedLabel = $state<string | null>(null);
	const selected = $derived(findTable(tree, selectedLabel));

	// One database auto-opens so a single-DB preset never hides its tables.
	let open = $state<Record<string, boolean>>({});
	const defaults = $derived.by(() => {
		const keys = new Set<string>();
		if (tree.length === 1) {
			keys.add(`db:${tree[0].label}`);
			for (const schema of tree[0].schemas) keys.add(`schema:${schema.label}`);
		}
		return keys;
	});

	function isOpen(key: string): boolean {
		return open[key] ?? defaults.has(key);
	}

	function toggle(key: string): void {
		open = { ...open, [key]: !isOpen(key) };
	}

	function isActive(database: string, schema?: string): boolean {
		if (database !== activeDatabase) return false;
		return schema === undefined || schema === activeSchema;
	}

	function selectDatabase(database: string, firstSchema?: string): void {
		const key = `db:${database}`;
		const opening = !isOpen(key);
		toggle(key);
		if (opening && firstSchema) onTarget(database, firstSchema);
	}

	function selectSchema(database: string, schema: string): void {
		toggle(`schema:${qualified(database, schema)}`);
		onTarget(database, schema);
	}

	function select(node: CatalogTableNode): void {
		selectedLabel = node.label;
		onSelect(node);
	}

	// Add table form, scoped to the active db.schema.
	let adding = $state(false);
	let addMode = $state<'manual' | 'sql'>('manual');
	let name = $state('');
	let rows = $state(10000);
	let columns = $state('id, created_at');
	let indexColumns = $state('');
	let formError = $state('');
	let tableSql = $state('');
	let sqlError = $state('');
	let sqlBusy = $state(false);
	const sqlPlaceholder = $derived(
		`CREATE TABLE ${activeDatabase && activeSchema ? `${qualified(activeDatabase, activeSchema)}.` : ''}name (id INT PRIMARY KEY, total_cents BIGINT);`
	);

	async function submitTableSql(event: SubmitEvent): Promise<void> {
		event.preventDefault();
		sqlError = '';
		const sql = tableSql.trim();
		if (!sql) {
			sqlError = 'paste a CREATE TABLE statement first';
			return;
		}
		if (!onAddTableSql) return;
		sqlBusy = true;
		try {
			const result = await onAddTableSql(sql);
			if (result.error) {
				sqlError = result.error;
				return;
			}
			tableSql = '';
			adding = false;
		} catch (error) {
			sqlError = error instanceof Error ? error.message : String(error);
		} finally {
			sqlBusy = false;
		}
	}

	// A chosen .sql file fills the textarea for review; Add table submits.
	async function loadTableFile(event: Event): Promise<void> {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		sqlError = '';
		try {
			tableSql = await file.text();
		} catch (error) {
			sqlError = error instanceof Error ? error.message : String(error);
		} finally {
			input.value = '';
		}
	}

	function submitTable(event: SubmitEvent): void {
		event.preventDefault();
		formError = '';
		if (!activeDatabase || !activeSchema) {
			formError = 'select a database and schema first';
			return;
		}
		if (!onAddTable) return;
		const table = name.trim();
		const cols = columns.split(',').map((column) => column.trim()).filter(Boolean);
		if (!table) {
			formError = 'table name is required';
			return;
		}
		if (catalog.tables.some((candidate) => candidate.name === table)) {
			formError = `"${table}" already exists`;
			return;
		}
		if (cols.length === 0) {
			formError = 'add at least one column';
			return;
		}
		const count = Number(rows) > 0 ? Number(rows) : 1;
		const idx = indexColumns.split(',').map((column) => column.trim()).filter(Boolean);
		onAddTable(
			{ database: activeDatabase, schema: activeSchema },
			{
				name: table,
				rows: count,
				columns: cols.map((column) => ({ name: column, distinct: count })),
				indexes: idx.length
					? [{ name: `idx_${table}_${idx.join('_')}`, table, columns: idx }]
					: []
			}
		);
		name = '';
		rows = 10000;
		columns = 'id, created_at';
		indexColumns = '';
		adding = false;
	}
</script>

<div class="catalog-tree">
	{#if tree.length === 0 || tableCount === 0}
		<p class="empty">No tables in this catalog.</p>
	{:else}
		<ul class="tree">
			{#each tree as database (database.label)}
				{@const dbKey = `db:${database.label}`}
				<li>
					<button
						class="node database"
						class:selected={isActive(database.name)}
						type="button"
						aria-expanded={isOpen(dbKey)}
						onclick={() => selectDatabase(database.name, database.schemas[0]?.name)}
					>
						<span class="chev" class:open={isOpen(dbKey)} aria-hidden="true">▸</span>
						<span class="db-name">{database.name}</span>
						<span class="dialect">[{database.dialect}]</span>
					</button>
					{#if isOpen(dbKey)}
						<ul class="children">
							{#each database.schemas as schema (schema.label)}
								{@const schemaKey = `schema:${schema.label}`}
								<li>
									<button
										class="node schema"
										class:selected={isActive(database.name, schema.name)}
										type="button"
										aria-expanded={isOpen(schemaKey)}
										onclick={() => selectSchema(database.name, schema.name)}
									>
										<span class="chev" class:open={isOpen(schemaKey)} aria-hidden="true">▸</span>
										<span class="schema-name">{schema.name}</span>
										<span class="count">{schema.tables.length}</span>
									</button>
									{#if isOpen(schemaKey)}
										<ul class="children">
											{#each schema.tables as node (node.label)}
												<li class="table-row">
													<button
														class="node table"
														class:selected={node.label === selectedLabel}
														type="button"
														aria-current={node.label === selectedLabel ? 'true' : undefined}
														onclick={() => select(node)}
													>
														<span class="table-label">{node.label}</span>
														<span class="table-meta">
															{node.table.rows.toLocaleString('en-US')} rows ·
															{node.table.columns.length} cols
														</span>
													</button>
													{#if onDeleteTable}
														<button
															class="row-del"
															type="button"
															onclick={() => onDeleteTable(node.table.name)}
															aria-label={`Delete table ${node.label}`}
															title="Delete table"
														>
															×
														</button>
													{/if}
												</li>
											{/each}
										</ul>
									{/if}
								</li>
							{/each}
						</ul>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}

	{#if onAddTable}
		<div class="add-row">
			<button
				class="btn-soft"
				type="button"
				disabled={!activeDatabase || !activeSchema}
				aria-expanded={adding}
				onclick={() => {
					adding = !adding;
					formError = '';
				}}
			>
				<span class="btn-icon" aria-hidden="true">+</span> Add table
			</button>
			{#if activeDatabase && activeSchema}
				<span class="target">
					target <code>{qualified(activeDatabase, activeSchema)}.</code>
				</span>
			{:else}
				<span class="target muted">select a db.schema</span>
			{/if}
		</div>
	{/if}

	{#if adding && activeDatabase && activeSchema}
		<form class="inline-form" onsubmit={addMode === 'sql' ? submitTableSql : submitTable}>
			{#if onAddTableSql}
				<div class="mode-toggle" role="group" aria-label="Add table mode">
					<button
						class="mode"
						class:active={addMode === 'manual'}
						type="button"
						aria-pressed={addMode === 'manual'}
						disabled={sqlBusy}
						onclick={() => {
							addMode = 'manual';
							sqlError = '';
						}}
					>
						Manual columns
					</button>
					<button
						class="mode"
						class:active={addMode === 'sql'}
						type="button"
						aria-pressed={addMode === 'sql'}
						disabled={sqlBusy}
						onclick={() => {
							addMode = 'sql';
							formError = '';
						}}
					>
						From SQL
					</button>
				</div>
			{/if}
			{#if addMode === 'sql'}
				<label for="tree-new-sql">
					CREATE TABLE in <code>{qualified(activeDatabase, activeSchema)}</code>
				</label>
				<input
					id="tree-new-file"
					class="file-input"
					type="file"
					accept=".sql,text/plain"
					onchange={loadTableFile}
				/>
				<label class="file-btn" for="tree-new-file">Choose .sql file</label>
				<textarea id="tree-new-sql" bind:value={tableSql} rows="4" spellcheck="false" placeholder={sqlPlaceholder}></textarea>
				<p class="hint">Parsed in Wasm; SELECT/write statements are ignored and nothing is executed.</p>
				{#if sqlError}<p class="error" role="alert">{sqlError}</p>{/if}
				<div class="add-row">
					<button class="btn-primary" type="submit" disabled={sqlBusy}>
						{sqlBusy ? 'Adding…' : 'Add table'}
					</button>
					<button class="btn-soft" type="button" disabled={sqlBusy} onclick={() => (adding = false)}>
						Cancel
					</button>
				</div>
			{:else}
				<label for="tree-new-name">
					Table name in <code>{qualified(activeDatabase, activeSchema)}</code>
				</label>
				<input id="tree-new-name" bind:value={name} placeholder="orders" />
				<label for="tree-new-rows">Estimated rows</label>
				<input id="tree-new-rows" type="number" min="1" bind:value={rows} />
				<label for="tree-new-cols">Columns (comma separated)</label>
				<input id="tree-new-cols" bind:value={columns} placeholder="id, total_cents, customer_id" />
				<label for="tree-new-idx">Index columns (optional)</label>
				<input id="tree-new-idx" bind:value={indexColumns} placeholder="customer_id" />
				{#if formError}<p class="error" role="alert">{formError}</p>{/if}
				<div class="add-row">
					<button class="btn-primary" type="submit">Add table</button>
					<button class="btn-soft" type="button" onclick={() => (adding = false)}>Cancel</button>
				</div>
			{/if}
		</form>
	{/if}
</div>

<style>
	.catalog-tree {
		margin-bottom: 0.9rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.55rem 0.6rem;
	}

	.empty {
		margin: 0.2rem 0;
		color: var(--text-muted);
		font-size: 11.5px;
	}

	.tree,
	.children {
		list-style: none;
		margin: 0;
		padding: 0;
	}

	.tree {
		max-height: 18rem;
		overflow: auto;
	}

	.children {
		margin-left: 0.85rem;
		border-left: 1px solid var(--bg-subtle);
		padding-left: 0.35rem;
	}

	.node {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		width: 100%;
		border: 0;
		border-radius: 4px;
		background: transparent;
		box-shadow: none;
		padding: 0.2rem 0.25rem;
		color: var(--text-primary);
		text-align: left;
		cursor: pointer;
	}

	.node:hover {
		background: var(--accent-soft);
	}

	.node.selected {
		background: var(--accent-soft);
	}

	.node:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 1px;
	}

	.chev {
		display: inline-block;
		width: 0.7rem;
		color: var(--text-muted);
		font-size: 10px;
		transition: transform 120ms ease;
	}

	.chev.open {
		transform: rotate(90deg);
	}

	.db-name,
	.schema-name {
		font-family: var(--mono);
		font-size: 12px;
		font-weight: 600;
	}

	.dialect {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.count {
		margin-left: auto;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
	}

	.table-row {
		display: flex;
		align-items: stretch;
		gap: 0.15rem;
	}

	.table {
		flex-direction: column;
		align-items: flex-start;
		gap: 0;
		padding-block: 0.15rem;
	}

	.table-label {
		font-family: var(--mono);
		font-size: 11px;
		overflow-wrap: anywhere;
	}

	.table-meta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9.5px;
	}

	.add-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		margin-top: 0.5rem;
	}

	.target {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.target code {
		color: var(--text-primary);
	}

	.muted {
		color: var(--text-muted);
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
	.row-del:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	.row-del {
		width: 1.6rem;
		min-height: 100%;
		border: 1px solid transparent;
		border-radius: 4px;
		background: transparent;
		box-shadow: none;
		color: var(--text-muted);
		font-size: 15px;
		line-height: 1;
		cursor: pointer;
	}

	.row-del:hover {
		background: rgba(220, 38, 38, 0.08);
		border-color: rgba(220, 38, 38, 0.4);
		color: var(--danger);
	}

	.inline-form {
		display: grid;
		gap: 0.3rem;
		margin-top: 0.5rem;
		border: 1px dashed var(--border-strong);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
	}

	.inline-form label {
		font-size: 10.5px;
		color: var(--text-muted);
	}

	.inline-form input {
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

	.file-btn {
		justify-self: start;
		display: inline-flex;
		align-items: center;
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: #ffffff;
		padding: 0.25rem 0.55rem;
		color: var(--text-muted);
		font-size: 11px;
		cursor: pointer;
	}

	.file-btn:hover {
		border-color: #94a3b8;
		background: #f1f5f9;
	}

	.file-btn:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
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
		.btn-primary {
			min-height: 44px;
		}

		.row-del {
			width: 44px;
		}
	}
</style>
