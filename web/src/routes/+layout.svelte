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
		--bg-canvas: #f6f7f9;
		--bg-surface: #ffffff;
		--bg-subtle: #eceef2;

		--border-crisp: #d0d5dd;
		--border-strong: #98a2b3;

		--text-primary: #111827;
		--text-muted: #4b5563;

		--accent: #0d9488;
		--accent-hover: #0f766e;
		--accent-edge: #115e59;
		--accent-on: #ffffff;
		--accent-soft: rgba(13, 148, 136, 0.09);

		--danger: #dc2626;
		--danger-hover: #b91c1c;
		--ok: #15803d;
		--warn: #b45309;
		--info: #0052cc;

		--mono: "JetBrains Mono", ui-monospace, "SF Mono", Menlo, Consolas, monospace;
		--sans: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;

		--ease-tactile: cubic-bezier(0.2, 0, 0, 1);
		--ease-out-soft: cubic-bezier(0.16, 1, 0.3, 1);

		--shadow-panel: 0 1px 2px rgba(16, 24, 40, 0.05), 0 1px 3px rgba(16, 24, 40, 0.04);
		--shadow-raised: 0 4px 12px rgba(16, 24, 40, 0.08);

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
		color: var(--text-muted);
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
		border: 1px solid var(--border-strong);
		border-radius: 6px;
		background: var(--bg-surface);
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
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.45rem 0.6rem;
	}

	:global(input:focus-visible),
	:global(select:focus-visible),
	:global(textarea:focus-visible) {
		border-color: var(--accent);
		outline: 2px solid var(--accent-soft);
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
</style>
