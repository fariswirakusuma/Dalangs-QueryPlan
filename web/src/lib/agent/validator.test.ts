import { describe, expect, it } from 'vitest';
import { findCycle, longestChain, validateAgainst, validateContractSet, validateManifest, validateNetwork } from './validator';
import type { NetworkDefinition } from '#lib/contracts/network';
import network from '../../../static/dalangs_network.json';
import manifest from '../../../static/agent-manifest.json';

function published(): NetworkDefinition {
	return structuredClone(network) as unknown as NetworkDefinition;
}

function clone(): NetworkDefinition {
	return structuredClone(published());
}

describe('validateNetwork', () => {
	it('accepts the published network', () => {
		expect(validateNetwork(published())).toEqual([]);
	});

	it('rejects a front_agent that is not declared', () => {
		const def = clone();
		def.front_agent = 'ghost';
		expect(validateNetwork(def).join()).toContain('front_agent ghost');
	});

	it('rejects duplicate agent names', () => {
		const def = clone();
		def.agents.push(structuredClone(def.agents[0]));
		expect(validateNetwork(def).join()).toContain('declared twice');
	});

	it('rejects a delegation to an agent outside the network', () => {
		const def = clone();
		def.agents[0].allow_delegation = ['nobody'];
		expect(validateNetwork(def).join()).toContain('undeclared agent nobody');
	});

	it('rejects a delegation cycle', () => {
		const def = clone();
		def.agents[1].allow_delegation = ['query_orchestrator'];
		expect(validateNetwork(def).join()).toContain('delegation cycle');
	});

	it('rejects a resolved network that still carries includes', () => {
		const def = clone();
		def.resolution.includes = ['other.hocon'];
		expect(validateNetwork(def).join()).toContain('includes must be empty');
	});

	it('rejects a tool that is not a local site action over the worker', () => {
		const def = clone();
		def.tools[0].type = 'remote_http';
		expect(validateNetwork(def).join()).toContain('unsupported type');
	});

	it('rejects a delegation depth above the declared limit', () => {
		const def = clone();
		def.limits.max_delegation_depth = 1;
		def.agents[1].allow_delegation = ['index_projector'];
		expect(validateNetwork(def).join()).toContain('max_delegation_depth');
	});

	it('rejects a network that is not deny-by-default', () => {
		const def = clone();
		def.sly_data.policy = 'allow_all';
		expect(validateNetwork(def).join()).toContain('deny_by_default');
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
		doc.peers = [];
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
		expect(validateContractSet(doc, published()).join()).toContain('credential_storage must be "memory_only"');
	});
});

describe('delegation graph helpers', () => {
	it('finds a cycle and reports its path', () => {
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
	it('reports a missing required property', () => {
		const problems = validateAgainst({ type: 'object', required: ['query'] }, {});
		expect(problems.join()).toContain('query');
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
