<script lang="ts">
	import type { TraceStep } from '#lib/agents/orchestrator';
	import { endpointLabel } from '#lib/agents/inference';
	import { formatDuration } from '#lib/format';

	let { trace }: { trace: TraceStep[] } = $props();

	/** Dense per-call rows: cap the visible list so one agent cannot flood the panel. */
	const TOOL_ROWS = 8;

	function label(mode: TraceStep['mode']): string {
		return mode === 'inference' ? 'LLM SSE' : 'Deterministic Fallback';
	}

	/** One badge that survives an old proxy without X-Resolved-Model. */
	function modelBadge(step: TraceStep): string {
		if (!step.provider) return 'model: local-wasm (fallback)';
		const model = step.model ?? step.requestedModel ?? 'proxy default';
		const origin =
			step.provider === 'byok' ? ' · BYOK' : step.model && !step.requestedModel ? ' · proxy default' : '';
		return `model: ${model}${origin}`;
	}

	/** The agent's own ordered trail, when it reported one (LLM or deterministic). */
	function reasoning(step: TraceStep): string[] {
		const o = step.output as Record<string, unknown> | null;
		const raw = o && typeof o === 'object' ? (o as Record<string, unknown>).steps : undefined;
		return Array.isArray(raw) ? raw.filter((x): x is string => typeof x === 'string' && x.trim() !== '') : [];
	}

	function bullets(step: TraceStep): string[] {
		const o = step.output as Record<string, unknown> | null;
		if (!o || typeof o !== 'object') return [step.summary];
		const out: string[] = [];
		const push = (v: unknown) => {
			if (typeof v === 'string' && v.trim()) out.push(v.trim());
		};
		const pushArr = (v: unknown) => {
			if (Array.isArray(v)) for (const x of v) push(typeof x === 'string' ? x : JSON.stringify(x));
		};

		if (step.agent === 'plan_detector') {
			push(o.root_cause);
			push(o.join_and_filter_analysis);
			pushArr(o.anti_patterns);
			if (out.length === 0) push(o.detail);
		} else if (step.agent === 'index_projector') {
			const recs = Array.isArray(o.recommended_indexes) ? o.recommended_indexes : [];
			for (const r of recs) {
				const rec = r as Record<string, unknown>;
				const cols = Array.isArray(rec.columns) ? rec.columns.join(', ') : '';
				const rationale = typeof rec.rationale === 'string' ? rec.rationale : '';
				push(`${String(rec.name ?? 'index')} on ${String(rec.table ?? '')}(${cols})${rationale ? ` — ${rationale}` : ''}`);
			}
			push(o.write_overhead_tradeoff);
			push(o.query_rewrite_suggestion);
			if (out.length === 0) push(`delta ${String(o.delta_percent ?? '')}%`);
		} else if (step.agent === 'query_orchestrator') {
			push(o.executive_diagnosis);
			pushArr(o.tradeoffs);
			pushArr(o.verification_steps);
			pushArr(o.recommendations);
			if (out.length === 0) push(o.plan_summary);
		} else {
			push(step.summary);
		}
		return out.length > 0 ? out : [step.summary];
	}
</script>

