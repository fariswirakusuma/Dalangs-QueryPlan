<script lang="ts">
	// App bar: identity, the live network/inference badges, and the two
	// cross-cutting actions (inference settings, MCP discovery).
	import DalangsLogo from './DalangsLogo.svelte';

	let {
		status,
		runtimeLabel,
		onOpenSettings,
		onDiscoverMcp
	}: {
		status: string;
		runtimeLabel: string;
		onOpenSettings: () => void;
		onDiscoverMcp: () => void;
	} = $props();
</script>

<header class="w-full bg-[#131C2E] text-[#F8FAFC] border-b border-[#1E293B]">
	<div class="shell header-inner h-14 flex items-center justify-between">
		<div class="flex items-center gap-3">
			<DalangsLogo />
			<span class="text-base font-semibold tracking-tight text-[#F8FAFC]">Dalangs QueryPlan</span>
			<span
				class="header-subtitle hidden sm:inline-block text-xs font-mono text-[#94A3B8] border-l border-[#334155] pl-3"
				>Browser-Native Multi-Agent SQL Optimizer</span
			>
		</div>
		<div class="flex items-center gap-3">
			<span
				class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-mono
					{status === 'ready'
					? 'border-[#99F6E4] bg-[#F0FDFA] text-[#0F766E]'
					: status === 'error'
						? 'border-[#FCA5A5] bg-[#FEF2F2] text-[#DC2626]'
						: 'border-[#334155] bg-[#1E293B] text-[#94A3B8]'}"
			>
				{status === 'ready' ? 'network validated' : status}
			</span>
			<span
				class="runtime-badge inline-flex items-center rounded-full border border-[#334155] bg-[#1E293B] px-2.5 py-0.5 text-xs font-mono text-[#E2E8F0]"
			>
				{runtimeLabel}
			</span>
			<button class="header-btn" onclick={onOpenSettings}>Inference</button>
			<button
				class="header-btn disabled:opacity-40 disabled:cursor-not-allowed"
				onclick={onDiscoverMcp}
				disabled={status !== 'ready'}
			>
				MCP
			</button>
		</div>
	</div>
</header>

<style>
	/* Fluid industrial container: full width up to 1440px with thin,
	   proportional side gutters. No Bootstrap, no fixed 12-column grid. */
	.shell {
		width: 100%;
		max-width: 1440px;
		margin-inline: auto;
		padding-inline: clamp(0.75rem, 2vw, 1.5rem);
	}
	.header-btn {
		display: inline-flex;
		align-items: center;
		background-color: #1e293b;
		color: #f8fafc;
		border: 1px solid #334155;
		padding: 0.375rem 0.75rem;
		border-radius: 6px;
		font-size: 0.75rem;
		font-weight: 500;
		transition: background-color 0.15s ease;
		cursor: pointer;
	}
	.header-btn:hover:not(:disabled) {
		background-color: #334155;
	}
	@media (max-width: 768px) {
		.header-inner {
			flex-wrap: wrap;
			height: auto;
			padding-block: 0.5rem;
			gap: 0.5rem;
		}
		.header-subtitle,
		.runtime-badge {
			display: none;
		}
		.header-btn {
			min-height: 44px;
		}
	}
</style>
