// Shapes shared with the Go side. The Go structs are the source of truth; these
// mirror their JSON tags and nothing more.

export interface CatalogColumn {
	name: string;
	distinct?: number;
	indexed?: boolean;
}

export interface CatalogIndex {
	name: string;
	table?: string;
	columns: string[];
	unique?: boolean;
}

export interface CatalogTable {
	name: string;
	rows: number;
	pageSize?: number;
	columns: CatalogColumn[];
	indexes?: CatalogIndex[];
}

export interface Catalog {
	tables: CatalogTable[];
}

export interface PlanNode {
	op: string;
	relation: string;
	index?: string;
	rows: number;
	pages: number;
	cost: number;
}

export interface PlanTree {
	root: PlanNode;
	total: number;
}

export interface PlanSpec {
	table: string;
	filterColumn?: string;
	selectivity?: number;
	joins?: { table: string; column?: string; selectivity?: number }[];
}

export interface PlanResult {
	before: PlanTree;
	after: PlanTree;
	deltaPercent: number;
	recommended: CatalogIndex[] | null;
	exportSql: string;
	spec: PlanSpec;
}

export interface JsonSchema {
	type?: string | string[];
	properties?: Record<string, JsonSchema>;
	required?: string[];
	items?: JsonSchema;
	enum?: unknown[];
	[k: string]: unknown;
}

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
	front_agent: string;
	resolution: { mode: string; includes: string[]; environment_substitution: boolean };
	limits: NetworkLimits;
	agents: AgentDefinition[];
	tools: ToolDefinition[];
	sly_data: { policy: string; fields: SlyFieldDefinition[] };
	peers: PeerDefinition[];
}

export interface Preset {
	name: string;
	display_name?: string;
	tables: CatalogTable[];
}

export type InferenceMode = 'router' | 'byok';

/** Inference settings held by the page; the BYOK key is memory-only. */
export interface InferenceSettings {
	mode: InferenceMode;
	routerEndpoint: string;
	routerModel: string;
	byokEndpoint: string;
	byokModel: string;
	byokKey: string;
}
