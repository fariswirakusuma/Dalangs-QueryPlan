<script lang="ts">
	// One execution plan tree, laid out as an SVG.
	//
	// SVG <text> never wraps, so each label is cut to the node's inner width
	// (11px monospace is ~6.8 user units per glyph). The full text stays in
	// <title>, so truncation never hides information.
	import type { PlanNode } from '#lib/types/plan';

	let {
		node,
		label,
		tone
	}: {
		node: PlanNode;
		label: string;
		tone: 'baseline' | 'projected';
	} = $props();

	const nodeMeta = (n: PlanNode) => {
		const target = n.table ?? n.relation;
		const idx = n.indexName ?? n.index;
		return idx ? `${target} · ${idx}` : target;
	};

	// A tiny row estimate such as 0.000014 becomes 1.4e-5 so the line fits.
	const compact = (v: number) => {
		if (v >= 1000) return v.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (v >= 1) return v.toFixed(2);
		if (v === 0) return '0';
		return v < 0.001 ? v.toExponential(1) : v.toPrecision(2);
	};
	const nodeStats = (n: PlanNode) => `rows ${compact(n.estimatedRows ?? n.rows)} · cost ${compact(n.cost)}`;

	const CHAR_W = 6.8;
	const fit = (s: string, w: number) => {
		const max = Math.max(4, Math.floor((w - 20) / CHAR_W));
		return s.length > max ? `${s.slice(0, max - 1)}…` : s;
	};

	type LayoutNode = { node: PlanNode; x: number; y: number; w: number; h: number; children: LayoutNode[] };
	const NW = 200,
		NH = 62,
		GX = 24,
		GY = 36;

	function layoutTree(n: PlanNode, depth = 0, offset = 0): { root: LayoutNode; width: number } {
		const children = (n.children ?? []).map((c) => layoutTree(c, depth + 1));
		let width = NW;
		if (children.length) {
			width = children.reduce((a, c) => a + c.width, 0) + GX * (children.length - 1);
			width = Math.max(width, NW);
		}
		let cx = offset;
		const laidChildren: LayoutNode[] = [];
		for (const c of children) {
			const child = shift(c.root, cx, 0);
			laidChildren.push(child);
			cx += c.width + GX;
		}
		const x = offset + (width - NW) / 2;
		const y = depth * (NH + GY);
		return { root: { node: n, x, y, w: NW, h: NH, children: laidChildren }, width };
	}

	function shift(n: LayoutNode, dx: number, dy: number): LayoutNode {
		return { ...n, x: n.x + dx, y: n.y + dy, children: n.children.map((c) => shift(c, dx, dy)) };
	}

	function flattenLayout(n: LayoutNode): LayoutNode[] {
		return [n, ...n.children.flatMap(flattenLayout)];
	}

	function edges(n: LayoutNode): Array<{ x1: number; y1: number; x2: number; y2: number }> {
		const out: Array<{ x1: number; y1: number; x2: number; y2: number }> = [];
		for (const c of n.children) {
			out.push({ x1: n.x + n.w / 2, y1: n.y + n.h, x2: c.x + c.w / 2, y2: c.y });
			out.push(...edges(c));
		}
		return out;
	}

	const laid = $derived(layoutTree(node));
	const nodes = $derived(flattenLayout(laid.root));
	const links = $derived(edges(laid.root));
	const width = $derived(Math.max(laid.width, NW));
	const height = $derived(Math.max(...nodes.map((n) => n.y + n.h)) + 8);
</script>

<div class="plan-tree-card">
	<div class="plan-tree-head">
		<span class="dot" class:bad-dot={tone === 'baseline'} class:good-dot={tone === 'projected'} aria-hidden="true"
		></span>{label}
	</div>
	<svg
		class="plan-svg"
		viewBox={`0 0 ${width} ${height}`}
		width="100%"
		height={height}
		role="img"
		aria-label={`${label} execution plan tree`}
	>
		{#each links as e}
			<line x1={e.x1} y1={e.y1} x2={e.x2} y2={e.y2} class="edge" />
		{/each}
		{#each nodes as n}
			<g class="node-group" transform={`translate(${n.x},${n.y})`}>
				<title>{nodeMeta(n.node)} — {nodeStats(n.node)}</title>
				{#if tone === 'baseline'}
					<rect width={n.w} height={n.h} rx="6" class="node-box" class:bottleneck={n.node.isBottleneck} />
				{:else}
					<rect
						width={n.w}
						height={n.h}
						rx="6"
						class="node-box projected"
						class:optimized={n.node.op === 'IndexScan' || n.node.op === 'IndexOnlyScan'}
					/>
				{/if}
				<text x="10" y="20" class="node-op">{n.node.op}</text>
				<text x="10" y="35" class="node-meta">{fit(nodeMeta(n.node), n.w)}</text>
				<text x="10" y="50" class="node-stats">{fit(nodeStats(n.node), n.w)}</text>
			</g>
		{/each}
	</svg>
</div>

<style>
	.plan-tree-card {
		border: 1px solid var(--border-crisp);
		border-radius: 8px;
		background: var(--bg-subtle);
		padding: 0.6rem;
		min-width: 0;
		overflow-x: auto;
	}
	.plan-tree-head {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin-bottom: 0.45rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}
	.dot {
		width: 8px;
		height: 8px;
		border-radius: 999px;
		display: inline-block;
	}
	.bad-dot {
		background: #d97706;
	}
	.good-dot {
		background: #0d9488;
	}
	.plan-svg {
		display: block;
		max-width: 100%;
		height: auto;
	}
	.edge {
		stroke: #0f766e;
		stroke-width: 1.5;
		stroke-dasharray: 4 4;
		animation: flow 1.8s linear infinite;
	}
	.node-group {
		cursor: default;
	}
	.node-box {
		fill: #ffffff;
		stroke: #cbd5e1;
		stroke-width: 1.2;
		transition:
			fill 160ms ease,
			stroke 160ms ease,
			stroke-width 160ms ease,
			filter 160ms ease;
	}
	.node-group:hover .node-box {
		stroke: var(--accent);
		stroke-width: 2;
		filter: drop-shadow(0 4px 10px rgba(15, 118, 110, 0.18));
	}
	.node-box.bottleneck {
		fill: #fffbeb;
		stroke: #f59e0b;
		animation: bottleneck 2.2s ease-in-out infinite;
	}
	.node-box.projected.optimized {
		fill: #ecfdf5;
		stroke: #0f766e;
	}
	@keyframes flow {
		to {
			stroke-dashoffset: -16;
		}
	}
	@keyframes bottleneck {
		50% {
			stroke-width: 2.4;
			filter: drop-shadow(0 0 6px rgba(245, 158, 11, 0.35));
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.edge,
		.node-box.bottleneck {
			animation: none;
		}
	}
	.node-op {
		font: 600 12px var(--mono, ui-monospace, monospace);
		fill: var(--text-primary);
	}
	.node-meta {
		font: 11px var(--mono, ui-monospace, monospace);
		fill: var(--text-muted);
	}
	.node-stats {
		font: 10px var(--mono, ui-monospace, monospace);
		fill: var(--text-muted);
	}
</style>
