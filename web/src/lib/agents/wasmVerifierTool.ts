// Deterministic verification of a Wasm plan: which node is the bottleneck, what
// the recommended indexes would buy, and the rationale shown when no model slot
// is configured. Pure functions over PlanResult, so the same plan always yields
// the same answer.

import type { PlanResult, PlanSummary } from '#lib/types/plan';
import type { BottleneckResult, OrchestratorResult, ProjectionResult } from './orchestrator';

const ENGINE: Record<string, string> = {
	mysql: 'InnoDB',
	sqlite: 'SQLite',
	duckdb: 'DuckDB',
	tsql: 'T-SQL'
};

// The rewrite verdicts the module emits; each names the SQL change that fixes it.
const REWRITE_RECOMMENDATIONS: Record<string, string> = {
	correlated_subquery: 'decorrelate the scalar/IN subquery into a pre-aggregated JOIN or HashSemiJoin.',
	redundant_join: 'remove the unused joined table(s); they are never referenced outside their ON clause.',
	repeated_subquery_scan: 'materialise the shared CTE/view once and reuse the aggregate instead of rescanning it.',
	unguarded_upsert: 'add WHERE ... IS DISTINCT FROM EXCLUDED... to skip no-op upserts.'
};

export function detectBottleneck(plan: PlanResult, summary?: PlanSummary): BottleneckResult {
	if (summary?.bottleneck) {
		// The module classified this plan; its words win over any heuristic here.
		const kind = summary.bottleneck.toLowerCase();
		const dialect = summary.detected_dialect ?? plan.detected_dialect ?? '';
		const engine = ENGINE[dialect] ?? (dialect ? dialect.toUpperCase() : 'the engine');
		const joins = plan.spec.joins?.length ?? 0;
		return {
			bottleneck: kind,
			detail: summary.bottleneck_detail ?? '',
			root_cause: `${engine} chose ${plan.before.root.op} on ${plan.spec.table} for this predicate set.`,
			join_and_filter_analysis: `${engine}${dialect ? ` (${dialect})` : ''}: ${joins ? `${joins} join(s) from ` : 'single table '}${plan.spec.table}${plan.spec.filterColumn ? `, filtered by ${plan.spec.filterColumn}` : ''}.`,
			anti_patterns: [],
			steps: [
				`Read the Wasm plan: ${plan.before.root.op} on ${plan.spec.table}, total cost ${plan.before.total.toFixed(0)}.`,
				`Module verdict: ${kind}${dialect ? ` (${dialect})` : ''}.`
			]
		};
	}
	// Non-SELECT plans (UPDATE/DELETE/INSERT/DDL) carry the module verdict
	// directly on the result, without a batch summary.
	if (plan.bottleneck_kind) {
		const kind = plan.bottleneck_kind.toLowerCase();
		const dialect = plan.detected_dialect ?? '';
		const engine = ENGINE[dialect] ?? (dialect ? dialect.toUpperCase() : 'the engine');
		return {
			bottleneck: kind,
			detail: plan.bottleneck_detail ?? '',
			root_cause: `${engine} classified the ${plan.before.root.op} path on ${plan.spec.table}.`,
			join_and_filter_analysis: `${engine}${dialect ? ` (${dialect})` : ''}: ${plan.before.root.op} on ${plan.spec.table}${plan.spec.filterColumn ? `, filtered by ${plan.spec.filterColumn}` : ''}.`,
			anti_patterns: [],
			steps: [
				`Read the Wasm plan: ${plan.before.root.op} on ${plan.spec.table}, total cost ${plan.before.total.toFixed(0)}.`,
				`Module verdict: ${kind}${dialect ? ` (${dialect})` : ''}.`
			]
		};
	}
	const joins = plan.spec.joins?.length ?? 0;
	const antiPatterns: string[] = [];
	if (plan.before.root.op === 'SeqScan') antiPatterns.push('full table scan risk');
	if (joins > 0 && plan.before.root.op === 'NestedLoop') antiPatterns.push('nested loop join on multi-table query');
	if ((plan.recommended?.length ?? 0) > 0) antiPatterns.push('missing index on filtered/joined columns');

	const selectivity = plan.spec.selectivity ?? 1;
	const share = plan.before.total > 0 ? (plan.before.root.cost / plan.before.total) * 100 : 0;
	// The ordered trail behind the verdict: deterministic runs show their work,
	// and an LLM run is asked for the same field by its output schema.
	const steps = [
		`Read the Wasm plan: ${plan.before.root.op} on ${plan.spec.table}, total cost ${plan.before.total.toFixed(0)} over ${plan.before.root.pages.toFixed(0)} pages.`,
		`Ranked the nodes by cost: ${plan.before.root.op} holds ${share.toFixed(1)}% of the total (${plan.before.root.cost.toFixed(0)}).`,
		plan.spec.filterColumn
			? `Inspected the predicate: ${plan.spec.filterColumn} with selectivity ${fmtNum(selectivity)}, so ${selectivity < 0.01 ? 'an index probe should beat the scan' : 'a scan may still be the cheaper path'}.`
			: 'Inspected the predicate: no equality filter, so no index can narrow the read set.',
		joins > 0
			? `Inspected the join path: ${joins} join(s) driven by ${plan.before.root.op}, which multiplies inner-loop work.`
			: `Inspected the join path: single-table query on ${plan.spec.table}.`
	];

	if ((plan.recommended?.length ?? 0) > 0 && plan.deltaPercent > 0) {
		return {
			bottleneck: 'missing_index',
			detail: `${plan.recommended!.length} index candidate(s) cut estimated cost by ${plan.deltaPercent.toFixed(1)}% (${plan.before.total.toFixed(0)} → ${plan.after.total.toFixed(0)}).`,
			root_cause: `The planner selected ${plan.before.root.op} because no supporting index covers the filter/join predicate, forcing unnecessary page reads.`,
			join_and_filter_analysis: `Query touches ${plan.spec.table}${joins ? ` with ${joins} join(s)` : ''}${plan.spec.filterColumn ? `, filtered by ${plan.spec.filterColumn}` : ''}; selectivity ${fmtNum(selectivity)}.`,
			anti_patterns: antiPatterns,
			steps: [
				...steps,
				`Conclusion: missing_index — the solver scored ${plan.candidates?.length ?? plan.recommended!.length} candidate(s); the best reaches ${plan.after.total.toFixed(0)} cost, ${plan.deltaPercent.toFixed(1)}% below the baseline.`
			]
		};
	}
	if (joins > 0 && plan.before.root.op === 'NestedLoop') {
		return {
			bottleneck: 'join_strategy',
			detail: `Nested loop over ${joins} join(s) costs ${plan.before.total.toFixed(0)}; no single-column index candidate beat it.`,
			root_cause: 'Join cost dominates because the current access path evaluates joined rows with a nested-loop strategy.',
			join_and_filter_analysis: `${joins} join(s) on ${plan.spec.table}; join/filter selectivity drives row amplification in the inner loop.`,
			anti_patterns: antiPatterns,
			steps: [...steps, 'Conclusion: join_strategy — no index candidate beat the nested loop, so the join order/path itself is the lever.']
		};
	}
	if (plan.before.root.op === 'SeqScan') {
		return {
			bottleneck: 'seq_scan',
			detail: `Sequential scan over ${plan.before.root.pages.toFixed(0)} pages costs ${plan.before.total.toFixed(0)}; no candidate index improved it.`,
			root_cause: 'The query reads pages sequentially because no selective index path was cheaper for the current predicate.',
			join_and_filter_analysis: `Single-table scan on ${plan.spec.table}${plan.spec.filterColumn ? ` with filter ${plan.spec.filterColumn}` : ''}.`,
			anti_patterns: antiPatterns,
			steps: [...steps, 'Conclusion: seq_scan — the predicate is not selective enough for any candidate index to pay for itself.']
		};
	}
	return {
		bottleneck: 'none',
		detail: `The best access path is already ${plan.before.root.op}${plan.before.root.index ? ` on ${plan.before.root.index}` : ''}.`,
		root_cause: 'Current access path is already the cheapest path evaluated by the deterministic cost model.',
		join_and_filter_analysis: `No dominant join/filter bottleneck detected for ${plan.spec.table}.`,
		anti_patterns: antiPatterns,
		steps: [...steps, 'Conclusion: none — the cheapest path already wins, so the recommendation is to leave the plan alone.']
	};
}

