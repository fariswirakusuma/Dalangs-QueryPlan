// Types for web/static/dalangs_network.json, the resolved Neuro SAN network.
//
// This is what the pre-execution validator consumes: the agent graph, the tools,
// the limits, and the sly_data policy. It carries no behaviour.

export type JsonSchema = {
	type?: string | string[];
	properties?: Record<string, JsonSchema>;
	required?: string[];
	items?: JsonSchema;
	enum?: unknown[];
	[k: string]: unknown;
};

export interface AgentDefinition {
	name: string;
	role: string;
	instructions: string;
	tools: string[];
	allow_delegation: string[];
	input_schema: JsonSchema;
	output_schema: JsonSchema;
}

export interface ToolDefinition {
	name: string;
	type: string;
	description?: string;
	artifact?: string;
	transport?: string;
	methods?: string[];
	input_schema: JsonSchema;
	output_schema?: JsonSchema;
}

export interface NetworkLimits {
	max_delegation_depth: number;
	max_agent_invocations: number;
	max_turns: number;
	max_remote_calls: number;
}

export interface SlyFieldDefinition {
	name: string;
	scope: 'local_only' | 'peer_allowed' | 'upstream_allowed';
}

export interface PeerDefinition {
	id: string;
	agent: string;
	manifest: string;
	consent_required: boolean;
	sly_data_in: string[];
	sly_data_out: string[];
}

export interface NetworkDefinition {
	network_name: string;
	version: string;
	metadata?: { description?: string };
	front_agent: string;
	resolution: { mode: string; includes: string[]; environment_substitution: boolean };
	limits: NetworkLimits;
	agents: AgentDefinition[];
	tools: ToolDefinition[];
	sly_data: { policy: string; fields: SlyFieldDefinition[] };
	peers: PeerDefinition[];
}
