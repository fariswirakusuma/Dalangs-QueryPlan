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
		border-bottom: 1px solid #1E293B;
		background: #0F172A;
		overflow-x: auto;
		white-space: nowrap;
		-webkit-overflow-scrolling: touch;
	}
	.tabs button {
		border: 0;
		border-bottom: 2px solid transparent;
		border-radius: 0;
		background: transparent;
		padding: 0.5rem 0.85rem;
		color: #94A3B8;
		font-size: 12px;
		font-weight: 600;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		white-space: nowrap;
		flex: 0 0 auto;
	}
	.tabs button:hover:not(.active) {
		color: #F8FAFC;
	}
	.tabs button.active {
		border-bottom-color: #38BDF8;
		color: #38BDF8;
		font-weight: 600;
	}
	@media (max-width: 768px) {
		.tabs button {
			min-height: 44px;
		}
	}
</style>
