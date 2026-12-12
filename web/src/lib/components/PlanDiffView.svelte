<script lang="ts">
	// The plan result view: cost comparison, both plan trees, ranked candidates,
	// the lowered spec and the summary. Each block is its own component.
	import type { RunResult } from '#lib/agents/orchestrator';
	import type { ApplyIndexResult } from '#lib/agents/session.svelte';
	import type { CatalogIndex } from '#lib/types/catalog';
	import type { PlanCandidate, PlanSummary } from '#lib/types/plan';
	import CandidatesTable from './CandidatesTable.svelte';
	import ExecutionPlanTreeSvg from './ExecutionPlanTreeSvg.svelte';
	import PlanCostPanel from './PlanCostPanel.svelte';
	import { bottleneckLabel, bottleneckTone } from '#lib/format';

	let {
		result,
		onApplyIndex,
		appliedIndexes = [],
		appliedCandidates = [],
		summaryBytes = null,
		planSummaries = []
	}: {
		result: RunResult | null;
		onApplyIndex?: (index: CatalogIndex) => ApplyIndexResult | null | Promise<ApplyIndexResult | null>;
		appliedIndexes?: string[];
		appliedCandidates?: PlanCandidate[];
		/** plan_summary_bytes the module reported for the batch this result came from. */
		summaryBytes?: number | null;
		planSummaries?: PlanSummary[];
	} = $props();

	// A rejected candidate leaves the plan intact: one "current" tree is the
	// honest view, not two identical panels.
	const changed = $derived((result?.plan.deltaPercent ?? 0) > 0);
	// The engine retained the plan because no index beats it: the tree must not
	// paint the scan as a problem.
	const retainedOptimal = $derived(
		!changed &&
			(result?.bottleneck.bottleneck === 'full_scan_optimal' ||
				result?.bottleneck.bottleneck === 'none')
	);
	const kindTone = $derived(bottleneckTone(result?.bottleneck.bottleneck ?? ''));
	const warnings = $derived(result?.plan.warnings ?? []);
	const candidateRows = $derived(
		result
			? [
					...(result.plan.candidates ?? []),
					...appliedCandidates.filter(
						(entry) =>
							!(result.plan.candidates ?? []).some((candidate) => candidate.index.name === entry.index.name)
					)
				]
			: []
	);

	const rewriteSql = $derived(result?.plan.rewrite_sql?.trim() ?? '');
	const rewriteOptions = $derived(result?.plan.rewrite_options ?? []);
	let copied = $state(false);
	let copiedRewrite = $state(false);
	let copiedOption = $state(-1);
	async function copyDdl() {
		const sql = result?.summary.export_sql?.trim();
		if (!sql) return;
		try {
			await navigator.clipboard.writeText(sql);
			copied = true;
			setTimeout(() => (copied = false), 1500);
		} catch {
			// Clipboard permission can be denied; the SQL stays selectable below.
		}
	}
	async function copyRewrite() {
		if (!rewriteSql) return;
		try {
			await navigator.clipboard.writeText(rewriteSql);
			copiedRewrite = true;
			setTimeout(() => (copiedRewrite = false), 1500);
		} catch {
			// The SQL stays selectable below when the clipboard is denied.
		}
	}
	async function copyOption(sql: string | undefined, index: number) {
		if (!sql) return;
		try {
			await navigator.clipboard.writeText(sql);
			copiedOption = index;
			setTimeout(() => (copiedOption = -1), 1500);
		} catch {
			// The SQL stays selectable below when the clipboard is denied.
		}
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
	<PlanCostPanel
		plan={result.plan}
		summary={result.summary.plan_summary}
		bottleneck={result.bottleneck.bottleneck}
		{summaryBytes}
		{planSummaries}
	/>

	{#if result.plan.planTree}
		<h3>Execution plan tree</h3>
		{#if changed}
			<div class="plan-trees">
				<ExecutionPlanTreeSvg
					node={result.plan.planTree.baseline}
					label="Baseline"
					tone="baseline"
					optimal={retainedOptimal}
				/>
				<ExecutionPlanTreeSvg
					node={result.plan.planTree.projected}
					label="Projected"
					tone="projected"
					optimal={retainedOptimal}
				/>
			</div>
		{:else}
			<div class="plan-trees single">
				<ExecutionPlanTreeSvg
					node={result.plan.planTree.baseline}
					label="Current plan"
					tone="projected"
					optimal={retainedOptimal}
				/>
			</div>
		{/if}
	{/if}

	<CandidatesTable
		candidates={candidateRows}
		{onApplyIndex}
		baselineCost={result.plan.before.total}
		{appliedIndexes}
	/>

	{#if warnings.length > 0}
		<h3>Index cleanup</h3>
		<ul class="cleanup">
			{#each warnings as warning}
				<li>
					{warning.message}{#if warning.kind === 'REDUNDANT_INDEX' && warning.ddl}<code>{warning.ddl}</code>{/if}
				</li>
			{/each}
		</ul>
	{/if}

	<h3 class="bottleneck-head {kindTone}">Bottleneck · {bottleneckLabel(result.bottleneck.bottleneck)}</h3>
	<p class="detail">{result.bottleneck.detail}</p>

	{#if result.summary.recommendations.length > 0}
		<h3>Recommendations</h3>
		<ul>
			{#each result.summary.recommendations as item}
				<li>{item}</li>
			{/each}
		</ul>
	{/if}

	{#if rewriteOptions.length > 0}
		<h3>Rewrite options</h3>
		<div class="rewrite-options">
			{#each rewriteOptions as option, index}
				<section class="rewrite-option {option.kind}">
					<header class="rewrite-head">
						<span class="tag">{option.kind === 'safe' ? 'SAFE' : 'ADVANCED'}</span>
						<strong>{option.title}</strong>
						{#if option.sql}
							<button type="button" class="copy" onclick={() => copyOption(option.sql, index)}>
								{copiedOption === index ? 'Copied!' : 'Copy SQL'}
							</button>
						{/if}
					</header>
					{#if option.note}<p class="muted rewrite-note">{option.note}</p>{/if}
					{#if option.sql}<pre>{option.sql}</pre>{/if}
				</section>
			{/each}
		</div>
	{:else if rewriteSql}
		<div class="ddl-head">
			<h3>Rewritten query</h3>
			<button type="button" class="copy" onclick={copyRewrite}>{copiedRewrite ? 'Copied!' : 'Copy SQL'}</button>
		</div>
		<p class="muted rewrite-note">Deterministic rewrite from the parsed statement. Review it before running.</p>
		<pre>{rewriteSql}</pre>
	{/if}

	{#if result.summary.export_sql}
		<div class="ddl-head">
			<h3>Exported DDL</h3>
			<button type="button" class="copy" onclick={copyDdl}>{copied ? 'Copied!' : 'Copy DDL'}</button>
		</div>
		<pre>{result.summary.export_sql.trim()}</pre>
	{/if}
{/if}

<style>
	.muted {
		color: var(--text-muted);
	}
	.ddl-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}
	.copy {
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.2rem 0.5rem;
		color: #1e293b;
		font-size: 11.5px;
		font-weight: 600;
		cursor: pointer;
	}
	.copy:hover {
		background: var(--bg-subtle);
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
		border: 1px solid rgba(203, 213, 225, 0.8);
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
	.detail {
		margin: 0.3rem 0 0;
		font-size: 12px;
	}
	.rewrite-note {
		margin: 0 0 0.35rem;
		font-size: 11.5px;
	}
	.rewrite-options {
		display: grid;
		gap: 0.55rem;
		grid-template-columns: repeat(auto-fit, minmax(22rem, 1fr));
		margin-bottom: 0.75rem;
	}
	.rewrite-option {
		border: 1px solid var(--border-crisp);
		border-left: 3px solid #0f766e;
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.55rem 0.65rem;
		min-width: 0;
	}
	.rewrite-option.advanced {
		border-left-color: #b45309;
	}
	.rewrite-head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.4rem;
		margin-bottom: 0.2rem;
	}
	.rewrite-head strong {
		font-size: 12px;
		flex: 1;
		min-width: 10rem;
	}
	.rewrite-option .copy {
		margin-left: auto;
	}
	.rewrite-option pre {
		margin-top: 0.35rem;
		max-height: 18rem;
		overflow: auto;
	}
	h3 {
		margin: 0.9rem 0 0.3rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	h3.bottleneck-head {
		color: #475569;
	}
	h3.bottleneck-head.bad {
		color: #be123c;
	}
	h3.bottleneck-head.warn {
		color: #b45309;
	}
	h3.bottleneck-head.ok {
		color: #0f766e;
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
	.cleanup li {
		margin-bottom: 0.25rem;
	}
	.cleanup li:last-child {
		margin-bottom: 0;
	}
	.cleanup code {
		display: block;
		margin-top: 0.2rem;
		padding: 0.15rem 0.35rem;
		border: 1px solid var(--border-crisp);
		border-radius: 4px;
		background: var(--bg-subtle);
		font-family: var(--mono);
		font-size: 11px;
	}
	.plan-trees {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
		gap: 0.75rem;
		margin: 0.4rem 0 0.9rem;
	}
	.plan-trees.single {
		grid-template-columns: minmax(0, 1fr);
	}
</style>
