import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import AgentTrace from './AgentTrace.svelte';
import type { ToolCallTrace, TraceStep } from '#lib/agents/orchestrator';

function step(tools?: ToolCallTrace[]): TraceStep {
	return {
		agent: 'query_orchestrator',
		role: 'front',
		depth: 0,
		mode: 'deterministic',
		ms: 120,
		summary: '{}',
		output: {},
		...(tools ? { tools } : {})
	};
}

describe('AgentTrace', () => {
	it('renders one quiet row per tool call with its outcome and duration', () => {
		const { body } = render(AgentTrace, {
			props: {
				trace: [step([{ name: 'run_cost_model', outcome: 'success', ms: 12, detail: 'computePlan' }])]
			}
		});
		expect(body).toContain('run_cost_model');
		expect(body).toContain('success');
		expect(body).toContain('12.0 ms');
		expect(body).toContain('computePlan');
	});

	it('caps a long call list and keeps the count accurate', () => {
		const tools: ToolCallTrace[] = Array.from({ length: 10 }, () => ({
			name: 'mcp_demo_echo',
			outcome: 'refused' as const,
			ms: 1
		}));
		const { body } = render(AgentTrace, { props: { trace: [step(tools)] } });
		expect(body.match(/mcp_demo_echo/g)).toHaveLength(8);
		expect(body).toContain('+2 more');
	});

	it('renders an outcome without a detail', () => {
		const { body } = render(AgentTrace, {
			props: { trace: [step([{ name: 'call_peer', outcome: 'unknown_outcome', ms: 5000 }])] }
		});
		expect(body).toContain('call_peer');
		expect(body).toContain('unknown_outcome');
		expect(body).not.toContain('tool-detail');
	});
});
