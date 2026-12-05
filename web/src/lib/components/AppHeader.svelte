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
			<span
				class="header-subtitle hidden lg:inline-block text-xs font-mono text-[#94A3B8] border-l border-[#334155] pl-3"
				>SQL execution plan optimizer</span
			>
		</div>
		<div class="flex items-center gap-3">
			<span
				class="readout status-readout border font-mono
					{status === 'ready'
					? 'border-[#10B981] bg-[#10B981]/15 text-[#34D399]'
					: status === 'error'
						? 'border-[#EF4444] bg-[#EF4444]/15 text-[#F87171]'
						: 'border-[#334155] bg-[#1E293B] text-[#94A3B8]'}"
			>
				{status === 'ready' ? 'network validated' : status}
			</span>
			<span
				class="readout runtime-readout runtime-badge border border-[#334155] bg-[#1E293B] font-mono text-[#E2E8F0]"
			>
				<span class="runtime-dot" class:on={runtimeLabel.startsWith('inference')} aria-hidden="true"></span>
				{runtimeLabel}
			</span>
			<span class="readout-sep" aria-hidden="true"></span>
			<button class="header-btn" onclick={onOpenSettings}>
				<svg
					class="header-icon"
					viewBox="0 0 16 16"
					stroke="currentColor"
					stroke-width="1.6"
					fill="none"
					aria-hidden="true"
				>
					<path d="M2 4h12M2 8h12M2 12h12" />
					<circle cx="10.5" cy="4" r="1.4" />
					<circle cx="5.5" cy="8" r="1.4" />
					<circle cx="11.5" cy="12" r="1.4" />
				</svg>
				Inference
			</button>
			<button
				class="header-btn disabled:opacity-40 disabled:cursor-not-allowed"
				onclick={onDiscoverMcp}
				disabled={status !== 'ready'}
			>
				<svg
					class="header-icon"
					viewBox="0 0 16 16"
					stroke="currentColor"
					stroke-width="1.6"
					fill="none"
					aria-hidden="true"
				>
					<rect x="3.5" y="5.5" width="9" height="6" rx="1.5" />
					<path d="M6 5.5V2.8M10 5.5V2.8" />
				</svg>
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
		width: 5px;
		height: 5px;
		border-radius: 1px;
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
	/* Readouts are instruments, not pills: square corners, tabular label voice. */
	.readout {
		display: inline-flex;
		align-items: center;
		border-radius: 3px;
		padding: 0.28rem 0.55rem;
		font-size: 10.5px;
		font-weight: 600;
		letter-spacing: 0.07em;
		text-transform: uppercase;
		white-space: nowrap;
	}
	.runtime-readout {
		gap: 0.35rem;
	}
	.readout-sep {
		width: 1px;
		height: 20px;
		flex: none;
		background: #334155;
	}
	.header-icon {
		width: 13px;
		height: 13px;
		flex: none;
	}
	.header-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		background: linear-gradient(180deg, #1e293b, #172033);
		color: #f8fafc;
		border: 1px solid #334155;
		padding: 0.4rem 0.72rem;
		border-radius: 3px;
		font-size: 12px;
		font-weight: 600;
		box-shadow:
			inset 0 1px 0 rgba(255, 255, 255, 0.06),
			0 2px 0 #0b1220;
		transition:
			background 0.15s ease,
			border-color 0.15s ease,
			transform 0.15s var(--ease-tactile),
			box-shadow 0.15s ease;
		cursor: pointer;
	}
	.header-btn:hover:not(:disabled) {
		border-color: #0d9488;
		background: #1e293b;
		transform: translateY(-1px);
	}
	.header-btn:active:not(:disabled) {
		transform: translateY(1px);
		box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.06);
	}
	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: #10B981;
		box-shadow: 0 0 0 3px rgba(16, 185, 129, 0.18);
		animation: status-pulse 1.8s ease-in-out infinite;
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
		.runtime-badge,
		.readout-sep {
			display: none;
		}
		.header-btn {
			min-height: 44px;
		}
	}
</style>
