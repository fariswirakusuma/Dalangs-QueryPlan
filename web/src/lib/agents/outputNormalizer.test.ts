import { describe, expect, it } from 'vitest';
import networkJson from '../../../static/dalangs_network.json';
import type { NetworkDefinition } from '#lib/types/agent';
import { parseJsonAnswer } from './inference';
import { normalizeAgentOutput, stripReasoning } from './outputNormalizer';
import { validateAgainst } from './validator';

// Cross-model matrix: every provider writes the same answer differently, and
// none of those differences may push a run into the deterministic fallback.
const network = networkJson as unknown as NetworkDefinition;
const agent = (name: string) => network.tools.find((entry) => entry.name === name)!;

const planSummaryObject = {
	plan: 'SeqScan(orders) -> HashJoin(customers)',
	total_cost: 24768,
	bottleneck: 'SeqScan orders'
};

const orchestratorAnswer = {
	plan_summary: planSummaryObject,
	recommendations: ['CREATE INDEX idx_orders_customer_id ON orders (customer_id)'],
	executive_diagnosis: 'Full scan on orders dominates the cost.',
	tradeoffs: ['index write amplification on insert'],
	verification_steps: ['EXPLAIN ANALYZE the rewritten query']
};

const detectorAnswer = {
	bottleneck: 'missing_index',
	detail: 'orders is scanned because customer_id is unindexed',
	root_cause: 'no supporting index on the predicate',
	join_and_filter_analysis: 'one join, filter selectivity 0.001',
	anti_patterns: ['full table scan'],
	steps: ['read the plan', 'rank nodes']
};

const projectorAnswer = {
	recommended_indexes: [
		{ name: 'idx_orders_customer_id', table: 'orders', columns: ['customer_id'], rationale: 'covers the predicate' }
	],
	delta_percent: 64.7,
	export_sql: 'CREATE INDEX idx_orders_customer_id ON orders (customer_id);',
	write_overhead_tradeoff: '+7.5% write cost'
};

/** Every shape a model has been observed to produce, applied to one answer. */
const styles: Array<{ name: string; wrap: (answer: object) => string }> = [
	{ name: 'plain json', wrap: (answer) => JSON.stringify(answer) },
	{ name: 'reasoning block', wrap: (answer) => `<think>plan first, then answer</think>\n${JSON.stringify(answer)}` },
	{ name: 'markdown fence', wrap: (answer) => '```json\n' + JSON.stringify(answer) + '\n```' },
	{ name: 'prose around it', wrap: (answer) => `Here is the result:\n${JSON.stringify(answer)}\nHope that helps.` },
	{
		name: 'thinking tag + fence + prose',
		wrap: (answer) => `Thinking about it...\n<thinking>weigh the plan</thinking>\n\`\`\`json\n${JSON.stringify(answer)}\n\`\`\`\nDone.`
	}
];

function run(agentName: string, answer: object, wrap: (answer: object) => string): string[] {
	const definition = agent(agentName);
	const parsed = parseJsonAnswer(wrap(answer));
	expect(parsed).not.toBeNull();
	return validateAgainst(definition.output_schema, normalizeAgentOutput(definition.output_schema, parsed));
}

describe('cross-model output matrix', () => {
	for (const style of styles) {
		it(`query_orchestrator accepts ${style.name}`, () => {
			expect(run('query_orchestrator', orchestratorAnswer, style.wrap)).toEqual([]);
		});

		it(`plan_detector accepts ${style.name}`, () => {
			expect(run('plan_detector', detectorAnswer, style.wrap)).toEqual([]);
		});

		it(`index_projector accepts ${style.name}`, () => {
			expect(run('index_projector', projectorAnswer, style.wrap)).toEqual([]);
		});
	}

	it('serialises an object returned where the schema wants a string', () => {
		const output = normalizeAgentOutput(agent('query_orchestrator').output_schema, {
			...orchestratorAnswer,
			plan_summary: planSummaryObject
		}) as { plan_summary: string };
		expect(typeof output.plan_summary).toBe('string');
		expect(output.plan_summary).toContain('"total_cost": 24768');
	});

	it('turns numeric strings into numbers', () => {
		const output = normalizeAgentOutput(agent('index_projector').output_schema, {
			...projectorAnswer,
			delta_percent: '64.7'
		}) as { delta_percent: number };
		expect(output.delta_percent).toBe(64.7);
	});

	it('wraps a single object into an array', () => {
		const output = normalizeAgentOutput(agent('index_projector').output_schema, {
			...projectorAnswer,
			recommended_indexes: projectorAnswer.recommended_indexes[0]
		}) as { recommended_indexes: unknown[] };
		expect(output.recommended_indexes).toHaveLength(1);
	});

	it('drops a null optional field instead of failing its type', () => {
		const output = normalizeAgentOutput(agent('plan_detector').output_schema, {
			...detectorAnswer,
			semantic_issues: null
		}) as Record<string, unknown>;
		expect('semantic_issues' in output).toBe(false);
	});

	it('keeps extra properties a model adds', () => {
		const output = normalizeAgentOutput(agent('plan_detector').output_schema, {
			...detectorAnswer,
			model_confidence: 0.9
		}) as Record<string, unknown>;
		expect(output.model_confidence).toBe(0.9);
		expect(validateAgainst(agent('plan_detector').output_schema, output)).toEqual([]);
	});

	it('does not invent a missing required field', () => {
		const output = normalizeAgentOutput(agent('plan_detector').output_schema, {
			detail: 'no bottleneck field'
		});
		expect(validateAgainst(agent('plan_detector').output_schema, output).length).toBeGreaterThan(0);
	});

	it('strips reasoning blocks without touching the answer', () => {
		expect(stripReasoning('a<thinking>x</thinking>b')).toBe('ab');
		expect(stripReasoning('no blocks')).toBe('no blocks');
	});
});
