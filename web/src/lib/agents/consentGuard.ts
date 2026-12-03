// Explicit consent gate for the boundaries the profile requires: MCP discovery,
// MCP tool calls, loading a cross-origin peer network, and any write action.
// There is no "remember my choice": every boundary asks again, and an MCP or
// write dialog shows the target and the exact arguments before it can execute.

import type { MetricsSink } from '#lib/types/telemetry';

export type ConsentKind =
	| 'mcp_discovery'
	| 'mcp_tool_call'
	| 'peer_network_load'
	| 'write_local_site_action';
export type ConsentDecision = 'granted' | 'denied';

export interface ConsentRequest {
	id: number;
	kind: ConsentKind;
	title: string;
	detail: string;
	/** Origin, artifact, or peer URL the decision applies to. */
	target: string;
	/** Shown verbatim for write actions. */
	arguments?: unknown;
}

export class ConsentGate {
	#seq = 0;
	#current: ConsentRequest | null = null;
	#resolver: ((decision: ConsentDecision) => void) | null = null;
	#openedAt = 0;
	#listeners = new Set<(request: ConsentRequest | null) => void>();

	constructor(private readonly metrics: MetricsSink) {}

	get current(): ConsentRequest | null {
		return this.#current;
	}

	subscribe(listener: (request: ConsentRequest | null) => void): () => void {
		this.#listeners.add(listener);
		listener(this.#current);
		return () => this.#listeners.delete(listener);
	}

	request(request: Omit<ConsentRequest, 'id'>): Promise<ConsentDecision> {
		if (this.#current) return Promise.reject(new Error('a consent dialog is already open'));
		this.#current = { ...request, id: ++this.#seq };
		this.#openedAt = performance.now();
		this.#notify();
		return new Promise<ConsentDecision>((resolve) => {
			this.#resolver = resolve;
		});
	}

	decide(decision: ConsentDecision): void {
		if (!this.#current) return;
		this.metrics.record('user_consent_wait_ms', performance.now() - this.#openedAt);
		this.metrics.record('consent_decision', decision);
		const resolve = this.#resolver;
		this.#current = null;
		this.#resolver = null;
		this.#notify();
		resolve?.(decision);
	}

	/** Records a consent decision taken outside the standard request modal. */
	record(decision: ConsentDecision, waitMs = 0): void {
		this.metrics.record('user_consent_wait_ms', waitMs);
		this.metrics.record('consent_decision', decision);
	}

	#notify(): void {
		for (const listener of this.#listeners) listener(this.#current);
	}
}
