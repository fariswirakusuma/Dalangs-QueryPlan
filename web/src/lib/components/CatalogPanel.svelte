<script lang="ts">
	// Catalog panel: preset picker, the 3-level tree, DDL/CSV import and the
	// table editor. A script that declares more than 16 databases opens the
	// selective mount picker instead of failing the import.
	import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';
import type { DiscoveredDatabase } from '#lib/types/plan';
	import type { BatchDatabase } from '#lib/types/plan';
	import type { FederatedPreset } from '#lib/catalog/presets';
	import CatalogEditor from './CatalogEditor.svelte';
	import CatalogTree from './CatalogTree.svelte';
	import Panel from './Panel.svelte';

	const MOUNT_LIMIT = 16;

	let {
		catalog,
		presets,
		presetName,
		busy,
		discoveredDatabases = undefined,
		federated = undefined,
		onMountDatabases = undefined,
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
		discoveredDatabases?: DiscoveredDatabase[];
		/** A 3-level catalog from MCP introspection; wins over the preset shape. */
		federated?: BatchDatabase[];
		onMountDatabases?: (names: string[]) => void;
		onSelectPreset: (name: string) => void;
		onParse: (format: 'sql' | 'csv', content: string) => Promise<string | null>;
		onAddTable: (table: CatalogTable) => void;
		onDeleteTable: (name: string) => void;
		onAddIndex: (table: string, index: CatalogIndex) => void;
		onDeleteIndex: (table: string, name: string) => void;
	} = $props();

	// A federated catalog adopted from MCP wins; otherwise the active published
	// preset may carry the full federation metadata. The session catalog itself
	// stays the flat shape the engine reads.
	const activeDatabases = $derived(
		federated ??
			(presets.find((preset) => preset.name === presetName) as FederatedPreset | undefined)?.databases
	);

	let mountOpen = $state(true);
	let mountSelection = $state<string[]>([]);
	let mountedFor = $state('');

	$effect(() => {
		const databases = discoveredDatabases;
		if (!databases || databases.length <= MOUNT_LIMIT) return;
		const key = databases.map((database) => database.name).join('\u0000');
		if (mountedFor === key) return;
		mountedFor = key;
		mountSelection = databases.slice(0, MOUNT_LIMIT).map((database) => database.name);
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
	{#if catalog.tables.length > 0 || activeDatabases?.length}
		<CatalogTree
			{catalog}
			databases={activeDatabases}
			fallbackDatabase={presetName || 'catalog'}
		/>
	{/if}
	<CatalogEditor
		{catalog}
		{presets}
		{presetName}
		{busy}
		{onSelectPreset}
		{onParse}
		{onAddTable}
		{onDeleteTable}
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
		.mount-cancel,
		.mount-confirm {
			min-height: 44px;
		}
	}
</style>
