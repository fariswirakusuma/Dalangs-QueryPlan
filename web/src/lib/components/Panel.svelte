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
		info,
		as = 'section',
		children
	}: {
		title: string;
		tag?: string;
		/** One sentence shown in a tooltip from the ⓘ beside the title. */
		info?: string;
		as?: 'section' | 'article';
		children: Snippet;
	} = $props();
</script>

<svelte:element this={as} class="panel">
	<div class="panel-head">
		<div class="panel-title">
			<h2>{title}</h2>
			{#if info}
				<button type="button" class="info" aria-label={`About ${title}: ${info}`} title={info}>i</button>
			{/if}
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
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1rem 1.1rem;
		box-shadow: var(--shadow-panel);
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
		gap: 0.35rem;
		min-width: 0;
	}
	h2 {
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}
	/* The ⓘ is a hover/focus popover: no click, no state, no layout shift. */
	.info {
		position: relative;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		box-sizing: border-box;
		width: 14px;
		height: 14px;
		padding: 0;
		border: 1px solid var(--border-strong);
		border-radius: 50%;
		background: var(--bg-surface);
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9px;
		font-weight: 700;
		line-height: 1;
		text-transform: none;
		cursor: help;
	}
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		min-width: 0;
		max-width: 100%;
		overflow: hidden;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
