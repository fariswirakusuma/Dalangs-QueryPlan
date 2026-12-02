<script lang="ts">
	// Catalog panel: preset picker, DDL/CSV import and the table editor.
	import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';
	import CatalogEditor from './CatalogEditor.svelte';
	import Panel from './Panel.svelte';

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
</script>

<Panel
	title="Catalog"
	tag={presetName || 'preset'}
	info="Table statistics and indexes the deterministic Wasm cost model reads; presets are static JSON."
>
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
