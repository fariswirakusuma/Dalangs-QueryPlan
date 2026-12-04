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

<header class="w-full text-[#F8FAFC] border-b border-[#1E293B]">
	<div class="shell header-inner h-14 flex items-center justify-between">
		<div class="flex items-center gap-3">
			<DalangsLogo />
			<span class="pulse" aria-hidden="true"></span>
			<span class="text-base font-semibold tracking-tight text-[#F8FAFC]">Dalangs QueryPlan</span>
			<span class="spec hidden lg:inline">PROFILE 0.3 · WASM + SSE</span>
			<span
				class="header-subtitle hidden xl:inline-block text-xs font-mono text-[#94A3B8] border-l border-[#334155] pl-3"
				>Browser-Native Multi-Agent SQL Reasoner &amp; Cost Workbench</span
			>
		</div>
		<div class="flex items-center gap-3">
			<span
				class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-mono
					{status === 'ready'
					? 'border-[#10B981] bg-[#10B981]/15 text-[#34D399]'
					: status === 'error'
						? 'border-[#EF4444] bg-[#EF4444]/15 text-[#F87171]'
						: 'border-[#334155] bg-[#1E293B] text-[#94A3B8]'}"
			>
				{status === 'ready' ? 'network validated' : status}
			</span>
			<span
				class="runtime-badge inline-flex items-center gap-1.5 rounded-full border border-[#334155] bg-[#1E293B] px-2.5 py-0.5 text-xs font-mono text-[#E2E8F0]"
			>
				<span class="runtime-dot" class:on={runtimeLabel.startsWith('inference')} aria-hidden="true"></span>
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
	header {
		background:
			linear-gradient(105deg, #0b1220 0%, #0f172a 46%, #122033 100%);
		box-shadow: 0 1px 0 rgba(148, 163, 184, 0.12), 0 8px 24px -20px rgba(0, 0, 0, 0.8);
	}
	.shell {
		width: 100%;
		max-width: 1440px;
		margin-inline: auto;
		padding-inline: clamp(0.75rem, 2vw, 1.5rem);
	}
	.runtime-dot {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: #64748b;
		transition: background-color 160ms ease, box-shadow 160ms ease;
	}
	.runtime-dot.on {
		background: #34d399;
		box-shadow: 0 0 0 3px rgba(52, 211, 153, 0.16);
		animation: runtime-pulse 1.8s ease-in-out infinite;
	}
	@keyframes runtime-pulse {
		50% {
			opacity: 0.55;
		}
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
	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: #10B981;
		box-shadow: 0 0 0 3px rgba(16, 185, 129, 0.18);
		animation: status-pulse 1.8s ease-in-out infinite;
	}
	.spec {
		border-left: 1px solid #334155;
		padding-left: 0.6rem;
		color: #94A3B8;
		font-family: var(--mono);
		font-size: 10.5px;
		letter-spacing: 0.08em;
	}
	@keyframes status-pulse {
		50% {
			opacity: 0.45;
		}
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
