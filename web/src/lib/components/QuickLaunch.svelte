<script lang="ts">
	// Quick launch: one button per published preset, jumping to the workbench.
	import type { Preset } from '#lib/types/catalog';
	import Panel from './Panel.svelte';

	let { presets, onLaunchPreset }: { presets: Preset[]; onLaunchPreset: (name: string) => void } = $props();

	const presetCopy: Record<string, { blurb: string; meta: string }> = {
		ecommerce: { blurb: '5M orders · multi-table JOIN & filter latency', meta: '4 tables' },
		airlines: { blurb: 'Flights + bookings · date ranges & aggregations', meta: '3 tables' },
		campus: { blurb: 'Students + courses · nested loops & index projection', meta: '3 tables' },
		warehouse: { blurb: 'star schema · 99M-row facts & deep joins', meta: '67 tables' }
	};
</script>

<Panel as="article" title="Quick launch" tag="preset → query workspace">
	<div class="preset-buttons">
		{#each presets as preset (preset.name)}
			{@const copy = presetCopy[preset.name] ?? {
				blurb: `${preset.tables.length} tables`,
				meta: `${preset.tables.length} tables`
			}}
			<button class="preset" onclick={() => onLaunchPreset(preset.name)}>
				<span class="preset-name">{preset.display_name ?? preset.name}</span>
				<span class="preset-blurb">{copy.blurb}</span>
				<span class="preset-meta">{copy.meta} · Click to load →</span>
			</button>
		{/each}
	</div>
</Panel>

<style>
	.preset-buttons {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	.preset {
		display: grid;
		gap: 0.15rem;
		text-align: left;
		padding: 0.6rem 0.8rem;
		min-width: 12rem;
		transition:
			border-color 120ms ease,
			box-shadow 120ms ease;
	}
	.preset:hover {
		border-color: #0d9488;
		box-shadow: var(--shadow-panel);
	}
	.preset-name {
		font-weight: 600;
		font-size: 13px;
	}
	.preset-blurb {
		color: var(--text-muted);
		font-size: 11.5px;
		line-height: 1.3;
	}
	.preset-meta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}
</style>
