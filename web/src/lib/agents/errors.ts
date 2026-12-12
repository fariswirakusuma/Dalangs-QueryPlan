// Structured run errors.
//
// The two execution paths fail differently and the UI has to say which one did
// what: a local Wasm run needs no network, while the agentic path depends on the
// proxy reaching an inference provider. A bare string cannot tell the visitor
// whether to open Inference settings or to compute locally.

import { InferenceError } from './inference';
import { ModelPolicyError } from './modelPolicy';

export type RunErrorKind =
	| 'no-credential'
	| 'upstream-unreachable'
	| 'upstream-error'
	| 'cancelled'
	| 'runtime';

export interface RunError {
	kind: RunErrorKind;
	title: string;
	detail: string;
	/** What the visitor can do next, shown as guidance rather than prose. */
	hint?: string;
	/** The local path always works, so it is offered for inference failures. */
	canComputeLocally: boolean;
}

export function isAbort(error: unknown): boolean {
	if (error instanceof DOMException) {
		return error.name === 'AbortError' || /cancelled by the visitor/i.test(error.message);
	}
	if (error instanceof Error) {
		return (
			error.name === 'AbortError' ||
			error.name === 'SupersededError' ||
			// AbortController.abort('cancelled by the visitor') can surface the
			// reason string as a plain Error instead of a DOMException.
			/cancelled by the visitor/i.test(error.message)
		);
	}
	// Some fetch implementations reject with the abort reason itself.
	return typeof error === 'string' && /cancelled by the visitor/i.test(error);
}

export function toRunError(error: unknown): RunError {
	if (isAbort(error)) {
		return {
			kind: 'cancelled',
			title: 'Run cancelled',
			detail: 'The run was stopped before it finished.',
			canComputeLocally: false
		};
	}

	if (error instanceof ModelPolicyError) {
		return {
			kind: 'runtime',
			title: 'Model capability preflight failed',
			detail: error.reason,
			hint: 'Choose a model allowed by the published model_policy in Inference settings, or compute the plan locally.',
			canComputeLocally: true
		};
	}

	if (error instanceof InferenceError) {
		const detail = error.message.trim();

		if (error.status === 503 || detail.includes('no_inference_credential')) {
			return {
				kind: 'no-credential',
				title: 'No inference credential',
				detail: 'The proxy holds no upstream key, so /api/chat answers 503 without calling a provider.',
				hint: 'Configure a router or BYOK endpoint in Inference settings, or compute the plan locally.',
				canComputeLocally: true
			};
		}

		if (error.status === 502 || detail.includes('upstream_unreachable')) {
			return {
				kind: 'upstream-unreachable',
				title: 'Inference upstream unreachable',
				detail: 'The proxy could not reach the inference provider and returned 502 upstream_unreachable.',
				hint: 'Set a reachable BYOK endpoint and model in Inference settings, or compute the plan locally.',
				canComputeLocally: true
			};
		}

		return {
			kind: 'upstream-error',
			title: 'Inference request failed',
			detail: detail || `The provider answered with status ${error.status}.`,
			hint: 'The provider response is shown verbatim. Check the model and key in Inference settings.',
			canComputeLocally: true
		};
	}

	return {
		kind: 'runtime',
		title: 'Run failed',
		detail: error instanceof Error ? error.message : String(error),
		canComputeLocally: false
	};
}
