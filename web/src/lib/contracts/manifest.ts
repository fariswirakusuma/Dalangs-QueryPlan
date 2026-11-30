// Types for web/static/agent-manifest.json.
//
// The manifest is the portable entry point another origin reads. It declares the
// network identity, the front agent, the execution limits, and which documents
// are published with CORS — not the agent graph itself, which lives in the
// resolved network definition.

import type { NetworkLimits } from './network';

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

export interface AgentManifest {
	manifest_version: string;
	spec_profile: string;
	network: {
		id: string;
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
	};
	peers: ManifestPeer[];
	consent: Record<string, string>;
	cors: { access_control_allow_origin: string; documents: string[] };
}
