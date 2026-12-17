<script lang="ts">
	// Panel chrome: one heading row with an optional tag, then the content.
	// Owning the border and heading here keeps every section visually identical.
	//
	// `as` exists because the E2E suite counts `section.panel` in the
	// optimization tab; the overview and audit cards stay `article`.
	import type { Snippet } from 'svelte';

	let {
		title,
		tag,
		as = 'section',
		children
	}: {
		title: string;
		tag?: string;
		as?: 'section' | 'article';
		children: Snippet;
	} = $props();
</script>

<svelte:element this={as} class="panel">
	<div class="panel-head">
		<div class="panel-title">
			<h2>{title}</h2>
		</div>
		{#if tag}<span class="tag">{tag}</span>{/if}
	</div>
	{@render children()}
</svelte:element>

<style>
	.panel {
		box-sizing: border-box;
		width: 100%;
		min-width: 0;
		border: 1px solid var(--border-crisp);
		border-top: 2px solid #CBD5E1;
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 1rem 1.1rem;
		box-shadow:
			var(--shadow-panel),
			inset 0 1px 0 #FFFFFF;
	}
	.panel-head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.35rem 1rem;
		margin-bottom: 0.85rem;
		padding-bottom: 0.6rem;
		border-bottom: 1px solid var(--bg-subtle);
	}
	.panel-title {
		display: flex;
		align-items: center;
		min-width: 0;
	}
	h2 {
		color: var(--text-primary);
		font-size: 13px;
		font-weight: 600;
		letter-spacing: normal;
		text-transform: none;
	}
	.tag {
		min-width: 0;
		max-width: 100%;
		overflow: hidden;
		border: 0;
		border-radius: 0;
		background: transparent;
		padding: 0;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11.5px;
		font-weight: 400;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
