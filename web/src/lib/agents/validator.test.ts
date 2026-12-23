import { describe, expect, it } from 'vitest';
import {
	clampLimits,
	findCycle,
	LIMIT_CEILINGS,
	longestChain,
	validateAgainst,
	validateContractSet,
	validateManifest,
	validateNetwork,
	validatePeerNetwork
} from './validator';
import type { NetworkDefinition } from '#lib/types/agent';
import network from '../../../static/dalangs_network.json';
import migrationNetwork from '../../../static/migration_auditor.network.json';
import manifest from '../../../static/agent-manifest.json';

function published(): NetworkDefinition {
	return structuredClone(network) as unknown as NetworkDefinition;
}

function clone(): NetworkDefinition {
	return structuredClone(published());
}

describe('validateNetwork', () => {
	it('accepts the published networks', () => {
		expect(validateNetwork(published())).toEqual([]);
		expect(validateNetwork(structuredClone(migrationNetwork) as unknown as NetworkDefinition)).toEqual([]);
	});

	it('rejects a front_agent that is not declared', () => {
		const def = clone();
		def.front_agent = 'ghost';
		expect(validateNetwork(def).join()).toContain('front_agent ghost');
	});

	it('rejects duplicate agent names', () => {
		const def = clone();
		def.tools.push(structuredClone(def.tools[0]));
		expect(validateNetwork(def).join()).toContain('declared twice');
	});

	it('rejects a delegation to an agent outside the network', () => {
		const def = clone();
		def.tools[0].allow_delegation = ['nobody'];
		expect(validateNetwork(def).join()).toContain('undeclared agent nobody');
	});

	it('rejects a delegation cycle', () => {
		const def = clone();
		def.tools[1].allow_delegation = ['query_orchestrator'];
		expect(validateNetwork(def).join()).toContain('delegation cycle');
	});

	it('rejects a resolved network that still carries includes', () => {
		const def = clone();
		def.resolution.includes = ['other.hocon'];
		expect(validateNetwork(def).join()).toContain('includes must be empty');
	});

	it('rejects a tool that is not a local site action over the worker', () => {
		const def = clone();
		def.actions[0].type = 'remote_http';
		expect(validateNetwork(def).join()).toContain('unsupported type');
	});

	it('rejects a delegation depth above the declared limit', () => {
		const def = clone();
		def.limits.max_delegation_depth = 1;
		def.tools[1].allow_delegation = ['index_projector'];
		expect(validateNetwork(def).join()).toContain('max_delegation_depth');
	});

	it('rejects a network that is not deny-by-default', () => {
		const def = clone();
		def.sly_data.policy = 'allow_all';
		expect(validateNetwork(def).join()).toContain('deny_by_default');
	});
});

describe('validatePeerNetwork', () => {
	it('accepts a Neuro SAN Portable Data Profile tools network', () => {
		const neuroSanPeer = {
			metadata: { description: 'Cross-site SQL index advisor' },
			tools: [
				{
					name: 'advisor_front',
					function: { description: 'Front SQL reviewer' },
					instructions: 'Review the query_text and plan_summary read-only.',
					tools: ['scan_checker']
				},
				{
					name: 'scan_checker',
					function: { description: 'Checks scan costs' },
					instructions: 'Flag full table scans.'
				}
			]
		};
		const res = validatePeerNetwork(neuroSanPeer, 'advisor_front');
		expect(res.problems).toEqual([]);
		expect(res.frontAgent?.name).toBe('advisor_front');
		expect(res.frontAgent?.agents).toEqual(['advisor_front', 'scan_checker']);
	});

	it('rejects a peer network with unresolved includes', () => {
		const res = validatePeerNetwork({
			includes: ['secret.hocon'],
			tools: [{ name: 'front', instructions: 'Hello' }]
		});
		expect(res.problems.join()).toContain('includes must be empty');
	});

	it('rejects a peer network with a delegation cycle', () => {
		const res = validatePeerNetwork({
			tools: [
				{ name: 'a', instructions: 'A', tools: ['b'] },
				{ name: 'b', instructions: 'B', tools: ['a'] }
			]
		});
		expect(res.problems.join()).toContain('delegation cycle');
	});

	it('rejects a peer network when declared front_agent is missing', () => {
		const res = validatePeerNetwork(
			{
				tools: [{ name: 'other', instructions: 'Other' }]
			},
			'missing_front'
		);
		expect(res.problems.join()).toContain('front_agent missing_front is not declared');
	});
});

