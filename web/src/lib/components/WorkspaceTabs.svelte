<script lang="ts">
	// Workspace tab bar. A segmented instrument switch, not navigation: the
	// panels stay mounted so the in-memory session survives a tab change.
	let {
		tabs,
		tab,
		onSelect
	}: {
		tabs: { id: string; label: string }[];
		tab: string;
		onSelect: (id: string) => void;
	} = $props();
</script>

<div class="tabs" role="tablist" aria-label="Workspace">
	{#each tabs as entry (entry.id)}
		<button
			role="tab"
			id={`tab-${entry.id}`}
			aria-selected={tab === entry.id}
			aria-controls={`panel-${entry.id}`}
			class:active={tab === entry.id}
			onclick={() => onSelect(entry.id)}
		>
			{entry.label}
		</button>
	{/each}
</div>

<style>
	/* Scrolls sideways instead of overflowing when the labels are wider than
	   the viewport. */
	.tabs {
		display: flex;
		gap: 0.25rem;
		margin-bottom: 1rem;
		border-bottom: 1px solid #CBD5E1;
		background: #FFFFFF;
		overflow-x: auto;
		white-space: nowrap;
		-webkit-overflow-scrolling: touch;
	}
	.tabs button {
		position: relative;
		border: 0;
		border-bottom: 2px solid transparent;
		border-radius: 0;
		background: transparent;
		box-shadow: none;
		padding: 0.5rem 0.85rem;
		color: #475569;
		font-size: 12px;
		font-weight: 600;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		white-space: nowrap;
		flex: 0 0 auto;
		transition:
			color 160ms ease,
			background-color 160ms ease;
	}
	.tabs button::after {
		content: '';
		position: absolute;
		right: 0.85rem;
		bottom: -1px;
		left: 0.85rem;
		height: 2px;
		background: linear-gradient(90deg, #0f766e, #14b8a6);
		transform: scaleX(0);
		transform-origin: left center;
		transition: transform 180ms var(--ease-out-soft);
	}
	.tabs button.active::after {
		transform: scaleX(1);
	}
	.tabs button:hover:not(.active) {
		color: #0F172A;
	}
	.tabs button.active {
		color: #0F766E;
		font-weight: 600;
	}
	@media (max-width: 768px) {
		.tabs button {
			min-height: 44px;
		}
	}
	/* Phones: a three-column segmented bar, each label on its own cell. */
	@media (max-width: 640px) {
		.tabs {
			display: grid;
			grid-template-columns: repeat(3, minmax(0, 1fr));
			overflow: visible;
			white-space: normal;
		}
		.tabs button {
			min-height: 44px;
			padding: 0.45rem 0.35rem;
			font-size: 10.5px;
			letter-spacing: 0.03em;
			white-space: normal;
			text-align: center;
			line-height: 1.25;
		}
		.tabs button::after {
			left: 0.35rem;
			right: 0.35rem;
		}
	}
</style>
