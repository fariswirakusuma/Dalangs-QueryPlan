import { describe, expect, it } from 'vitest';
import { checkSummary, interopChecks, type InteropObservation } from './interopChecks';

const base: InteropObservation = { contractProblems: [], networkLoaded: false, consentDecisions: [] };

const byId = (o: InteropObservation) =>
	Object.fromEntries(interopChecks(o).map((check) => [check.id, check]));

describe('interopChecks', () => {
	it('reports every check as unknown before anything is observed', () => {
		const checks = interopChecks(base);
		expect(checks).toHaveLength(7);
		expect(checks.every((check) => check.status === 'unknown')).toBe(true);
	});

	it('passes discovery and graph only after the contract set is accepted', () => {
		const checks = byId({ ...base, networkLoaded: true });
		expect(checks.discovery.status).toBe('pass');
		expect(checks.graph.status).toBe('pass');
	});

	it('fails discovery and graph when the contracts were rejected', () => {
		const checks = byId({
			...base,
			networkLoaded: true,
			contractProblems: ['front_agent does not exist']
		});
		expect(checks.discovery.status).toBe('fail');
		expect(checks.graph.status).toBe('fail');
		expect(checks.discovery.evidence).toContain('front_agent does not exist');
	});

	it('leaves peer and sly_data unknown until a boundary crossing is measured', () => {
		const checks = byId({ ...base, wasmExecMs: 4.2 });
		expect(checks.local_action.status).toBe('pass');
		expect(checks.peer.status).toBe('unknown');
		expect(checks.sly_data.status).toBe('unknown');
	});

	it('passes the peer check from an observed consent decision and outcome', () => {
		const checks = byId({
			...base,
			consentDecisions: [{ kind: 'peer_network_load', decision: 'granted' }],
			peerOutcome: 'refused'
		});
		expect(checks.peer.status).toBe('pass');
		expect(checks.peer.evidence).toContain('granted');
	});

	it('keeps unknown_outcome distinct instead of treating it as a failure', () => {
		const checks = byId({
			...base,
			agentInvocations: 3,
			delegationDepth: 2,
			operationOutcome: 'unknown_outcome'
		});
		expect(checks.bounded.status).toBe('pass');
		expect(checks.bounded.evidence).toContain('unknown_outcome');
	});

	it('counts only observed passes in the summary', () => {
		const checks = interopChecks({
			...base,
			networkLoaded: true,
			wasmExecMs: 1,
			slyDataFilteredCount: 2
		});
		expect(checkSummary(checks)).toBe('4/7 observed');
	});
});