describe('the contract set gate', () => {
	const publishedManifest = () => structuredClone(manifest) as unknown as Record<string, any>;

	it('accepts the published manifest and network together', () => {
		expect(validateManifest(manifest)).toEqual([]);
		expect(validateContractSet(manifest, published())).toEqual([]);
	});

	it('rejects a manifest that is not a JSON object', () => {
		expect(validateManifest(null)).toEqual(['agent-manifest.json must be a JSON object']);
	});

	it('rejects a front_agent that disagrees with the network', () => {
		const doc = publishedManifest();
		doc.network.front_agent = 'plan_detector';
		expect(validateContractSet(doc, published()).join()).toContain('front_agent disagrees');
	});

	it('rejects limits that disagree with the network', () => {
		const doc = publishedManifest();
		doc.execution.limits.max_delegation_depth = 9;
		expect(validateContractSet(doc, published()).join()).toContain('limit max_delegation_depth disagrees');
	});

	it('rejects an artifact that disagrees with the network tool', () => {
		const doc = publishedManifest();
		doc.execution.local_site_actions[0].artifact = '/other.wasm';
		expect(validateContractSet(doc, published()).join()).toContain('artifact disagrees');
	});

	it('rejects peer lists that disagree', () => {
		const doc = publishedManifest();
		doc.peers = [{ id: 'ghost', manifest: 'https://peer.example/dba_policy' }];
		expect(validateContractSet(doc, published()).join()).toContain('peer ids disagree');
	});

	it('rejects a manifest that does not publish what the app fetches', () => {
		const doc = publishedManifest();
		doc.cors.documents = ['/agent-manifest.json'];
		expect(validateContractSet(doc, published()).join()).toContain('cors.documents must publish /dalangs_network.json');
	});

	it('rejects a manifest that claims the credential leaves memory', () => {
		const doc = publishedManifest();
		doc.inference.byok.credential_storage = 'local_storage';
		expect(validateContractSet(doc, published()).join()).toContain('credential_storage must be');
	});
});

describe('runtime limit ceilings', () => {
	it('clamps an absurd published max_run_ms to the runtime maximum', () => {
		const limits = clampLimits({
			max_delegation_depth: 4,
			max_agent_invocations: 12,
			max_turns: 8,
			max_remote_calls: 6,
			max_run_ms: 10 ** 9
		});
		expect(limits.max_run_ms).toBe(LIMIT_CEILINGS.max_run_ms);
	});

	it('leaves a network under every ceiling unchanged', () => {
		const under = {
			max_delegation_depth: 2,
			max_agent_invocations: 6,
			max_turns: 3,
			max_remote_calls: 2,
			max_run_ms: 30_000
		};
		expect(clampLimits(under)).toEqual(under);
	});
});

describe('delegation graph helpers', () => {	it('finds a cycle and reports its path', () => {
		const edges = new Map([
			['a', ['b']],
			['b', ['c']],
			['c', ['a']]
		]);
		expect(findCycle(edges)).toEqual(['a', 'b', 'c', 'a']);
	});

	it('counts the longest chain in hops', () => {
		const edges = new Map([
			['a', ['b']],
			['b', ['c']],
			['c', []]
		]);
		expect(longestChain('a', edges)).toBe(2);
	});
});

describe('validateAgainst', () => {
	it('reports a missing required property with one leading slash', () => {
		const problems = validateAgainst({ type: 'object', required: ['query'] }, {});
		expect(problems).toContain('/query is required');
	});

	it('reports an unusable schema instead of throwing', () => {
		expect(validateAgainst({ type: 'object', properties: 'nope' }, {})).not.toHaveLength(0);
	});

	it('rejects an unknown type keyword', () => {
		expect(validateAgainst({ type: 'tuple' }, [])).toEqual([expect.stringContaining('not a JSON Schema type')]);
	});

	it('enforces enum, const, and additionalProperties', () => {
		const schema = {
			type: 'object',
			additionalProperties: false,
			required: ['mode'],
			properties: { mode: { enum: ['peer', 'write'] }, count: { type: 'integer', minimum: 1 } }
		};
		expect(validateAgainst(schema, { mode: 'peer', count: 2 })).toEqual([]);
		expect(validateAgainst(schema, { mode: 'nope' })).not.toEqual([]);
		expect(validateAgainst(schema, { mode: 'peer', extra: 1 })).not.toEqual([]);
	});
});
