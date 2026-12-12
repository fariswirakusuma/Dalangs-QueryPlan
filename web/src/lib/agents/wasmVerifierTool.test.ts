import { describe, expect, it } from 'vitest';
import type { PlanResult, PlanSummary } from '#lib/types/plan';
import { composeSummary, detectBottleneck, projectIndexes } from './wasmVerifierTool';

const plan = {
	before: {
		root: { op: 'SeqScan', relation: 'orders', rows: 5_000_000, pages: 10_000, cost: 500_000 },
		total: 500_000
	},
	after: {
		root: { op: 'IndexScan', relation: 'orders', rows: 20, pages: 4, cost: 12 },
		total: 12
	},
	deltaPercent: 99.99,
	recommended: [{ name: 'idx_orders_customer_id', table: 'orders', columns: ['customer_id'] }],
	exportSql: 'CREATE INDEX idx_orders_customer ON orders (customer_id);\n',
	spec: { table: 'orders', filterColumn: 'customer_id', selectivity: 0.000004 }
} as unknown as PlanResult;

const summary: PlanSummary = {
	statement: 0,
	kind: 'select',
	tables: ['orders'],
	plan: 'SeqScan(orders)',
	cost: 500_000,
	rows: 5_000_000,
	bottleneck: 'WRITE_AMPLIFICATION_REJECT',
	bottleneck_detail: 'the declared 18,000 writes/s outweighs the read saving',
	detected_dialect: 'sqlite'
};

const projection = {
	recommended_indexes: [],
	delta_percent: 0,
	export_sql: '',
	write_overhead_tradeoff: 'write maintenance grows',
	candidates_evaluated: [
		{
			status: 'Accepted',
			costReductionPct: 97.3,
			estimatedSizeKb: 93_800,
			writeOverheadPct: 7.5,
			index: { name: 'idx_orders_customer_id', table: 'orders', columns: ['customer_id'] }
		}
	]
};

describe('detectBottleneck with a PlanSummary', () => {
	it('uses the module verdict', () => {
		const verdict = detectBottleneck(plan, summary);

		expect(verdict.bottleneck).toBe('write_amplification_reject');
		expect(verdict.detail).toBe(summary.bottleneck_detail);
		expect(verdict.join_and_filter_analysis).toContain('sqlite');
	});

	it('keeps the heuristic path when no summary is given', () => {
		expect(detectBottleneck(plan).bottleneck).toBe('missing_index');
	});
});

describe('composeSummary', () => {
	it('states each accepted candidate once, without repeating the cut', () => {
		const bottleneck = detectBottleneck(plan);
		const composed = composeSummary(plan, bottleneck, projection);

		expect(composed.recommendations).toHaveLength(1);
		expect(composed.recommendations[0]).toBe(
			'missing_index: add idx_orders_customer_id (97.3% cheaper, 91.6 MB, +7.5% writes)'
		);
		expect(composed.recommendations.join(' ')).not.toContain('cut estimated cost');
	});

	it('still emits one recommendation when no candidate exists', () => {
		const composed = composeSummary(plan, detectBottleneck(plan), {
			...projection,
			candidates_evaluated: []
		});
		expect(composed.recommendations).toHaveLength(1);
		expect(composed.recommendations[0]).toContain('no index recommended');
	});
});

describe('composeSummary rewrite verdicts', () => {
	const rewrites: Array<[string, string]> = [
		['correlated_subquery', 'decorrelate'],
		['redundant_join', 'unused joined table'],
		['repeated_subquery_scan', 'materialise'],
		['unguarded_upsert', 'IS DISTINCT FROM EXCLUDED']
	];

	it.each(rewrites)('names the SQL fix for %s', (kind, needle) => {
		const verdict = detectBottleneck(plan, { ...summary, bottleneck: kind.toUpperCase() });
		expect(verdict.bottleneck).toBe(kind);

		const composed = composeSummary(plan, verdict, { ...projection, candidates_evaluated: [] });
		expect(composed.recommendations).toHaveLength(1);
		expect(composed.recommendations[0]).toContain(kind);
		expect(composed.recommendations[0]).toContain(needle);
	});
});

describe('projectIndexes rejection reasons', () => {
	it('names the engine that pays the write penalty', () => {
		const mysqlPlan = {
			...plan,
			detected_dialect: 'mysql',
			candidates: [
				{
					ddl: 'CREATE INDEX idx_orders_customer ON orders (customer_id);',
					projectedCost: 400_000,
					costReductionPct: 1,
					estimatedSizeKb: 50_000,
					writeOverheadPct: 20,
					index: { name: 'idx_orders_customer', table: 'orders', columns: ['customer_id'] }
				}
			]
		} as unknown as PlanResult;

		const reason = projectIndexes(mysqlPlan).candidates_evaluated?.[0]?.reason;
		expect(String(reason)).toContain('InnoDB');
		expect(String(reason)).toContain('write');
	});
});
