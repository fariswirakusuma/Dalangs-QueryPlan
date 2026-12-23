import type { AgentManifest } from '#lib/types/agent';
import type { AgentDefinition, NetworkDefinition, NetworkLimits } from '#lib/types/agent';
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

const LIMIT_KEYS = ['max_delegation_depth', 'max_agent_invocations', 'max_turns', 'max_remote_calls', 'max_run_ms'] as const;

/**
 * Runtime maxima for every published limit. A network may ask for more, but the
 * browser clamps it here, so a hostile definition cannot buy an unbounded run.
 */
export const LIMIT_CEILINGS: NetworkLimits = {
	max_delegation_depth: 4,
	max_agent_invocations: 64,
	max_turns: 12,
	max_remote_calls: 16,
	max_run_ms: 600_000
};

/** The limits the runtime actually enforces: published values capped per key. */
export function clampLimits(limits: NetworkLimits): NetworkLimits {
	return {
		max_delegation_depth: Math.min(limits.max_delegation_depth, LIMIT_CEILINGS.max_delegation_depth),
		max_agent_invocations: Math.min(limits.max_agent_invocations, LIMIT_CEILINGS.max_agent_invocations),
		max_turns: Math.min(limits.max_turns, LIMIT_CEILINGS.max_turns),
		max_remote_calls: Math.min(limits.max_remote_calls, LIMIT_CEILINGS.max_remote_calls),
		max_run_ms: Math.min(limits.max_run_ms, LIMIT_CEILINGS.max_run_ms)
	};
}

/**
 * The manifest is the public KTP: identity, capabilities, and the policy claims
 * an external agent or a judge reads without executing anything. It is validated
 * on its own here, then cross-checked against the network by validateContractSet.
 */
export function validateManifest(manifest: unknown): string[] {
	if (!isObject(manifest)) return ['agent-manifest.json must be a JSON object'];
	const doc = manifest as unknown as Partial<AgentManifest>;
	const problems: string[] = [];

	if (typeof doc.manifest_version !== 'string' || doc.manifest_version.trim() === '') {
		problems.push('agent-manifest.json is missing manifest_version');
	}
	if (!isObject(doc.network)) {
		problems.push('agent-manifest.json is missing the network block');
	} else {
		if (typeof doc.network.front_agent !== 'string' || doc.network.front_agent === '') {
			problems.push('agent-manifest.json is missing network.front_agent');
		}
		if (typeof doc.network.network_definition !== 'string' || !doc.network.network_definition.startsWith('/')) {
			problems.push('network.network_definition must be an absolute path');
		}
	}
	if (!isObject(doc.execution)) {
		problems.push('agent-manifest.json is missing the execution block');
	} else {
		if (doc.execution.validation?.when !== 'pre_execution') {
			problems.push('execution.validation.when must be "pre_execution"');
		}
		if (!Array.isArray(doc.execution.local_site_actions) || doc.execution.local_site_actions.length === 0) {
			problems.push('execution.local_site_actions is empty');
		}
		if (!isObject(doc.execution.limits)) problems.push('execution.limits is missing');
	}
	if (!isObject(doc.inference)) {
		problems.push('agent-manifest.json is missing the inference block');
	} else {
		if (!['memory_only', 'origin_scoped_local_storage'].includes(doc.inference.byok?.credential_storage ?? '')) {
			problems.push('inference.byok.credential_storage must be memory_only or origin_scoped_local_storage');
		}
		const policy = doc.inference.model_policy;
		if (!policy || typeof policy !== 'object') {
			problems.push('inference.model_policy is required');
		} else {
			if (policy.tool_calling !== true) problems.push('inference.model_policy.tool_calling must be true');
			if (!positiveInt(policy.min_context_tokens)) problems.push('inference.model_policy.min_context_tokens must be a positive integer');
			if (!Array.isArray(policy.supported_models) || policy.supported_models.length === 0) {
				problems.push('inference.model_policy.supported_models must be a non-empty array');
			}
		}
	}
	if (!Array.isArray(doc.cors?.documents)) {
		problems.push('cors.documents must list the published documents');
	}
	if (doc.networks !== undefined) {
		if (!Array.isArray(doc.networks) || doc.networks.length === 0) {
			problems.push('networks must be a non-empty array when published');
		} else {
			const names = new Set<string>();
			for (const [index, entry] of doc.networks.entries()) {
				if (!isObject(entry)) {
					problems.push(`networks[${index}] must be an object`);
					continue;
				}
				for (const key of ['name', 'display_name', 'description', 'front_agent', 'mode', 'manifest_url', 'network_definition'] as const) {
					if (typeof entry[key] !== 'string' || entry[key].trim() === '') {
						problems.push(`networks[${index}].${key} must be a non-empty string`);
					}
				}
				if (typeof entry.name === 'string') {
					if (names.has(entry.name)) problems.push(`network ${entry.name} is declared twice`);
					names.add(entry.name);
				}
				if (typeof entry.network_definition === 'string' && !entry.network_definition.startsWith('/')) {
					problems.push(`networks[${index}].network_definition must be an absolute path`);
				}
				if (typeof entry.manifest_url === 'string' && !entry.manifest_url.startsWith('/')) {
					problems.push(`networks[${index}].manifest_url must be an absolute path`);
				}
			}
			if (typeof doc.network?.name === 'string' && doc.network.name !== '' && !names.has(doc.network.name)) {
				problems.push(`manifest network ${doc.network.name} is not listed in networks`);
			}
		}
	}
	return problems;
}

