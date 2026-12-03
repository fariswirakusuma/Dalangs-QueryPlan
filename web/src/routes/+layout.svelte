<script lang="ts">
	let { children } = $props();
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

	:global(:root) {
		--bg-canvas: #0B1120;
		--bg-surface: #111827;
		--bg-subtle: #162032;

		--border-crisp: #1E293B;
		--border-strong: #334155;

		--text-primary: #F8FAFC;
		--text-muted: #94A3B8;

		--accent: #38BDF8;
		--accent-hover: #7DD3FC;
		--accent-edge: #0284C7;
		--accent-on: #0B1120;
		--accent-soft: rgba(56, 189, 248, 0.14);

		--danger: #DC2626;
		--danger-hover: #EF4444;
		--ok: #34D399;
		--warn: #FBBF24;
		--info: #38BDF8;

		--mono: "JetBrains Mono", ui-monospace, "SF Mono", Menlo, Consolas, monospace;
		--sans: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;

		--ease-tactile: cubic-bezier(0.2, 0, 0, 1);
		--ease-out-soft: cubic-bezier(0.16, 1, 0.3, 1);

		--shadow-panel: 0 4px 12px rgba(0, 0, 0, 0.35);
		--shadow-raised: 0 8px 24px rgba(0, 0, 0, 0.45);

		color-scheme: dark;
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
		background: var(--bg-canvas);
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

	:global(label) {
		display: block;
		margin-bottom: 0.35rem;
		color: #94A3B8;
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.06em;
		text-transform: uppercase;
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
		border: 1px solid #334155;
		border-radius: 6px;
		background: #1E293B;
		color: #E2E8F0;
		padding: 0.45rem 0.85rem;
		font-weight: 500;
		transition:
			transform 80ms var(--ease-tactile),
			background-color 120ms ease,
			border-color 120ms ease,
			color 120ms ease;
	}

	:global(button:hover:not(:disabled)) {
		border-color: var(--text-muted);
	}

	:global(button:active:not(:disabled)) {
		transform: translateY(1px);
	}

	:global(button:disabled) {
		cursor: not-allowed;
		opacity: 0.55;
	}

	:global(input),
	:global(select),
	:global(textarea) {
		width: 100%;
		border: 1px solid #334155;
		border-radius: 6px;
		background: #090D16;
		color: #F8FAFC;
		padding: 0.45rem 0.6rem;
	}

	:global(input:focus-visible),
	:global(select:focus-visible),
	:global(textarea:focus-visible) {
		border-color: #38BDF8;
		outline: 2px solid rgba(56, 189, 248, 0.3);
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

	/* --- Industrial dark console shared surfaces ------------------------- */
	:global(pre) {
		margin: 0.5rem 0;
		border: 1px solid #334155;
		border-radius: 6px;
		background: #090D16;
		padding: 0.6rem 0.7rem;
		color: #F8FAFC;
		font-size: 11.5px;
		line-height: 1.5;
		overflow-x: auto;
	}
	:global(code) {
		color: #E2E8F0;
	}
	:global(.panel) {
		background: #111827 !important;
		border-color: #1E293B !important;
		border-radius: 6px !important;
		box-shadow: var(--shadow-panel) !important;
	}
	:global(.panel-head) {
		margin: -1rem -1.1rem 0.85rem !important;
		padding: 0.6rem 1.1rem !important;
		border-bottom: 1px solid #1E293B !important;
		border-radius: 6px 6px 0 0;
		background: #162032;
	}
	:global(.panel-head h2) {
		color: #F1F5F9 !important;
		font-size: 11.5px !important;
		letter-spacing: 0.06em !important;
	}
	:global(thead th) {
		background: #162032 !important;
		color: #94A3B8 !important;
		border-color: #1E293B !important;
	}
	:global(tbody td) {
		background: #111827;
		border-color: #1E293B !important;
		color: #F8FAFC;
	}
	:global(tbody tr:hover td) {
		background: #1E293B;
	}
	:global(.tag) {
		background: #1E293B !important;
		border-color: #334155 !important;
		color: #CBD5E1 !important;
	}
	:global(.tag.mode.llm) {
		background: rgba(56, 189, 248, 0.14) !important;
		border-color: rgba(56, 189, 248, 0.4) !important;
		color: #38BDF8 !important;
	}
	:global(.tag.mode.det) {
		background: rgba(251, 191, 36, 0.12) !important;
		border-color: rgba(251, 191, 36, 0.35) !important;
		color: #FBBF24 !important;
	}
	:global(.backdrop) {
		background: rgba(2, 6, 23, 0.72) !important;
	}
	:global(.modal) {
		background: #111827 !important;
		border: 1px solid #334155 !important;
		color: #F8FAFC;
	}
	:global(.modal h2),
	:global(.modal h3) {
		color: #F8FAFC;
	}
	:global(.modal .detail),
	:global(.modal .hint) {
		color: #CBD5E1;
	}
	:global(button.secondary),
	:global(button.ghost),
	:global(button.refresh),
	:global(button.copy) {
		background: #1E293B;
		border: 1px solid #334155;
		color: #E2E8F0;
	}
	:global(.fallback-banner) {
		background: rgba(251, 191, 36, 0.08) !important;
		border-color: rgba(251, 191, 36, 0.35) !important;
		color: #FDE68A !important;
	}
	:global(.error[role='alert']) {
		background: rgba(239, 68, 68, 0.1) !important;
		border-color: rgba(239, 68, 68, 0.4) !important;
		color: #FCA5A5 !important;
	}
</style>