export function projectIndexes(plan: PlanResult): ProjectionResult {
	const candidates = plan.candidates ?? [];
	const dialect = plan.detected_dialect || 'postgres';
	const rejectionReason = (c: (typeof candidates)[number]): string | null => {
		if (c.costReductionPct < 5 && c.writeOverheadPct > 15) {
			return `${ENGINE[dialect] ?? 'engine'} write amplification: +${c.writeOverheadPct.toFixed(1)}% maintenance for ${c.costReductionPct.toFixed(1)}% read gain.`;
		}
		if (c.writeOverheadPct > 15) {
			const maintenance: Record<string, string> = {
				mysql: 'InnoDB must update the secondary index and its PK entry on every row change.',
				sqlite: 'SQLite rewrites the index b-tree and rowid entry on every write.',
				duckdb: 'DuckDB zone maps already prune this scan; a columnar index adds write cost only.',
				tsql: 'T-SQL key lookup plus INCLUDE maintenance outweighs the read saving.'
			};
			return `${maintenance[dialect] ?? `${ENGINE[dialect] ?? 'engine'} write penalty`} +${c.writeOverheadPct.toFixed(1)}% write.`;
		}
		if (c.costReductionPct < 5) {
			const lookup: Record<string, string> = {
				mysql: 'InnoDB secondary lookup still needs the PK read-back.',
				sqlite: 'SQLite covering rowid lookup reads the same pages.',
				duckdb: 'DuckDB zone maps already skip the pruned pages.',
				tsql: 'T-SQL key lookup covers the same rows.'
			};
			return `${lookup[dialect] ?? 'Minimal read gain'} (${c.costReductionPct.toFixed(1)}%).`;
		}
		return null;
	};
	const evaluated = candidates.map((c) => {
		const rejected = c.costReductionPct < 5 || c.writeOverheadPct > 15;
		return {
			ddl: c.ddl,
			status: rejected ? 'Rejected' : 'Accepted',
			reason: rejected
				? rejectionReason(c)!
				: `Read gain ${c.costReductionPct.toFixed(1)}% with acceptable write penalty (+${c.writeOverheadPct.toFixed(1)}%).`,
			projectedCost: c.projectedCost,
			costReductionPct: c.costReductionPct,
			estimatedSizeKb: c.estimatedSizeKb,
			writeOverheadPct: c.writeOverheadPct,
			index: c.index
		};
	});
	const accepted = evaluated.filter((c) => c.status === 'Accepted');
	const recs = (accepted.length > 0 ? accepted : evaluated.filter((c) => c.status !== 'Rejected')).map((c) => {
		const idx = c.index as { name: string; table: string; columns: string[]; unique?: boolean };
		return {
			...idx,
			rationale: `Columns ordered for the observed filter/join predicate on ${idx.table} (${idx.columns.join(', ')}); ${c.reason}`
		};
	});
	// Fallback to legacy recommended when no candidates were produced.
	const legacy = (plan.recommended ?? []).map((idx) => ({
		...idx,
		rationale:
			(idx as { rationale?: string }).rationale ??
			`Columns ordered for the observed filter/join predicate on ${idx.table} (${idx.columns.join(', ')}).`
	}));
	const finalRecs = recs.length > 0 ? recs : legacy;
	const fmtKb = (kb: number) => (kb >= 1024 ? `${(kb / 1024).toFixed(1)} MB` : `${kb.toFixed(1)} KB`);
	const steps =
		candidates.length === 0
			? ['The solver produced no index candidate, so the current plan is kept as-is.']
			: [
					`Enumerated ${candidates.length} candidate(s) from the Wasm solver: ${candidates.map((c) => c.index.name).join(', ')}.`,
					...evaluated.map(
						(c) =>
							`${String((c.index as { name?: string }).name ?? 'candidate')}: ${Number(c.costReductionPct).toFixed(1)}% cheaper, ${fmtKb(Number(c.estimatedSizeKb))} of index, +${Number(c.writeOverheadPct).toFixed(1)}% write → ${String(c.status)}.`
					),
					`Applied the acceptance policy (read gain ≥ 5%, write penalty ≤ 15%): accepted ${accepted.length}, rejected ${evaluated.length - accepted.length}.`
				];
	const projection: ProjectionResult = {
		recommended_indexes: finalRecs,
		delta_percent: Number(plan.deltaPercent.toFixed(2)),
		export_sql: plan.exportSql ?? '',
		write_overhead_tradeoff:
			finalRecs.length > 0
				? `Each added index increases INSERT/UPDATE/DELETE maintenance on ${plan.spec.table}; keep only indexes justified by read-cost reduction.`
				: 'No index change recommended; write overhead unchanged.',
		candidates_evaluated: evaluated,
		steps
	};
	return projection;
}

