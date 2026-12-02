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
		<h2>{title}</h2>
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
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1rem 1.1rem;
		box-shadow: var(--shadow-panel);
	}
	.panel-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		margin-bottom: 0.85rem;
		padding-bottom: 0.6rem;
		border-bottom: 1px solid var(--bg-subtle);
	}
	h2 {
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}
</style>
