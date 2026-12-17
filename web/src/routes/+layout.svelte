<script lang="ts">
	import { onMount } from 'svelte';
	import { dev } from '$app/env';

	let { children } = $props();

	// The worker only buys an offline boot; a plan still computes without it, so
	// a failed registration must never block the app.
	onMount(() => {
		if (dev || !('serviceWorker' in navigator)) return;
		navigator.serviceWorker.register('/service-worker.js', { type: 'module' }).catch(() => undefined);
	});
</script>

{@render children()}

<!--
	Industrial Light / Swiss Instrument.

	Design tokens and the base reset live here, in the root layout, because they
	must reach the whole document. Everything else is scoped inside the component
	that owns it. Svelte prefixes component selectors with a hash; the rules below
	are explicitly :global so they apply to html/body/elements, which is the one
	case a Svelte style block cannot scope.
-->
<style>
	@import "tailwindcss";

	/* Self-hosted, CSP-safe: default-src 'self' covers same-origin fonts. */
	@font-face {
		font-family: 'Inter';
		font-style: normal;
		font-weight: 400;
		font-display: swap;
		src: url('/fonts/inter-400.woff2') format('woff2');
	}
	@font-face {
		font-family: 'Inter';
		font-style: normal;
		font-weight: 500;
		font-display: swap;
		src: url('/fonts/inter-500.woff2') format('woff2');
	}
	@font-face {
		font-family: 'Inter';
		font-style: normal;
		font-weight: 600;
		font-display: swap;
		src: url('/fonts/inter-600.woff2') format('woff2');
	}
	@font-face {
		font-family: 'Inter';
		font-style: normal;
		font-weight: 700;
		font-display: swap;
		src: url('/fonts/inter-700.woff2') format('woff2');
	}
	@font-face {
		font-family: 'JetBrains Mono';
		font-style: normal;
		font-weight: 400;
		font-display: swap;
		src: url('/fonts/jetbrains-mono-400.woff2') format('woff2');
	}
	@font-face {
		font-family: 'JetBrains Mono';
		font-style: normal;
		font-weight: 500;
		font-display: swap;
		src: url('/fonts/jetbrains-mono-500.woff2') format('woff2');
	}
	@font-face {
		font-family: 'JetBrains Mono';
		font-style: normal;
		font-weight: 600;
		font-display: swap;
		src: url('/fonts/jetbrains-mono-600.woff2') format('woff2');
	}

	:global(:root) {
		--bg-canvas: #F4F5F7;
		--bg-surface: #FFFFFF;
		--bg-subtle: #F8FAFC;

		--border-crisp: rgba(203, 213, 225, 0.8);
		--border-strong: #94A3B8;

		--text-primary: #0F172A;
		--text-muted: #475569;

		--accent: #0F766E;
		--accent-hover: #115E59;
		--accent-edge: #0F766E;
		--accent-on: #FFFFFF;
		--accent-soft: rgba(15, 118, 110, 0.1);

		--danger: #DC2626;
		--danger-hover: #B91C1C;
		--ok: #15803D;
		--warn: #B45309;
		--info: #0369A1;

		--mono: 'JetBrains Mono', 'IBM Plex Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
		--sans: 'Inter', 'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif;

		--ease-tactile: cubic-bezier(0.2, 0, 0, 1);
		--ease-out-soft: cubic-bezier(0.16, 1, 0.3, 1);

		--shadow-panel: 0 1px 2px rgba(15, 23, 42, 0.05), 0 8px 24px -18px rgba(15, 23, 42, 0.35);
		--shadow-raised: 0 2px 4px rgba(15, 23, 42, 0.06), 0 18px 42px -24px rgba(15, 23, 42, 0.42);

		color-scheme: light;
	}

	:global(*),
	:global(*::before),
	:global(*::after) {
		box-sizing: border-box;
	}

	:global(html),
	:global(body) {
		margin: 0;
	}

	:global(body) {
		min-height: 100dvh;
		background-color: var(--bg-canvas);
		color: var(--text-primary);
		font-family: var(--sans);
		font-size: 14px;
		line-height: 1.5;
		-webkit-font-smoothing: antialiased;
	}

	:global(h1),
	:global(h2),
	:global(h3) {
		margin: 0;
		font-weight: 600;
		letter-spacing: -0.01em;
	}

	:global(a) {
		color: var(--info);
	}

	:global(code),
	:global(pre),
	:global(kbd) {
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
	}
	:global(.font-mono) {
		font-family: var(--mono) !important;
	}
	:global(.tag.model) {
		font-family: var(--mono) !important;
		font-variant-numeric: tabular-nums;
	}

	:global(label) {
		display: block;
		margin-bottom: 0.35rem;
		color: #475569;
		font-size: 12px;
		font-weight: 500;
		letter-spacing: normal;
		text-transform: none;
	}

	/* Base controls: components add variants and layout only. */
	:global(button),
	:global(input),
	:global(select),
	:global(textarea) {
		font: inherit;
		color: inherit;
	}

	:global(button) {
		cursor: pointer;
		border: 1px solid var(--border-crisp);
		border-radius: 4px;
		background: #FFFFFF;
		color: #1E293B;
		padding: 0.5rem 0.85rem;
		font-size: 12.5px;
		font-weight: 600;
		letter-spacing: 0.005em;
		box-shadow:
			inset 0 1px 0 #fff,
			0 1px 0 rgba(15, 23, 42, 0.04);
		transition:
			transform 80ms var(--ease-tactile),
			background-color 120ms ease,
			border-color 120ms ease,
			color 120ms ease,
			box-shadow 120ms ease;
	}

	:global(button:hover:not(:disabled)) {
		border-color: var(--text-muted);
	}

	:global(button:active:not(:disabled)) {
		transform: translateY(1px);
	}

	:global(button:focus-visible) {
		outline: 2px solid #0f766e;
		outline-offset: 2px;
	}

	:global(button:disabled) {
		cursor: not-allowed;
		opacity: 0.55;
	}

	:global(input),
	:global(select),
	:global(textarea) {
		width: 100%;
		border: 1px solid #94A3B8;
		border-radius: 6px;
		background: #F8FAFC;
		color: #0F172A;
		padding: 0.45rem 0.6rem;
	}

	:global(input:focus-visible),
	:global(select:focus-visible),
	:global(textarea:focus-visible) {
		border-color: #0F766E;
		outline: 2px solid rgba(15, 118, 110, 0.2);
		outline-offset: 0;
	}

	:global(textarea) {
		min-height: 120px;
		resize: vertical;
		font-family: var(--mono);
		font-size: 12.5px;
		line-height: 1.6;
		font-variant-numeric: tabular-nums;
	}

	:global(:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: 1px;
	}

	/* Functional motion is opt-out, never decorative. */
	@media (prefers-reduced-motion: reduce) {
		:global(*),
		:global(*::before),
		:global(*::after) {
			animation-duration: 0.001ms !important;
			animation-iteration-count: 1 !important;
			transition-duration: 0.001ms !important;
			scroll-behavior: auto !important;
		}
	}

	/* --- Industrial light enterprise shared surfaces ---------------------- */
	:global(pre) {
		margin: 0.5rem 0;
		border: 1px solid #94A3B8;
		border-radius: 6px;
		background: #F8FAFC;
		padding: 0.6rem 0.7rem;
		color: #0F172A;
		font-size: 11.5px;
		line-height: 1.5;
		overflow-x: auto;
	}
	:global(code) {
		color: #0F172A;
	}
	:global(.panel) {
		background: #ffffff !important;
		border-color: rgba(203, 213, 225, 0.8) !important;
		border-top: 2px solid #CBD5E1 !important;
		border-radius: 6px !important;
		box-shadow:
			var(--shadow-panel),
			inset 0 1px 0 #FFFFFF !important;
		transition:
			box-shadow 180ms var(--ease-out-soft),
			border-color 180ms var(--ease-out-soft);
	}
	@media (hover: hover) {
		:global(.panel:hover) {
			border-color: #94A3B8 !important;
			box-shadow:
				var(--shadow-raised),
				inset 0 1px 0 #FFFFFF !important;
		}
	}
	:global(.panel-head) {
		margin: -1rem -1.1rem 0.85rem !important;
		padding: 0.6rem 1.1rem !important;
		border-bottom: 1px solid #E2E8F0 !important;
		border-radius: 6px 6px 0 0;
		background: #F8FAFC;
	}
	:global(.panel-head h2) {
		color: #0F172A !important;
		font-size: 13px !important;
		font-weight: 600 !important;
		letter-spacing: normal !important;
		text-transform: none !important;
	}
	:global(thead th) {
		background: transparent !important;
		color: var(--text-muted) !important;
		border-color: var(--border-crisp) !important;
		letter-spacing: normal !important;
		text-transform: none !important;
	}
	:global(tbody td) {
		background: #FFFFFF;
		border-color: #E2E8F0 !important;
		color: #0F172A;
	}
	:global(tbody tr:hover td) {
		background: #F8FAFC;
	}
	:global(.tag) {
		background: transparent !important;
		border-color: transparent !important;
		color: var(--text-muted) !important;
	}
	:global(.tag.mode.llm) {
		background: transparent !important;
		border-color: transparent !important;
		color: #4338CA !important;
	}
	:global(.tag.mode.det) {
		background: transparent !important;
		border-color: transparent !important;
		color: #B45309 !important;
	}
	:global(.backdrop) {
		background: rgba(15, 23, 42, 0.45) !important;
	}
	:global(.modal) {
		background: #FFFFFF !important;
		border: 1px solid #CBD5E1 !important;
		color: #0F172A;
	}
	:global(.modal h2),
	:global(.modal h3) {
		color: #0F172A;
	}
	:global(.modal .detail),
	:global(.modal .hint) {
		color: #334155;
	}
	:global(button.secondary),
	:global(button.ghost),
	:global(button.refresh),
	:global(button.copy) {
		background: #FFFFFF;
		border: 1px solid #CBD5E1;
		color: #1E293B;
		box-shadow:
			inset 0 1px 0 #fff,
			0 2px 0 #E2E8F0;
	}
	:global(button.secondary:hover:not(:disabled)),
	:global(button.ghost:hover:not(:disabled)),
	:global(button.refresh:hover:not(:disabled)),
	:global(button.copy:hover:not(:disabled)) {
		border-color: #0F766E;
		color: #0F766E;
	}
	:global(button.secondary:active:not(:disabled)),
	:global(button.ghost:active:not(:disabled)),
	:global(button.refresh:active:not(:disabled)),
	:global(button.copy:active:not(:disabled)) {
		transform: translateY(1px);
		box-shadow: inset 0 1px 0 #fff;
	}
	:global(button.primary) {
		background: #0F766E;
		color: #FFFFFF;
		border: 1px solid #0B5D57;
		box-shadow:
			inset 0 1px 0 rgba(255, 255, 255, 0.18),
			0 2px 0 #0B5D57;
	}
	:global(button.primary:hover:not(:disabled)) {
		background: #115E59;
		border-color: #0B5D57;
	}
	:global(button.primary:active:not(:disabled)) {
		transform: translateY(1px);
		box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.18);
	}
	:global(.fallback-banner) {
		background: #FFFBEB !important;
		border-color: #F59E0B !important;
		color: #92400E !important;
	}
	:global(.error[role='alert']) {
		background: #FEF2F2 !important;
		border-color: #FCA5A5 !important;
		color: #B91C1C !important;
	}
</style>