export function composeSummary(
	plan: PlanResult,
	bottleneck: unknown,
	projection: unknown
): OrchestratorResult {
	const detected = bottleneck as Partial<BottleneckResult>;
	const projected = projection as Partial<ProjectionResult>;
	const evaluated = (projected.candidates_evaluated ?? []) as Array<Record<string, unknown>>;
	const accepted = evaluated.filter((c) => c.status === 'Accepted');
	const rejected = evaluated.filter((c) => c.status === 'Rejected');
	const kind = detected.bottleneck ?? 'none';
	const fmtKb = (kb: number) => (kb >= 1024 ? `${(kb / 1024).toFixed(1)} MB` : `${kb.toFixed(1)} KB`);
	const nameOf = (c: Record<string, unknown>) =>
		String((c.index as { name?: string } | undefined)?.name ?? 'index');

	// One line per fact: the header, the bullets and the diagnosis never repeat
	// the same cost-reduction sentence.
	const recommendations: string[] = [];
	const rewriteFix = REWRITE_RECOMMENDATIONS[kind];
	const rewriteOptions = plan.rewrite_options ?? [];
	// The engine's SAFE / ADVANCED drafts are the actionable pair. Their SQL is
	// rendered in the local plan panel; these lines stay short for the summary.
	if (rewriteOptions.length > 0) {
		for (const option of rewriteOptions) {
			recommendations.push(
				`${option.kind}: ${option.title}${option.note ? ` — ${option.note}` : ''}`
			);
		}
	} else if (rewriteFix) {
		recommendations.push(`${kind}: ${rewriteFix}`);
	}
	const hasRewriteAdvice = rewriteOptions.length > 0 || Boolean(rewriteFix);
	if (accepted.length > 0) {
		accepted.forEach((c, index) => {
			const label = !hasRewriteAdvice && index === 0 ? `${kind}: ` : '';
			recommendations.push(
				`${label}add ${nameOf(c)} (${Number(c.costReductionPct).toFixed(1)}% cheaper, ${fmtKb(Number(c.estimatedSizeKb))}, +${Number(c.writeOverheadPct).toFixed(1)}% writes)`
			);
		});
	} else if (evaluated.length === 0 && (projected.recommended_indexes?.length ?? 0) > 0) {
		const names = projected.recommended_indexes!.map((idx) => String(idx.name ?? 'index'));
		recommendations.push(`${hasRewriteAdvice ? '' : `${kind}: `}apply ${names.join(', ')}.`);
	} else if (kind === 'missing_index' && !hasRewriteAdvice) {
		recommendations.push(
			'add a supporting index on the filtered/joined column, or on DuckDB add a sorted/zone-map key and project only the needed columns.'
		);
	} else if (kind === 'write_amplification_reject') {
		recommendations.push('no secondary index; write maintenance on this table outweighs the read gain.');
	} else if (kind === 'full_scan_optimal') {
		recommendations.push('keep the scan; no index beats it at this selectivity.');
	} else if (kind === 'non_sargable_predicate') {
		recommendations.push('rewrite the predicate to a sargable range, then index the bare column.');
	} else if (kind === 'none' && /^(update|delete|insert|merge|ddl)$/i.test(plan.before.root.op)) {
		recommendations.push('simulated write on the ephemeral catalog; nothing executed.');
	} else if (kind === 'none') {
		recommendations.push('no change; the current access path is already cheapest.');
	} else if (evaluated.length > 0) {
		const best = evaluated[0];
		recommendations.push(
			`${kind}: no index recommended; best candidate ${nameOf(best)} buys ${Number(best.costReductionPct).toFixed(1)}% for +${Number(best.writeOverheadPct).toFixed(1)}% writes.`
		);
	} else if (!hasRewriteAdvice) {
		recommendations.push('no index recommended; the current path is retained.');
	}

	const dbaHits = evaluated.filter((c) => {
		const sizeKb = Number(c.estimatedSizeKb ?? 0);
		const write = Number(c.writeOverheadPct ?? 0);
		return c.status === 'Accepted' && (sizeKb > 200 * 1024 || write > 15);
	});
	const dba_audit_required = dbaHits.length > 0;
	const dba_audit_reason = dba_audit_required
		? `Accepted candidate exceeds DBA threshold: ${dbaHits.map((c) => `${nameOf(c)} (${(Number(c.estimatedSizeKb ?? 0) / 1024).toFixed(1)} MB, +${Number(c.writeOverheadPct ?? 0).toFixed(1)}% write)`).join('; ')}.`
		: undefined;

	const maxWrite = evaluated.reduce((max, c) => Math.max(max, Number(c.writeOverheadPct ?? 0)), 0);
	const steps = [
		`Started from the plan_detector verdict: ${kind} — ${detected.detail ?? 'no detail recorded'}.`,
		`Checked the index_projector result: ${evaluated.length} candidate(s) scored by Wasm, ${accepted.length} accepted and ${rejected.length} rejected.`,
		`Compared trade-offs: cost ${plan.before.total.toFixed(0)} → ${plan.after.total.toFixed(0)} against a worst-case write penalty of +${maxWrite.toFixed(1)}%.`,
		dba_audit_required
			? `Escalation required: ${dba_audit_reason}`
			: 'No escalation: every accepted candidate stays under 200 MB and a 15% write penalty.',
		'Emitted EXPLAIN (ANALYZE, BUFFERS) steps so the estimate is confirmed against real statistics.'
	];

	const current = `${plan.before.root.op} on ${plan.spec.table} (${plan.before.total.toFixed(0)})`;
	const changed = plan.deltaPercent > 0;
	const adviceOnly =
		!!REWRITE_RECOMMENDATIONS[kind] ||
		kind === 'non_sargable_predicate' ||
		kind === 'missing_index';

	return {
		plan_summary: changed
			? `${current} → ${plan.after.root.op} (${plan.after.total.toFixed(0)}).`
			: adviceOnly
				? `${current}; ${kind.replace(/_/g, ' ')} advice available.`
				: `${current} retained.`,
		recommendations,
		export_sql: projected.export_sql ?? plan.exportSql ?? '',
		executive_diagnosis:
			detected.root_cause ||
			`Deterministic Wasm scoring keeps ${plan.before.root.op} on ${plan.spec.table} at ${plan.before.total.toFixed(0)}.`,
		tradeoffs: projected.write_overhead_tradeoff ? [projected.write_overhead_tradeoff] : ['No structural trade-off; existing plan retained.'],
		verification_steps: [
			`Run EXPLAIN (ANALYZE, BUFFERS) on the target query before and after applying DDL.`,
			`Validate index impact on representative write workload (INSERT/UPDATE/DELETE throughput).`,
			`Confirm row estimates and selectivity against production statistics.`
		],
		...(dba_audit_required ? { dba_audit_required, dba_audit_reason } : {}),
		accepted_candidates: accepted,
		rejected_candidates: rejected,
		steps
	};
}

function fmtNum(n: number): string {
	if (!Number.isFinite(n)) return String(n);
	if (Number.isInteger(n)) return String(n);
	const abs = Math.abs(n);
	if (abs !== 0 && (abs < 0.001 || abs >= 1_000_000)) return n.toExponential(2);
	return Number(n.toFixed(4)).toString();
}
