<script lang="ts">
	import type { RunResult } from '#lib/agents/orchestrator';
	import type { CatalogIndex } from '#lib/types/catalog';
	import type { PlanNode } from '#lib/types/plan';

	let {
		result,
		onApplyIndex
	}: {
		result: RunResult | null;
		onApplyIndex?: (index: CatalogIndex) => void;
	} = $props();

	const rows = (value: number) => {
		if (value >= 1000) return value.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (value >= 1) return value.toFixed(2);
		return value === 0 ? '0' : value.toPrecision(2);
	};

	// Bars are relative to the more expensive plan so the shrink is the message.
	const width = (value: number, max: number) => (max <= 0 ? 0 : Math.max(2, (value / max) * 100));

	const nodeLabel = (n: PlanNode) => n.op;
	const nodeMeta = (n: PlanNode) => {
		const target = n.table ?? n.relation;
		const idx = n.indexName ?? n.index;
		return idx ? `${target} · ${idx}` : target;
	};
	const nodeMetaFull = (n: PlanNode) => nodeMeta(n);
	// Tree nodes need a shorter number than the tables: a tiny row estimate such as
	// 0.000014 becomes 1.4e-5 so the whole line fits the box.
	const compact = (v: number) => {
		if (v >= 1000) return v.toLocaleString('en-US', { maximumFractionDigits: 0 });
		if (v >= 1) return v.toFixed(2);
		if (v === 0) return '0';
		return v < 0.001 ? v.toExponential(1) : v.toPrecision(2);
	};
	const nodeStats = (n: PlanNode) => `rows ${compact(n.estimatedRows ?? n.rows)} · cost ${compact(n.cost)}`;

	// SVG <text> never wraps, so each label is cut to the node's inner width.
	// 11px monospace is ~6.8 user units per glyph; the full text stays in <title>.
	const CHAR_W = 6.8;
	const fit = (s: string, w: number) => {
		const max = Math.max(4, Math.floor((w - 20) / CHAR_W));
		return s.length > max ? `${s.slice(0, max - 1)}…` : s;
	};

	const fmtSize = (kb: number) => (kb >= 1024 ? `${(kb / 1024).toFixed(1)} MB` : `${kb.toFixed(1)} KB`);

	function flatNodes(n: PlanNode | undefined, depth = 0): Array<{ node: PlanNode; depth: number }> {
		if (!n) return [];
		const out: Array<{ node: PlanNode; depth: number }> = [{ node: n, depth }];
		for (const c of n.children ?? []) out.push(...flatNodes(c, depth + 1));
		return out;
	}

	type LayoutNode = { node: PlanNode; x: number; y: number; w: number; h: number; children: LayoutNode[] };
	const NW = 200, NH = 62, GX = 24, GY = 36;
	function layoutTree(node: PlanNode, depth = 0, offset = 0): { root: LayoutNode; width: number } {
		const children = (node.children ?? []).map((c) => layoutTree(c, depth + 1));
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
		return { root: { node, x, y, w: NW, h: NH, children: laidChildren }, width };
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
	function treeSvg(node: PlanNode | undefined, _tone: 'baseline' | 'projected') {
		if (!node) return null;
		const laid = layoutTree(node);
		const nodes = flattenLayout(laid.root);
		const maxY = Math.max(...nodes.map((n) => n.y + n.h));
		return { width: Math.max(laid.width, NW), height: maxY + 8, nodes, edges: edges(laid.root) };
	}
</script>

{#if !result}
	<div class="kpi-grid">
		<div class="kpi">
			<span class="kpi-label">Baseline cost</span>
			<span class="kpi-value font-mono tabular-nums">—</span>
		</div>
		<div class="kpi">
			<span class="kpi-label">Projected cost</span>
			<span class="kpi-value font-mono tabular-nums">—</span>
		</div>
		<div class="kpi">
			<span class="kpi-label">Estimated savings</span>
			<span class="kpi-value font-mono tabular-nums">—</span>
		</div>
	</div>
	<p class="muted">Run a query to see the estimated plan, the projected plan, and where the cost sits.</p>
{:else}
	<div class="head">
		<div class="paths">
			<span class="tag">{result.plan.before.root.op}</span>
			<span class="arrow" aria-hidden="true">→</span>
			<span class="tag ok">{result.plan.after.root.op}</span>
		</div>
		<span class="delta" class:down={result.plan.deltaPercent > 0}>
			{result.plan.deltaPercent.toFixed(1)}% cheaper
		</span>
	</div>

	<p class="summary">{result.summary.plan_summary}</p>

	<div class="bars">
		<div class="bar-row">
			<span class="bar-label">before</span>
			<div class="track">
				<div class="fill before" style="width: {width(result.plan.before.total, result.plan.before.total)}%"></div>
			</div>
			<span class="bar-value">{rows(result.plan.before.total)}</span>
		</div>
		<div class="bar-row">
			<span class="bar-label">after</span>
			<div class="track">
				<div class="fill after" style="width: {width(result.plan.after.total, result.plan.before.total)}%"></div>
			</div>
			<span class="bar-value">{rows(result.plan.after.total)}</span>
		</div>
	</div>

	{#if result.plan.planTree}
		{@const base = treeSvg(result.plan.planTree.baseline, 'baseline')}
		{@const proj = treeSvg(result.plan.planTree.projected, 'projected')}
		<h3>Execution plan tree</h3>
		<div class="plan-trees">
			<div class="plan-tree-card">
				<div class="plan-tree-head"><span class="dot bad-dot" aria-hidden="true"></span>Baseline</div>
				{#if base}
					<svg class="plan-svg" viewBox={`0 0 ${base.width} ${base.height}`} width="100%" height={base.height} role="img" aria-label="Baseline execution plan tree">
						{#each base.edges as e}
							<line x1={e.x1} y1={e.y1} x2={e.x2} y2={e.y2} class="edge" />
						{/each}
						{#each base.nodes as n}
							<g transform={`translate(${n.x},${n.y})`}>
								<title>{nodeMetaFull(n.node)} — {nodeStats(n.node)}</title>
								<rect width={n.w} height={n.h} rx="6" class="node-box" class:bottleneck={n.node.isBottleneck} />
								<text x="10" y="20" class="node-op">{n.node.op}</text>
								<text x="10" y="35" class="node-meta">{fit(nodeMeta(n.node), n.w)}</text>
								<text x="10" y="50" class="node-stats">{fit(nodeStats(n.node), n.w)}</text>
							</g>
						{/each}
					</svg>
				{/if}
			</div>
			<div class="plan-tree-card">
				<div class="plan-tree-head"><span class="dot good-dot" aria-hidden="true"></span>Projected</div>
				{#if proj}
					<svg class="plan-svg" viewBox={`0 0 ${proj.width} ${proj.height}`} width="100%" height={proj.height} role="img" aria-label="Projected execution plan tree">
						{#each proj.edges as e}
							<line x1={e.x1} y1={e.y1} x2={e.x2} y2={e.y2} class="edge" />
						{/each}
						{#each proj.nodes as n}
							<g transform={`translate(${n.x},${n.y})`}>
								<title>{nodeMetaFull(n.node)} — {nodeStats(n.node)}</title>
								<rect width={n.w} height={n.h} rx="6" class="node-box projected" class:optimized={n.node.op === 'IndexScan' || n.node.op === 'IndexOnlyScan'} />
								<text x="10" y="20" class="node-op">{n.node.op}</text>
								<text x="10" y="35" class="node-meta">{fit(nodeMeta(n.node), n.w)}</text>
								<text x="10" y="50" class="node-stats">{fit(nodeStats(n.node), n.w)}</text>
							</g>
						{/each}
					</svg>
				{/if}
			</div>
		</div>
	{/if}

	{#if result.plan.candidates?.length}
		<h3>Ranked index candidates</h3>
		<div class="table-scroll">
			<table class="candidates">
				<thead>
					<tr>
						<th>DDL</th>
						<th class="num font-mono tabular-nums">Cost reduction</th>
						<th class="num font-mono tabular-nums">Index size</th>
						<th class="num font-mono tabular-nums">Write penalty</th>
						<th>Action</th>
					</tr>
				</thead>
				<tbody>
					{#each result.plan.candidates as c}
						<tr>
							<td class="ddl-cell"><code>{c.ddl}</code></td>
							<td class="num font-mono tabular-nums">{c.costReductionPct.toFixed(1)}%</td>
							<td class="num font-mono tabular-nums">{fmtSize(c.estimatedSizeKb)}</td>
							<td class="num font-mono tabular-nums">+{c.writeOverheadPct.toFixed(1)}%</td>
							<td><button class="apply-btn" onclick={() => onApplyIndex?.(c.index)}>Apply to Catalog</button></td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}

	<div class="table-scroll">
		<table>
			<thead>
				<tr>
					<th>Plan</th>
					<th>Access path</th>
					<th class="num font-mono tabular-nums">Rows</th>
					<th class="num font-mono tabular-nums">Pages</th>
					<th class="num font-mono tabular-nums">Cost</th>
				</tr>
			</thead>
			<tbody>
				<tr>
					<td>before</td>
					<td class="path">
						{result.plan.before.root.op} · {result.plan.before.root.relation}
						{#if result.plan.before.root.index}<span class="muted"> on {result.plan.before.root.index}</span>{/if}
					</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.before.root.rows)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.before.root.pages)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.before.total)}</td>
				</tr>
				<tr>
					<td>after</td>
					<td class="path">
						{result.plan.after.root.op} · {result.plan.after.root.relation}
						{#if result.plan.after.root.index}<span class="muted"> on {result.plan.after.root.index}</span>{/if}
					</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.after.root.rows)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.after.root.pages)}</td>
					<td class="num font-mono tabular-nums">{rows(result.plan.after.total)}</td>
				</tr>
			</tbody>
		</table>
	</div>

	<h3>Lowered plan spec</h3>
	<pre>{JSON.stringify(result.plan.spec, null, 2)}</pre>

	<h3>Bottleneck · {result.bottleneck.bottleneck}</h3>
	<p class="detail">{result.bottleneck.detail}</p>

	{#if result.summary.recommendations.length > 0}
		<h3>Recommendations</h3>
		<ul>
			{#each result.summary.recommendations as item}
				<li>{item}</li>
			{/each}
		</ul>
	{/if}

	{#if result.summary.export_sql}
		<h3>Exported DDL</h3>
		<pre>{result.summary.export_sql.trim()}</pre>
	{/if}
{/if}

<style>
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.paths {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.arrow {
		color: var(--border-strong);
	}

	.tag {
		display: inline-flex;
		align-items: center;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.tag.ok {
		border-color: rgba(21, 128, 61, 0.45);
		background: rgba(21, 128, 61, 0.07);
		color: var(--ok);
	}

	.delta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 12px;
		font-variant-numeric: tabular-nums;
	}

	.delta.down {
		color: var(--ok);
		font-weight: 600;
	}

	.summary {
		margin: 0.6rem 0 0.75rem;
	}

	/* Cost comparison: the shrink is the story, so it animates on one easing. */
	.bars {
		display: grid;
		gap: 0.35rem;
		margin-bottom: 0.9rem;
	}

	.bar-row {
		display: grid;
		grid-template-columns: 3.5rem minmax(0, 1fr) 6.5rem;
		align-items: center;
		gap: 0.5rem;
	}

	.bar-label,
	.bar-value {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		font-variant-numeric: tabular-nums;
	}

	.bar-value {
		color: var(--text-primary);
		text-align: right;
	}

	.track {
		height: 8px;
		border-radius: 2px;
		background: var(--bg-subtle);
		overflow: hidden;
	}

	.fill {
		height: 100%;
		transition: width 280ms cubic-bezier(0.16, 1, 0.3, 1);
	}

	.fill.before {
		background: var(--border-strong);
	}

	.fill.after {
		background: var(--accent);
	}

	.muted {
		color: var(--text-muted);
	}

	.kpi-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
		gap: 0.5rem;
		margin-bottom: 0.75rem;
	}

	.kpi {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.5rem 0.6rem;
	}

	.kpi-label {
		color: var(--text-muted);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.kpi-value {
		color: var(--text-primary);
		font-size: 18px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}

	.table-scroll {
		overflow-x: auto;
	}

	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 12.5px;
	}

	th,
	td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.35rem 0.4rem;
		text-align: left;
	}

	th {
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.num {
		text-align: right;
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
	}

	.path {
		font-family: var(--mono);
	}

	.detail {
		margin: 0.3rem 0 0;
		font-size: 12px;
	}

	h3 {
		margin: 0.9rem 0 0.3rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	pre {
		margin: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
		max-width: 100%;
		box-sizing: border-box;
		white-space: pre-wrap;
		word-break: break-word;
	}

	ul {
		margin: 0.3rem 0 0;
		padding-left: 1.1rem;
		font-size: 12px;
		overflow-wrap: anywhere;
	}

	.plan-trees {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
		gap: 0.75rem;
		margin: 0.4rem 0 0.9rem;
	}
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
	.dot { width: 8px; height: 8px; border-radius: 999px; display: inline-block; }
	.bad-dot { background: #d97706; }
	.good-dot { background: #0d9488; }
	.plan-svg { display: block; max-width: 100%; height: auto; }
	.edge { stroke: var(--border-strong); stroke-width: 1.5; }
	.node-box { fill: var(--bg-surface); stroke: var(--border-crisp); stroke-width: 1.2; }
	.node-box.bottleneck { fill: #fff7ed; stroke: #ea580c; }
	.node-box.projected.optimized { fill: #f0fdfa; stroke: #0d9488; }
	.node-op { font: 600 12px var(--mono, ui-monospace, monospace); fill: var(--text-primary); }
	.node-meta { font: 11px var(--mono, ui-monospace, monospace); fill: var(--text-muted); }
	.node-stats { font: 10px var(--mono, ui-monospace, monospace); fill: var(--text-muted); }
	.candidates code { font-size: 11px; white-space: pre-wrap; word-break: break-word; }
	.ddl-cell { max-width: 320px; }
	.apply-btn {
		border: 1px solid #0d9488;
		border-radius: 6px;
		background: #f0fdfa;
		color: #0f766e;
		padding: 0.25rem 0.5rem;
		font-size: 11px;
		font-weight: 600;
		cursor: pointer;
		white-space: nowrap;
	}
	.apply-btn:hover { background: #ccfbf1; }

	@media (prefers-reduced-motion: reduce) {
		.fill {
			transition: none;
		}
	}
</style>
