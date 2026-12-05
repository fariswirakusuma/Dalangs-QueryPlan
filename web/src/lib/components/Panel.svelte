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
				<details class="info">
					<summary aria-label={`About ${title}: ${info}`}>i</summary>
					<div class="info-pop" role="note">{info}</div>
				</details>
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
		gap: 0.35rem;
		min-width: 0;
	}
	/* A quiet index tick: measurement-ledger heading, no numbered markers. */
	.panel-title::before {
		content: '';
		flex: none;
		width: 3px;
		height: 12px;
		border-radius: 1px;
		background: #0F766E;
	}
	h2 {
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}
	/* A real disclosure: click, keyboard, and touch all show the explanation. */
	.info {
		position: relative;
		display: inline-flex;
		align-items: center;
	}
	.info summary {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		box-sizing: border-box;
		width: 14px;
		height: 14px;
		padding: 0;
		list-style: none;
		border: 1px solid var(--border-strong);
		border-radius: 50%;
		background: var(--bg-surface);
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9px;
		font-weight: 700;
		line-height: 1;
		text-transform: none;
		cursor: pointer;
	}
	.info summary::-webkit-details-marker {
		display: none;
	}
	.info[open] summary {
		border-color: var(--accent);
		background: var(--accent-soft);
		color: var(--accent-hover);
	}
	.info-pop {
		position: absolute;
		top: calc(100% + 8px);
		left: 0;
		z-index: 30;
		box-sizing: border-box;
		width: min(300px, 78vw);
		border: 1px solid var(--border-strong);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.55rem 0.7rem;
		box-shadow: var(--shadow-raised);
		color: var(--text-primary);
		font-family: var(--sans);
		font-size: 12px;
		font-weight: 400;
		line-height: 1.45;
		text-align: left;
		white-space: normal;
		animation: info-in 140ms var(--ease-out-soft);
	}
	@keyframes info-in {
		from {
			opacity: 0;
			transform: translateY(-3px);
		}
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