{#if trace.length === 0}
	<p class="empty">Agent invocations appear here, with the mode each one ran in.</p>
{:else}
	<ol class="trace">
		{#each trace as step, i (step.agent + ':' + step.depth + ':' + i)}
			{@const items = bullets(step)}
			{@const trail = reasoning(step)}
			<li class="step-card" class:llm={step.mode === 'inference'}>
				<div class="top-row">
					<span class="agent">{step.agent}</span>
					<span class="badges">
						<span
							class="tag model"
							title={`${step.provider ? endpointLabel(step.provider) : 'Deterministic Fallback'}${step.model ? ` · ${step.model}` : ''}`}
						>
							{modelBadge(step)}
						</span>
						<span class="tag mode" class:llm={step.mode === 'inference'} class:det={step.mode !== 'inference'}>
							{label(step.mode)}
						</span>
						<span class="tag">depth {step.depth}</span>
						<span class="tag num">{formatDuration(step.ms)}</span>
					</span>
				</div>

				{#if step.error}
					<p class="step-error">LLM step failed: {step.error}</p>
				{/if}

				{#if step.tools?.length}
					<ul class="tool-calls">
						{#each step.tools.slice(0, TOOL_ROWS) as tool}
							<li class="tool-row">
								<span class="tool-name">{tool.name}</span>
								<span class="tool-outcome" class:ok={tool.outcome === 'success'} class:bad={tool.outcome === 'failed'} class:warn={tool.outcome === 'refused' || tool.outcome === 'unknown_outcome'}>{tool.outcome}</span>
								<span class="tool-ms num">{formatDuration(tool.ms)}</span>
								{#if tool.detail}
									<span class="tool-detail">{tool.detail}</span>
								{/if}
							</li>
						{/each}
						{#if step.tools.length > TOOL_ROWS}
							<li class="tool-more">+{step.tools.length - TOOL_ROWS} more</li>
						{/if}
					</ul>
				{/if}

				{#if trail.length > 0}
					<details class="reasoning">
						<summary class="subhead">Detailed trace · {trail.length} steps</summary>
						<ol class="steps">
							{#each trail as item}
								<li>{item}</li>
							{/each}
						</ol>
					</details>
				{/if}

				<span class="subhead">Rationale &amp; trade-offs</span>
				<ul class="bullets">
					{#each items as item}
						<li>{item}</li>
					{/each}
				</ul>

				<details class="raw">
					<summary>Inspect raw JSON</summary>
					<pre>{JSON.stringify(step.output ?? {}, null, 2)}</pre>
				</details>
			</li>
		{/each}
	</ol>
{/if}

<style>
	.empty { margin: 0; color: var(--text-muted); font-size: 12px; }

	.trace {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.75rem;
		width: 100%;
		min-width: 0;
	}

	.step-card {
		box-sizing: border-box;
		width: 100%;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.875rem 1rem;
		border: 1px solid var(--border-crisp);
		border-left: 3px solid var(--border-strong);
		border-radius: 6px;
		background: var(--bg-surface);
		animation: step-in 200ms var(--ease-out-soft) both;
	}
	.step-card.llm {
		border-left-color: var(--accent);
	}

	@keyframes step-in {
		from {
			opacity: 0;
			transform: translateY(6px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.step-card {
			animation: none;
		}
	}

	.top-row {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		flex-wrap: wrap;
		gap: 0.5rem 0.75rem;
		min-width: 0;
	}

	.agent {
		font-weight: 600;
		font-family: var(--mono);
		font-size: 12px;
		overflow-wrap: anywhere;
		min-width: 0;
	}

	.badges {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
		justify-content: flex-end;
		min-width: 0;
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
	.tag.mode.llm { color: #4338CA; background: #EEF2FF; border-color: #C7D2FE; font-weight: 600; }
	.tag.mode.det { color: #B45309; background: #FEF3C7; border-color: #FCD34D; font-weight: 600; }
	.tag.model {
		max-width: min(100%, 320px);
		overflow: hidden;
		text-overflow: ellipsis;
		color: var(--text);
	}
	.num { font-variant-numeric: tabular-nums; }

	.step-error {
		margin: 0;
		border: 1px solid #fcd34d;
		border-radius: 6px;
		background: #fffbeb;
		padding: 0.45rem 0.6rem;
		color: #92400e;
		font-size: 11.5px;
		line-height: 1.45;
		overflow-wrap: anywhere;
	}

	.tool-calls {
		margin: 0;
		padding: 0;
		list-style: none;
		display: grid;
		gap: 0.1rem;
		font-family: var(--mono);
		font-size: 11.5px;
		line-height: 1.5;
		min-width: 0;
	}
	.tool-row {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
		min-width: 0;
		white-space: nowrap;
	}
	.tool-name {
		color: var(--text);
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.tool-outcome {
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 600;
		letter-spacing: 0.03em;
		text-transform: uppercase;
		flex: none;
	}
	.tool-outcome.ok { color: #0f766e; }
	.tool-outcome.bad { color: #b91c1c; }
	.tool-outcome.warn { color: #b45309; }
	.tool-ms {
		color: var(--text-muted);
		flex: none;
	}
	.tool-detail {
		overflow: hidden;
		text-overflow: ellipsis;
		color: var(--text-muted);
		min-width: 0;
	}
	.tool-more {
		color: var(--text-muted);
		font-size: 10.5px;
	}

	.subhead {
		display: block;
		margin-bottom: 0.3rem;
		color: #334155;
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	.reasoning {
		min-width: 0;
	}
	.reasoning > summary {
		cursor: pointer;
		user-select: none;
	}
	.reasoning[open] > summary {
		margin-bottom: 0.35rem;
	}
	.steps {
		margin: 0;
		padding-left: 1.35rem;
		display: grid;
		gap: 0.25rem;
		color: #334155;
		font-size: 12px;
		line-height: 1.5;
		overflow-wrap: anywhere;
		min-width: 0;
	}
	.steps li { min-width: 0; overflow-wrap: anywhere; }
	.steps li::marker { color: #0f766e; font-weight: 700; }

	.bullets {
		margin: 0;
		padding-left: 1.1rem;
		display: grid;
		gap: 0.25rem;
		color: #1e293b;
		font-size: 12px;
		line-height: 1.5;
		white-space: normal;
		overflow-wrap: anywhere;
		min-width: 0;
	}
	.bullets li { min-width: 0; overflow-wrap: anywhere; }

	.raw {
		min-width: 0;
	}
	.raw summary {
		cursor: pointer;
		color: var(--text-muted);
		font-size: 11px;
		font-family: var(--mono);
		user-select: none;
	}
	.raw pre {
		margin: 0.4rem 0 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.6rem 0.7rem;
		font-size: 11px;
		line-height: 1.45;
		white-space: pre-wrap;
		word-break: break-word;
		overflow-wrap: anywhere;
		max-height: 14rem;
		overflow-y: auto;
		max-width: 100%;
		box-sizing: border-box;
	}
</style>
