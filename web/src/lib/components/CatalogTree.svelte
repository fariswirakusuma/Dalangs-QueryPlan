<script lang="ts">
	// Three-level catalog tree: Database [dialect] -> Schema -> Table. The labels
	// are qualified `db.schema.table` and the selection is echoed as a breadcrumb.
	import type { Catalog } from '#lib/types/catalog';
	import type { BatchDatabase } from '#lib/types/plan';
	import {
		buildCatalogTree,
		findTable,
		type CatalogTableNode
	} from '#lib/catalog/tree';

	let {
		catalog,
		databases = undefined,
		fallbackDatabase = 'catalog',
		dialect = 'postgres',
		onSelect = () => {}
	}: {
		catalog: Catalog;
		databases?: BatchDatabase[];
		fallbackDatabase?: string;
		dialect?: string;
		onSelect?: (table: CatalogTableNode) => void;
	} = $props();

	const tree = $derived(buildCatalogTree(catalog.tables ?? [], databases, fallbackDatabase, dialect));
	const schemaCount = $derived(tree.reduce((total, db) => total + db.schemas.length, 0));
	const tableCount = $derived(
		tree.reduce(
			(total, db) => total + db.schemas.reduce((sum, schema) => sum + schema.tables.length, 0),
			0
		)
	);

	let selectedLabel = $state<string | null>(null);
	const selected = $derived(findTable(tree, selectedLabel));

	// The first database and its first schema start open; everything else is a
	// click away, so a 67-table preset does not flood the panel.
	let open = $state<Record<string, boolean>>({});
	const defaults = $derived.by(() => {
		const keys = new Set<string>();
		const first = tree[0];
		if (first) {
			keys.add(`db:${first.label}`);
			const schema = first.schemas[0];
			if (schema) keys.add(`schema:${schema.label}`);
		}
		return keys;
	});

	function isOpen(key: string): boolean {
		return open[key] ?? defaults.has(key);
	}

	function toggle(key: string): void {
		open = { ...open, [key]: !isOpen(key) };
	}

	function select(node: CatalogTableNode): void {
		selectedLabel = node.label;
		onSelect(node);
	}
</script>

<div class="catalog-tree">
	<div class="tree-head">
		<span class="tree-title">Catalog tree</span>
		<span class="tree-counts">{tree.length} DB · {schemaCount} schemas · {tableCount} tables</span>
	</div>

	<nav class="breadcrumb" aria-label="Selected table">
		<span class="crumb">All databases</span>
		{#if selected}
			<span class="sep">/</span><span class="crumb">{selected.database}</span>
			<span class="sep">/</span><span class="crumb">{selected.schema}</span>
			<span class="sep">/</span><strong>{selected.table.name}</strong>
		{:else}
			<span class="sep">/</span><span class="muted">select a table</span>
		{/if}
	</nav>

	{#if tree.length === 0 || tableCount === 0}
		<p class="empty">No tables in this catalog.</p>
	{:else}
		<ul class="tree">
			{#each tree as database (database.label)}
				{@const dbKey = `db:${database.label}`}
				<li>
					<button
						class="node database"
						type="button"
						aria-expanded={isOpen(dbKey)}
						onclick={() => toggle(dbKey)}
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
										type="button"
										aria-expanded={isOpen(schemaKey)}
										onclick={() => toggle(schemaKey)}
									>
										<span class="chev" class:open={isOpen(schemaKey)} aria-hidden="true">▸</span>
										<span class="schema-name">{schema.name}</span>
										<span class="count">{schema.tables.length}</span>
									</button>
									{#if isOpen(schemaKey)}
										<ul class="children">
											{#each schema.tables as node (node.label)}
												<li>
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
</div>

<style>
	.catalog-tree {
		margin-bottom: 0.9rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.55rem 0.6rem;
	}

	.tree-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.5rem;
		margin-bottom: 0.4rem;
	}

	.tree-title {
		color: var(--text-muted);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.tree-counts {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
	}

	.breadcrumb {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.2rem;
		margin-bottom: 0.45rem;
		padding-bottom: 0.4rem;
		border-bottom: 1px dashed var(--border-crisp);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.breadcrumb strong {
		color: var(--text-primary);
		font-weight: 600;
	}

	.crumb {
		color: var(--text-muted);
	}

	.sep {
		color: var(--border-strong);
	}

	.muted,
	.empty {
		color: var(--text-muted);
		font-size: 11.5px;
	}

	.empty {
		margin: 0.2rem 0;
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
		padding: 0.2rem 0.25rem;
		color: var(--text-primary);
		text-align: left;
		cursor: pointer;
	}

	.node:hover {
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

	.table {
		flex-direction: column;
		align-items: flex-start;
		gap: 0;
		padding-block: 0.15rem;
	}

	.table.selected {
		background: var(--accent-soft);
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
</style>
