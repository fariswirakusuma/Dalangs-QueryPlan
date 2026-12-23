// Agent graph and manifest shapes: the resolved network definition and the
// portable manifest that publishes it. Pure types, no validators.

// Types for web/static/agent-manifest.json.
//
// The manifest is the portable entry point another origin reads. It declares the
// network identity, the front agent, the execution limits, and which documents
// are published with CORS — not the agent graph itself, which lives in the
// resolved network definition.

export interface LocalSiteAction {
	name: string;
	type: string;
	artifact: string;
	transport: string;
	schema: string;
	mutates_state: boolean;
}

export interface ManifestPeer {
	id: string;
	display_name: string;
	manifest: string;
	demo_fallback?: string;
	policy: {
		sly_data: string;
		allowed_fields: string[];
		consent_required: boolean;
	};
}

/** Fail-closed capability gate evaluated before any model call. */
export interface ModelPolicy {
	tool_calling: boolean;
	min_context_tokens: number;
	supported_models: string[];
	/**
	 * Exact ids/patterns verified for the full tool-calling loop. BYOK models
	 * outside this list remain allowed with an unverified warning; router slots
	 * must pick from this list (or leave the model empty for the default).
	 */
	tool_calling_models?: string[];
}

export interface ManifestNetwork {
	name: string;
	display_name: string;
	description: string;
	front_agent: string;
	mode: string;
	manifest_url: string;
	network_definition: string;
}

export interface AgentManifest {
	manifest_version: string;
	spec_profile: string;
	networks?: ManifestNetwork[];
	network: {
		id: string;
		name?: string;
		display_name: string;
		description: string;
		front_agent: string;
		origin: string;
		manifest_url: string;
		network_definition: string;
	};
	execution: {
		surface: string;
		runtime: string;
		agent_invocation: string;
		validation: { mode: string; when: string };
		limits: NetworkLimits;
		local_site_actions: LocalSiteAction[];
	};
	inference: {
		default_router: string | null;
		protocol: string;
		byok: { supported: boolean; credential_storage: string; wipe: string };
		model_policy: ModelPolicy;
	};
	peers: ManifestPeer[];
	consent: Record<string, string>;
	cors: { access_control_allow_origin: string; documents: string[] };
}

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
	/** The agent's function description, the public purpose a peer reads. */
	description: string;
	instructions: string;
	tools: string[];
	allow_delegation: string[];
	/** Per-agent turn ceiling; bounded by the network's max_turns. */
	max_turns?: number;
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
	/** Wall-clock ceiling for one run, in milliseconds. */
	max_run_ms: number;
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
	/** Neuro SAN tool entries: every callable agent is a tool node. */
	tools: AgentDefinition[];
	/** Local site actions are a runtime extension, separate from agent nodes. */
	actions: ToolDefinition[];
	sly_data: { policy: string; fields: SlyFieldDefinition[] };
	peers: PeerDefinition[];
}
