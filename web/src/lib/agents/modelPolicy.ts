// Model capability preflight: the manifest's model_policy is the gate between
// discovery and any model or Wasm call. Pure functions so the reason is
// deterministic and testable before a network request exists.

import type { ModelPolicy } from '#lib/types/agent';

/** One active model slot, normalized from router/BYOK settings. */
export interface ModelSlot {
	mode: 'router' | 'byok';
	model?: string;
	/** Advertised context window, when the picker knows it. */
	contextTokens?: number;
}

export class ModelPolicyError extends Error {
	constructor(readonly reason: string) {
		super(reason);
		this.name = 'ModelPolicyError';
	}
}

/**
 * Returns the first deterministic refusal, or null when every active slot is
 * allowed. An empty slot list means the run is deterministic and calls no model.
 */
/**
 * supported_models is an allowlist of exact ids or `*` patterns (`*:free`,
 * `openrouter/*`). A pattern is still a declaration: nothing matches by default.
 */
function matchesAny(patterns: string[], model: string): boolean {
	return patterns.some((pattern) => {
		if (pattern === '*byok*') return false;
		if (!pattern.includes('*')) return pattern.toLowerCase() === model.toLowerCase();
		const escaped = pattern
			.split('*')
			.map((part) => part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
			.join('.*');
		return new RegExp(`^${escaped}$`, 'i').test(model);
	});
}

export function matchesModelPattern(patterns: string[], model: string): boolean {
	return matchesAny(patterns, model);
}

/**
 * The site may declare a tested set for the full tool-calling loop. An empty
 * model means "site default", and policies without the list keep the legacy
 * supported_models-only behavior. BYOK is intentionally not restricted here:
 * spec lets visitors use any compatible endpoint, with a UI warning instead.
 */
export function isToolCallingModelVerified(policy: ModelPolicy | null | undefined, model: string): boolean {
	const trimmed = (model ?? '').trim();
	if (trimmed === '') return true;
	const verified = policy?.tool_calling_models;
	if (!Array.isArray(verified) || verified.length === 0) return true;
	return matchesAny(verified, trimmed);
}

export function preflightModel(policy: ModelPolicy | null, slots: ModelSlot[]): string | null {
	if (!policy) return 'the manifest publishes no inference.model_policy';
	if (policy.tool_calling !== true) {
		return 'inference.model_policy.tool_calling is false; this runtime requires tool calling';
	}
	if (!Number.isInteger(policy.min_context_tokens) || policy.min_context_tokens <= 0) {
		return 'inference.model_policy.min_context_tokens must be a positive integer';
	}
	if (!Array.isArray(policy.supported_models) || policy.supported_models.length === 0) {
		return 'inference.model_policy.supported_models is empty';
	}

	const anyByok = policy.supported_models.includes('*byok*');
	for (const slot of slots) {
		const model = (slot.model ?? '').trim();
		if (slot.mode === 'byok') {
			if (!anyByok) {
				return `BYOK model ${model || '(unset)'} is not permitted; add "*byok*" to inference.model_policy.supported_models`;
			}
		} else {
			if (model !== '' && !matchesAny(policy.supported_models, model)) {
				return `model ${model} is not listed in inference.model_policy.supported_models`;
			}
			if (!isToolCallingModelVerified(policy, model)) {
				return `model ${model || '(proxy default)'} is not listed in inference.model_policy.tool_calling_models; choose a verified free model, use BYOK, or compute locally`;
			}
		}

		if (typeof slot.contextTokens === 'number' && slot.contextTokens > 0) {
			if (slot.contextTokens < policy.min_context_tokens) {
				return `model ${model || '(proxy default)'} advertises ${slot.contextTokens} context tokens, below inference.model_policy.min_context_tokens ${policy.min_context_tokens}`;
			}
		}
	}
	return null;
}
