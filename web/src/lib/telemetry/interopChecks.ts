// The 7 MVP Interoperability Checks, derived only from what this session
// actually observed. A missing observation is 'unknown', never a pass.

import type { MetricValue } from '#lib/types/telemetry';

export type CheckStatus = 'pass' | 'unknown' | 'fail';

export interface InteropObservation {
	/** Manifest/network cross-check problems; empty means the pair was accepted. */
	contractProblems: string[];
	networkLoaded: boolean;
	wasmExecMs?: MetricValue;
	consentDecisions: { kind: string; decision: string }[];
	peerOutcome?: string;
	slyDataFilteredCount?: MetricValue;
	operationOutcome?: MetricValue;
	resolvedModel?: string;
	inferenceTarget?: string;
	agentInvocations?: MetricValue;
	delegationDepth?: MetricValue;
}

export interface InteropCheck {
	id: string;
	label: string;
	status: CheckStatus;
	evidence: string;
}

const observed = (value: MetricValue | undefined): value is MetricValue => value !== undefined;

export function interopChecks(o: InteropObservation): InteropCheck[] {
	const accepted = o.networkLoaded && o.contractProblems.length === 0;
	const rejected = o.networkLoaded && o.contractProblems.length > 0;
	const peerConsent = o.consentDecisions.filter((entry) => entry.kind === 'peer_network_load');
	const bounded = observed(o.agentInvocations) && observed(o.delegationDepth);

	return [
		{
			id: 'discovery',
			label: 'Discovery / CORS',
			status: !o.networkLoaded ? 'unknown' : rejected ? 'fail' : 'pass',
			evidence: !o.networkLoaded
				? 'manifest and network not fetched yet'
				: rejected
					? `rejected before execution: ${o.contractProblems[0]}`
					: 'agent-manifest.json and its resolved network definition fetched'
		},
		{
			id: 'graph',
			label: 'Declarative graph',
			status: !o.networkLoaded ? 'unknown' : rejected ? 'fail' : 'pass',
			evidence: !o.networkLoaded
				? 'network not loaded yet'
				: rejected
					? `contract set refused: ${o.contractProblems.length} problem(s)`
					: 'front agent, tools, actions, and limits validated as a set'
		},
		{
			id: 'local_action',
			label: 'Local Site Action',
			status: observed(o.wasmExecMs) ? 'pass' : 'unknown',
			evidence: observed(o.wasmExecMs)
				? `wasm_exec_duration_ms observed (${o.wasmExecMs} ms)`
				: 'no Wasm call in this session yet'
		},
		{
			id: 'peer',
			label: 'Peer consent + cycle/hop guard',
			status: peerConsent.length > 0 || o.peerOutcome ? 'pass' : 'unknown',
			evidence:
				peerConsent.length > 0 || o.peerOutcome
					? [
							peerConsent.length > 0
								? `peer_network_load ${peerConsent[peerConsent.length - 1].decision}`
								: 'no peer consent recorded',
							o.peerOutcome ? `outcome ${o.peerOutcome}` : 'no peer call yet'
						].join(' · ')
					: 'no peer load or call in this session yet'
		},
		{
			id: 'sly_data',
			label: 'sly_data',
			status: observed(o.slyDataFilteredCount) ? 'pass' : 'unknown',
			evidence: observed(o.slyDataFilteredCount)
				? `${o.slyDataFilteredCount} field(s) filtered across the boundary`
				: 'no boundary crossing measured yet'
		},
		{
			id: 'inference',
			label: 'BYOK / model policy',
			status: (o.resolvedModel ?? '') !== '' || o.inferenceTarget === 'byok' ? 'pass' : 'unknown',
			evidence:
				(o.resolvedModel ?? '') !== ''
					? `model resolved: ${o.resolvedModel}`
					: o.inferenceTarget === 'byok'
						? 'visitor BYOK slot selected'
						: 'no model resolved and no BYOK slot in use'
		},
		{
			id: 'bounded',
			label: 'Bounded execution / unknown_outcome',
			status: bounded && observed(o.operationOutcome) ? 'pass' : 'unknown',
			evidence:
				!bounded && !observed(o.operationOutcome)
					? 'no bounded run in this session yet'
					: [
							observed(o.operationOutcome) ? `outcome ${o.operationOutcome}` : 'no outcome reported',
							observed(o.agentInvocations) ? `${o.agentInvocations} invocation(s)` : 'no invocation count',
							observed(o.delegationDepth) ? `depth ${o.delegationDepth}` : 'no depth count'
						].join(' · ')
		}
	];
}

export function checkSummary(checks: InteropCheck[]): string {
	const passed = checks.filter((check) => check.status === 'pass').length;
	const failed = checks.filter((check) => check.status === 'fail').length;
	if (failed > 0) return `${passed}/${checks.length} observed · ${failed} failed`;
	return `${passed}/${checks.length} observed`;
}
