// Pre-execution validation. Nothing in this file talks to a model: the runtime
// calls validateNetwork() before the first turn and validateAgainst() before any
// tool result reaches an agent, so a malformed network or a wrong-shaped call is
// rejected locally.

import type { AgentDefinition, NetworkDefinition } from '#lib/contracts/network';
import { schemaProblems, validateSchema } from './json-schema';

export { schemaProblems, validateSchema };

/** Validates a value against a schema, reporting unusable schemas instead of throwing. */
export function validateAgainst(schema: unknown, value: unknown): string[] {
	if (!schema || typeof schema !== 'object') return ['schema is missing'];
	const shape = schemaProblems(schema);
	if (shape.length > 0) return shape;
	return validateSchema(schema, value);
}

function isObject(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function positiveInt(value: unknown): boolean {
	return typeof value === 'number' && Number.isInteger(value) && value > 0;
}

/**
 * Structural conformance of a resolved network definition. The checks mirror the
 * Worldwide Agentic Web MVP requirement: a broken graph must be refused before
 * any model call, not discovered halfway through a delegation.
 */
export function validateNetwork(definition: unknown): string[] {
	const problems: string[] = [];
	if (!isObject(definition)) return ['network definition must be a JSON object'];
	const def = definition as unknown as Partial<NetworkDefinition>;

	if (typeof def.network_name !== 'string' || def.network_name.trim() === '') {
		problems.push('network_name is missing');
	}

	// A resolved document may not depend on local includes or env substitution.
	if (!isObject(def.resolution)) {
		problems.push('resolution block is missing');
	} else {
		if (def.resolution.mode !== 'resolved') problems.push('resolution.mode must be "resolved"');
		if (Array.isArray(def.resolution.includes) && def.resolution.includes.length > 0) {
			problems.push('resolution.includes must be empty in a resolved network');
		}
		if (def.resolution.environment_substitution === true) {
			problems.push('resolution.environment_substitution must be false');
		}
	}

	const limits = def.limits;
	for (const field of ['max_delegation_depth', 'max_agent_invocations', 'max_turns', 'max_remote_calls'] as const) {
		if (!isObject(limits) || !positiveInt(limits[field])) problems.push(`limits.${field} must be a positive integer`);
	}

	if (!Array.isArray(def.agents) || def.agents.length === 0) {
		return [...problems, 'agents must be a non-empty array'];
	}
	const agents = def.agents as AgentDefinition[];

	const names = new Set<string>();
	for (const agent of agents) {
		if (typeof agent.name !== 'string' || agent.name === '') {
			problems.push('an agent has no name');
			continue;
		}
		if (names.has(agent.name)) problems.push(`agent ${agent.name} is declared twice`);
		names.add(agent.name);
		if (typeof agent.instructions !== 'string' || agent.instructions.trim() === '') {
			problems.push(`agent ${agent.name} has no instructions`);
		}
		for (const [label, schema] of [
			['input_schema', agent.input_schema],
			['output_schema', agent.output_schema]
		] as const) {
			if (!isObject(schema)) {
				problems.push(`agent ${agent.name} has no ${label}`);
				continue;
			}
			for (const problem of schemaProblems(schema)) {
				problems.push(`agent ${agent.name} ${label}: ${problem}`);
			}
		}
	}

	if (typeof def.front_agent !== 'string' || !names.has(def.front_agent)) {
		problems.push(`front_agent ${String(def.front_agent)} is not one of the declared agents`);
	}

	const toolNames = new Set<string>();
	if (!Array.isArray(def.tools) || def.tools.length === 0) {
		problems.push('tools must be a non-empty array');
	} else {
		for (const tool of def.tools) {
			if (typeof tool.name !== 'string' || tool.name === '') {
				problems.push('a tool has no name');
				continue;
			}
			if (toolNames.has(tool.name)) problems.push(`tool ${tool.name} is declared twice`);
			toolNames.add(tool.name);
			if (tool.type !== 'local_site_action') problems.push(`tool ${tool.name} has unsupported type "${tool.type}"`);
			if (typeof tool.artifact !== 'string' || !tool.artifact.startsWith('/')) {
				problems.push(`tool ${tool.name} needs an absolute artifact path`);
			}
			if (tool.transport !== 'web_worker_post_message') {
				problems.push(`tool ${tool.name} must use the web_worker_post_message transport`);
			}
			if (!Array.isArray(tool.methods) || tool.methods.length === 0) {
				problems.push(`tool ${tool.name} declares no methods`);
			}
			if (!isObject(tool.input_schema)) {
				problems.push(`tool ${tool.name} has no input_schema`);
			} else {
				for (const problem of schemaProblems(tool.input_schema)) {
					problems.push(`tool ${tool.name} input_schema: ${problem}`);
				}
			}
		}
	}

	const edges = new Map<string, string[]>();
	for (const agent of agents) {
		if (typeof agent.name !== 'string') continue;
		for (const tool of agent.tools ?? []) {
			if (!toolNames.has(tool)) problems.push(`agent ${agent.name} references undeclared tool ${tool}`);
		}
		const targets: string[] = [];
		for (const target of agent.allow_delegation ?? []) {
			if (!names.has(target)) problems.push(`agent ${agent.name} delegates to undeclared agent ${target}`);
			else targets.push(target);
		}
		edges.set(agent.name, targets);
	}

	const cycle = findCycle(edges);
	if (cycle) problems.push(`delegation cycle: ${cycle.join(' -> ')}`);

	if (typeof def.front_agent === 'string' && names.has(def.front_agent) && isObject(limits)) {
		const depth = longestChain(def.front_agent, edges);
		if (positiveInt(limits.max_delegation_depth) && depth > limits.max_delegation_depth) {
			problems.push(
				`delegation depth from ${def.front_agent} is ${depth}, above limits.max_delegation_depth ${limits.max_delegation_depth}`
			);
		}
	}

	if (!isObject(def.sly_data) || def.sly_data.policy !== 'deny_by_default') {
		problems.push('sly_data.policy must be "deny_by_default"');
	}

	return problems;
}

/** Returns the first cycle in the delegation graph, or null. */
export function findCycle(edges: Map<string, string[]>): string[] | null {
	const state = new Map<string, 'visiting' | 'done'>();
	const stack: string[] = [];

	const visit = (node: string): string[] | null => {
		const seen = state.get(node);
		if (seen === 'done') return null;
		if (seen === 'visiting') return [...stack.slice(stack.indexOf(node)), node];
		state.set(node, 'visiting');
		stack.push(node);
		for (const next of edges.get(node) ?? []) {
			const found = visit(next);
			if (found) return found;
		}
		stack.pop();
		state.set(node, 'done');
		return null;
	};

	for (const node of edges.keys()) {
		const found = visit(node);
		if (found) return found;
	}
	return null;
}

/** Longest delegation chain reachable from one agent, counted in hops. */
export function longestChain(from: string, edges: Map<string, string[]>, at = 0): number {
	if (at > edges.size) return at; // cycle guard; validateNetwork already reports it
	let deepest = at;
	for (const next of edges.get(from) ?? []) {
		deepest = Math.max(deepest, longestChain(next, edges, at + 1));
	}
	return deepest;
}

/** Edges of a validated network, for the pre-flight summary in the UI. */
export function delegationEdges(definition: NetworkDefinition): Map<string, string[]> {
	return new Map(definition.agents.map((agent) => [agent.name, agent.allow_delegation ?? []]));
}