/**
 * The single gate. Four files carry four responsibilities, but the app may not
 * run while they disagree: a stale manifest would advertise a front agent, a
 * limit, or an artifact the network no longer has. Fails closed on any mismatch.
 */
export function validateContractSet(manifest: unknown, network: unknown): string[] {
	const problems = [...validateManifest(manifest), ...validateNetwork(network)];
	if (!isObject(manifest) || !isObject(network)) return problems;

	const doc = manifest as unknown as AgentManifest;
	const def = network as unknown as NetworkDefinition;

	if (doc.network?.front_agent && def.front_agent && doc.network.front_agent !== def.front_agent) {
		problems.push(
			`front_agent disagrees: manifest says ${doc.network.front_agent}, network says ${def.front_agent}`
		);
	}

	for (const key of LIMIT_KEYS) {
		const published = doc.execution?.limits?.[key];
		const enforced = def.limits?.[key];
		if (published !== enforced) {
			problems.push(`limit ${key} disagrees: manifest ${String(published)} vs network ${String(enforced)}`);
		}
	}

	// The local site action the manifest advertises must be the tool the network
	// actually calls, with the same artifact and transport.
	const action = doc.execution?.local_site_actions?.find((entry) => entry.name === 'run_cost_model');
	const tool = def.actions?.find((entry) => entry.name === 'run_cost_model');
	if (!action || !tool) {
		problems.push('run_cost_model must be declared by both the manifest actions and the network tools');
	} else {
		if (action.artifact !== tool.artifact) {
			problems.push(`run_cost_model artifact disagrees: manifest ${action.artifact} vs network ${String(tool.artifact)}`);
		}
		if (action.transport !== tool.transport) {
			problems.push(
				`run_cost_model transport disagrees: manifest ${action.transport} vs network ${String(tool.transport)}`
			);
		}
	}

	const manifestPeers = (doc.peers ?? []).map((peer) => peer.id).sort();
	const networkPeers = (def.peers ?? []).map((peer) => peer.id).sort();
	if (manifestPeers.join(',') !== networkPeers.join(',')) {
		problems.push(`peer ids disagree: manifest [${manifestPeers.join(', ')}] vs network [${networkPeers.join(', ')}]`);
	}

	// Whatever the app fetches at boot must be on the published CORS list.
	const documents = doc.cors?.documents ?? [];
	const requiredDocuments = new Set<string>([
		...(doc.network?.network_definition ? [doc.network.network_definition] : []),
		...(doc.networks ?? []).map((entry) => entry.network_definition),
		'/agent-manifest.json'
	]);
	for (const required of requiredDocuments) {
		if (required && !documents.includes(required)) {
			problems.push(`cors.documents must publish ${required}`);
		}
	}

	return problems;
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
	for (const field of LIMIT_KEYS) {
		if (!isObject(limits) || !positiveInt(limits[field])) problems.push(`limits.${field} must be a positive integer`);
	}

	if (!Array.isArray(def.tools) || def.tools.length === 0) {
		return [...problems, 'tools must be a non-empty array'];
	}
	const agents = def.tools as AgentDefinition[];

	const names = new Set<string>();
	for (const agent of agents) {
		if (typeof agent.name !== 'string' || agent.name === '') {
			problems.push('an agent has no name');
			continue;
		}
		if (names.has(agent.name)) problems.push(`agent ${agent.name} is declared twice`);
		names.add(agent.name);
		if (typeof agent.description !== 'string' || agent.description.trim() === '') {
			problems.push(`agent ${agent.name} has no description`);
		}
		if (typeof agent.instructions !== 'string' || agent.instructions.trim() === '') {
			problems.push(`agent ${agent.name} has no instructions`);
		}
		// A per-agent turn budget must be a real bound and may not exceed the
		// network ceiling; an unbounded value would reintroduce the long loop.
		if (agent.max_turns !== undefined) {
			const ceiling = isObject(limits) ? Number(limits.max_turns) : 0;
			if (!positiveInt(agent.max_turns) || (ceiling > 0 && agent.max_turns > ceiling)) {
				problems.push(`agent ${agent.name} max_turns must be an integer between 1 and limits.max_turns`);
			}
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
	if (!Array.isArray(def.actions) || def.actions.length === 0) {
		problems.push('actions must be a non-empty array');
	} else {
		for (const tool of def.actions) {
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
			if (!toolNames.has(tool) && !names.has(tool)) {
				problems.push(`agent ${agent.name} references undeclared tool ${tool}`);
			}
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

export interface PeerGraphAgent {
	name: string;
	instructions: string;
	delegates: string[];
}

export interface PeerFrontAgent {
	name: string;
	instructions: string;
	agents: string[];
	graph: PeerGraphAgent[];
}

/**
 * Validates a cross-origin peer network before any agent runs. Supports both
 * Dalangs's explicit `agents` array and Neuro SAN's Portable Data Profile
 * `tools` array (`metadata`, `tools: [{ name, function, instructions, tools }]`).
 * Fails closed on includes, env substitution, duplicate names, or cycles.
 */
export function validatePeerNetwork(
	definition: unknown,
	declaredFrontAgent?: string
): { problems: string[]; frontAgent?: PeerFrontAgent } {
	const problems: string[] = [];
	if (!isObject(definition)) return { problems: ['peer network definition must be a JSON object'] };

	if (isObject(definition.resolution)) {
		if (Array.isArray(definition.resolution.includes) && definition.resolution.includes.length > 0) {
			problems.push('peer network must be resolved (resolution.includes must be empty)');
		}
		if (definition.resolution.environment_substitution === true) {
			problems.push('peer network must not depend on environment_substitution');
		}
	}
	if (Array.isArray(definition.includes) && definition.includes.length > 0) {
		problems.push('peer network must be resolved (includes must be empty)');
	}

	// Format A: Dalangs / explicit `agents` graph
	if (Array.isArray(definition.agents)) {
		const names = new Set<string>();
		const edges = new Map<string, string[]>();
		const graph: PeerGraphAgent[] = [];
		let front: PeerFrontAgent | undefined;
		const frontName =
			typeof definition.front_agent === 'string' && definition.front_agent
				? definition.front_agent
				: declaredFrontAgent;

		for (const item of definition.agents) {
			if (!isObject(item) || typeof item.name !== 'string' || item.name.trim() === '') {
				problems.push('peer network declares an unnamed agent');
				continue;
			}
			if (names.has(item.name)) problems.push(`peer agent ${item.name} is declared twice`);
			names.add(item.name);
			if (typeof item.instructions !== 'string' || item.instructions.trim() === '') {
				problems.push(`peer agent ${item.name} has no instructions`);
			}
			const deps = Array.isArray(item.allow_delegation)
				? item.allow_delegation.filter((d): d is string => typeof d === 'string')
				: [];
			edges.set(item.name, deps);
			graph.push({
				name: item.name,
				instructions: typeof item.instructions === 'string' ? item.instructions : '',
				delegates: deps
			});
			if (item.name === frontName) {
				front = {
					name: item.name,
					instructions: typeof item.instructions === 'string' ? item.instructions : '',
					agents: [],
					graph: []
				};
			}
		}
		if (names.size === 0) problems.push('peer network declares no agents');
		if (!frontName || !names.has(frontName)) {
			problems.push(`peer front_agent ${String(frontName ?? '')} is not declared`);
		}
		for (const [agentName, deps] of edges) {
			for (const dep of deps) {
				if (!names.has(dep)) problems.push(`peer agent ${agentName} delegates to undeclared agent ${dep}`);
			}
		}
		const cycle = findCycle(edges);
		if (cycle) problems.push(`peer delegation cycle: ${cycle.join(' -> ')}`);
		if (front) {
			front.agents = [...names];
			front.graph = graph;
		}
		return { problems, frontAgent: front };
	}

	// Format B: Neuro SAN Portable Data Profile (`tools` array)
	if (Array.isArray(definition.tools) && definition.tools.length > 0) {
		const agentNames = new Set(
			definition.tools
				.filter((entry): entry is Record<string, unknown> => isObject(entry) && typeof entry.name === 'string')
				.map((entry) => entry.name as string)
		);
		const names = new Set<string>();
		const edges = new Map<string, string[]>();
		const graph: PeerGraphAgent[] = [];
		let firstName = '';
		const byName = new Map<string, Record<string, unknown>>();
		for (const entry of definition.tools) {
			if (!isObject(entry) || typeof entry.name !== 'string' || entry.name.trim() === '') {
				problems.push('peer network declares an unnamed tool/agent');
				continue;
			}
			if (names.has(entry.name)) problems.push(`peer node ${entry.name} is declared twice`);
			names.add(entry.name);
			if (!firstName) firstName = entry.name;
			byName.set(entry.name, entry);
			const sub = Array.isArray(entry.tools)
				? entry.tools.filter(
						(t): t is string => typeof t === 'string' && !t.startsWith('http') && agentNames.has(t)
					)
				: [];
			edges.set(entry.name, sub);
			const instructions =
				typeof entry.instructions === 'string' && entry.instructions.trim() !== ''
					? entry.instructions
					: isObject(entry.function) && typeof entry.function.description === 'string'
						? entry.function.description
						: '';
			graph.push({ name: entry.name, instructions, delegates: sub });
		}
		for (const [nodeName, deps] of edges) {
			for (const dep of deps) {
				if (!names.has(dep)) problems.push(`peer node ${nodeName} references undeclared sub-tool ${dep}`);
			}
		}
		const cycle = findCycle(edges);
		if (cycle) problems.push(`peer delegation cycle: ${cycle.join(' -> ')}`);

		const frontName =
			typeof definition.front_agent === 'string' && definition.front_agent
				? definition.front_agent
				: declaredFrontAgent || firstName;
		const frontNode = byName.get(frontName);
		if (!frontNode) {
			problems.push(`peer front_agent ${String(frontName)} is not declared`);
			return { problems };
		}
		const instructions =
			typeof frontNode.instructions === 'string' && frontNode.instructions.trim() !== ''
				? frontNode.instructions
				: isObject(frontNode.function) && typeof frontNode.function.description === 'string'
					? frontNode.function.description
					: 'Evaluate the shared query_text and plan_summary read-only.';
		return {
			problems,
			frontAgent: { name: frontName, instructions, agents: [...names], graph }
		};
	}

	problems.push('peer network must declare an agents or tools array');
	return { problems };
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
