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
		tone,
		optimal = false
	}: {
		node: PlanNode;
		label: string;
		tone: 'baseline' | 'projected';
		/** The engine retained the scan because no index beats it. */
		optimal?: boolean;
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
	// The root carries the whole plan's cost; each node's share is its badge.
	const totalCost = $derived(Number(nodes[0]?.node.cost) || 0);
	const pct = (n: PlanNode) => {
		const cost = Number(n.cost) || 0;
		if (totalCost <= 0) return '0%';
		const value = Math.min(100, (cost / totalCost) * 100);
		return `${value < 0.1 ? value.toFixed(2) : value.toFixed(1)}%`;
	};
	// A full scan is only a bottleneck when an index would win. On the optimal
	// columnar/no-change path the scan stays neutral instead of pulsing red.
	const dominant = (n: PlanNode) =>
		!optimal && (n.isBottleneck === true || (n.op === 'SeqScan' && !(n.indexName ?? n.index)));
	const optimized = (n: PlanNode) => n.op === 'IndexScan' || n.op === 'IndexOnlyScan';
	const optimalScan = (n: PlanNode) =>
		optimal && n.op === 'SeqScan' && !(n.indexName ?? n.index);
	// Deterministic operator-family tint: index/semi wins teal, hash/merge/join
	// stays slate, sort aggregate is the amber caution. Bottleneck still wins.
	const INDEX_OPS = ['IndexOnlyScan', 'IndexScan', 'BitmapIndexScan', 'HashSemiJoin', 'HashAntiJoin'];
	const HASH_OPS = [
		'HashJoin',
		'MergeJoin',
		'IndexNestedLoopJoin',
		'NestedLoop',
		'CrossJoin',
		'FullJoin',
		'HashAggregate'
	];
	const SORT_OPS = ['Sort', 'SortAggregate'];
	const opTone = (op: string) =>
		INDEX_OPS.includes(op) ? 'op-index' : HASH_OPS.includes(op) ? 'op-hash' : SORT_OPS.includes(op) ? 'op-sort' : '';
</script>

<div class="plan-tree-card" class:single={!node.children?.length}>
	<div class="plan-tree-head">
		<span class="dot" class:bad-dot={tone === 'baseline'} class:good-dot={tone === 'projected'} aria-hidden="true"
		></span>{label}
	</div>
	<svg
		class="plan-svg"
		viewBox={`0 0 ${width} ${height}`}
		width={width}
		height={height}
		role="img"
		aria-label={`${label} execution plan tree`}
	>
		{#each links as e}
			<line x1={e.x1} y1={e.y1} x2={e.x2} y2={e.y2} class="edge" />
		{/each}
		{#each nodes as n}
			{@const share = pct(n.node)}
			<g class="node-group" transform={`translate(${n.x},${n.y})`}>
				<title
					>{nodeMeta(n.node)} — {nodeStats(n.node)}{n.node.order?.length
						? ` · order ${n.node.order.join(', ')}`
						: ''} · {share} of total cost</title
				>
				<rect
					width={n.w}
					height={n.h}
					rx="6"
					class="node-box {opTone(n.node.op)}"
					class:projected={tone === 'projected'}
					class:bottleneck={dominant(n.node)}
					class:optimized={optimized(n.node)}
					class:optimal-scan={optimalScan(n.node)}
				/>
				{#if dominant(n.node) || optimized(n.node) || optimalScan(n.node)}
					<rect
						width="4"
						height={n.h}
						rx="2"
						class="node-accent"
						class:bottleneck={dominant(n.node)}
						class:optimized={optimized(n.node)}
						class:optimal-scan={optimalScan(n.node)}
					/>
				{/if}
				<g class="pct">
					<rect x={n.w - 52} y="7" width="44" height="14" rx="7" class="pct-chip" />
					<text x={n.w - 8} y="17" text-anchor="end" class="pct-text">{share}</text>
				</g>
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
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.6rem;
		min-width: 0;
		overflow-x: auto;
	}
	.plan-tree-card.single {
		max-width: 20rem;
		margin-inline: auto;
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
		margin-inline: auto;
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
	/* Operator family: teal index/semi, slate hash/merge, amber sort. */
	.node-box.op-index {
		fill: #f0fdfa;
		stroke: #0d9488;
	}
	.node-box.op-hash {
		fill: #f8fafc;
		stroke: #64748b;
	}
	.node-box.op-sort {
		fill: #fffbeb;
		stroke: #d97706;
	}
	.node-box.bottleneck {
		fill: #fff1f2;
		stroke: #f43f5e;
		animation: bottleneck 2.2s ease-in-out infinite;
	}
	.node-box.projected.optimized,
	.node-box.optimized {
		fill: #ecfdf5;
		stroke: #10b981;
	}
	.node-box.optimal-scan {
		fill: #f0fdfa;
		stroke: #0d9488;
	}
	/* Only the two operands that carry meaning get a left accent. */
	.node-accent.bottleneck {
		fill: #f43f5e;
	}
	.node-accent.optimized {
		fill: #10b981;
	}
	.node-accent.optimal-scan {
		fill: #0d9488;
	}
	.pct-chip {
		fill: #f8fafc;
		stroke: #e2e8f0;
		stroke-width: 1;
	}
	.pct-text {
		font: 600 9.5px var(--mono, ui-monospace, monospace);
		fill: #475569;
		font-variant-numeric: tabular-nums;
	}
	@keyframes flow {
		to {
			stroke-dashoffset: -16;
		}
	}
	@keyframes bottleneck {
		50% {
			stroke-width: 2.4;
			filter: drop-shadow(0 0 6px rgba(244, 63, 94, 0.35));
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
