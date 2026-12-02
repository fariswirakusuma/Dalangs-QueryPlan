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
				<button type="button" class="info" aria-label={`About ${title}: ${info}`} data-tip={info}>i</button>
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
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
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
	.info::after {
		content: attr(data-tip);
		position: absolute;
		top: calc(100% + 8px);
		left: 0;
		z-index: 20;
		box-sizing: border-box;
		width: max-content;
		max-width: 300px;
		border: 1px solid var(--border-strong);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.55rem 0.7rem;
		box-shadow: 0 10px 28px rgba(17, 24, 39, 0.16);
		color: var(--text);
		font-family: var(--sans, inherit);
		font-size: 12px;
		font-weight: 400;
		letter-spacing: 0;
		line-height: 1.45;
		text-align: left;
		white-space: normal;
		visibility: hidden;
		opacity: 0;
		transition: opacity 120ms ease;
		pointer-events: none;
	}
	.info:hover::after,
	.info:focus-visible::after {
		visibility: visible;
		opacity: 1;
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
