import { describe, expect, it } from 'vitest';
import { preflightModel } from './modelPolicy';
import type { ModelPolicy } from '#lib/types/agent';
import manifest from '../../../static/agent-manifest.json';

const policy = structuredClone(
	(manifest as unknown as { inference: { model_policy: ModelPolicy } }).inference.model_policy
);

function withPolicy(patch: Partial<ModelPolicy>): ModelPolicy {
	return { ...structuredClone(policy), ...patch };
}

describe('model capability preflight', () => {
	it('accepts the published default router with no pinned model', () => {
		expect(preflightModel(policy, [{ mode: 'router' }])).toBeNull();
	});

	it('accepts a router model listed in supported_models', () => {
		expect(preflightModel(policy, [{ mode: 'router', model: 'gpt-4o-mini' }])).toBeNull();
	});

	it('refuses a free model that is listed but not verified for tool calling', () => {
		expect(preflightModel(policy, [{ mode: 'router', model: 'meta-llama/llama-3.1-8b-instruct:free' }])).toContain(
			'tool_calling_models'
		);
	});

	it('accepts a declared tool-calling model and keeps BYOK unrestricted', () => {
		const verified = withPolicy({ tool_calling_models: ['openrouter/auto'] });
		expect(preflightModel(verified, [{ mode: 'router', model: 'openrouter/auto' }])).toBeNull();
		expect(preflightModel(policy, [{ mode: 'byok', model: 'meta-llama/llama-3.1-8b-instruct:free' }])).toBeNull();
		expect(preflightModel(policy, [{ mode: 'router', model: 'openrouter/auto' }])).toContain(
			'tool_calling_models'
		);
		expect(preflightModel(withPolicy({ supported_models: ['gpt-4o-mini'] }), [{ mode: 'router', model: 'openrouter/auto' }])).toContain('not listed');
	});

	it('refuses a router model that is not listed', () => {
		expect(preflightModel(policy, [{ mode: 'router', model: 'paid/model' }])).toContain(
			'not listed in inference.model_policy.supported_models'
		);
	});

	it('lets *byok* allow any BYOK model', () => {
		expect(preflightModel(policy, [{ mode: 'byok', model: 'anything/i-like' }])).toBeNull();
	});

	it('refuses BYOK when the policy has no *byok* entry', () => {
		expect(preflightModel(withPolicy({ supported_models: ['gpt-4o-mini'] }), [{ mode: 'byok', model: 'x' }])).toContain(
			'BYOK model x is not permitted'
		);
	});

	it('refuses tool_calling false before any model call', () => {
		expect(preflightModel(withPolicy({ tool_calling: false }), [{ mode: 'router' }])).toContain(
			'tool_calling is false'
		);
	});

	it('refuses a known context window below min_context_tokens', () => {
		expect(
			preflightModel(policy, [{ mode: 'router', model: 'gpt-4o-mini', contextTokens: 4096 }])
		).toContain('below inference.model_policy.min_context_tokens');
	});

	it('accepts a known context window at or above the minimum', () => {
		expect(
			preflightModel(policy, [{ mode: 'router', model: 'gpt-4o-mini', contextTokens: policy.min_context_tokens }])
		).toBeNull();
	});

	it('runs deterministically when no model slot exists', () => {
		expect(preflightModel(policy, [])).toBeNull();
	});

	it('fails closed when the manifest carries no policy', () => {
		expect(preflightModel(null, [{ mode: 'router' }])).toContain('no inference.model_policy');
	});
});
