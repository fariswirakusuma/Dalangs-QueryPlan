// The three network operations a peer call can make, and nothing else.
//
// Every fetch is credential-less, has a hard timeout, and maps its failure onto
// a PeerResult: a dispatched request that times out is unknown_outcome (it is
// never retried, because it may have been a write), while a connection that
// never opened is unreachable.

import type { MetricsSink } from '#lib/types/telemetry';
import { isAbort } from './errors';
import type { PeerResult } from './peerUrl';

export interface PeerTransportOptions {
	metrics: MetricsSink;
	timeoutMs?: number;
}

export class PeerTransport {
	#metrics: MetricsSink;
	#timeoutMs: number;

	constructor(options: PeerTransportOptions) {
		this.#metrics = options.metrics;
		this.#timeoutMs = options.timeoutMs ?? 8000;
	}

	get timeoutMs(): number {
		return this.#timeoutMs;
	}

	/** GET a peer document without credentials. */
	async fetchJson(url: string): Promise<{ data: unknown } | { result: PeerResult }> {
		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), this.#timeoutMs);
		try {
			const response = await fetch(url, {
				method: 'GET',
				headers: { Accept: 'application/json' },
				credentials: 'omit',
				signal: controller.signal
			});
			if (!response.ok) {
				this.#metrics.record('operation_outcome_status', 'failed');
				return {
					result: {
						outcome: 'unreachable',
						source: 'peer',
						detail: `peer replied ${response.status} for ${url}`
					}
				};
			}
			const data = await response.json();
			return { data };
		} catch (error) {
			if (controller.signal.aborted || isAbort(error)) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return {
					result: {
						outcome: 'unknown_outcome',
						source: 'peer',
						detail: 'the peer did not answer before the timeout; the request is not retried'
					}
				};
			}
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				result: {
					outcome: 'unreachable',
					source: 'peer',
					detail: error instanceof Error ? error.message : String(error)
				}
			};
		} finally {
			clearTimeout(timer);
		}
	}

	/** POST one agent turn to a peer endpoint, without credentials. */
	async post(url: string, agent: string, slyData: Record<string, unknown>): Promise<PeerResult> {
		const source = 'peer';
		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), this.#timeoutMs);
		try {
			const response = await fetch(url, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', 'X-Dalangs-Peer': agent },
				credentials: 'omit',
				body: JSON.stringify({ agent, sly_data: slyData }),
				signal: controller.signal
			});
			if (!response.ok) {
				this.#metrics.record('operation_outcome_status', 'failed');
				return { outcome: 'unreachable', source, detail: `peer replied ${response.status}` };
			}
			const body = await response.json().catch(() => null);
			this.#metrics.record('operation_outcome_status', 'success');
			return { outcome: 'answered', source, body };
		} catch (error) {
			// Dispatched and then cut off: the write may have happened.
			if (controller.signal.aborted || isAbort(error)) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return {
					outcome: 'unknown_outcome',
					source,
					detail: 'the peer did not answer before the timeout; the request may have been processed, so it is not retried'
				};
			}
			if (error instanceof TypeError) {
				// Connection never opened: safe to fall back to the demo manifest.
				return { outcome: 'unreachable', source, detail: error.message };
			}
			this.#metrics.record('operation_outcome_status', 'unknown_outcome');
			return { outcome: 'unknown_outcome', source, detail: String(error) };
		} finally {
			clearTimeout(timer);
		}
	}

	/**
	 * Same-origin demo answer, used only when the peer host never opened a
	 * connection. It is a GET of the published manifest: nothing is written, and
	 * the result is labelled demo_fallback so the UI cannot pass it off as the
	 * real peer.
	 */
	async readDemo(url: string): Promise<PeerResult> {
		try {
			const response = await fetch(url, { headers: { Accept: 'application/json' } });
			if (!response.ok) return { outcome: 'unreachable', source: 'demo_fallback', detail: `${response.status}` };
			const body = (await response.json()) as {
				network?: { id?: string };
				sly_data?: { accepts?: string[] };
				policy?: unknown;
			};
			return {
				outcome: 'answered',
				source: 'demo_fallback',
				body: { peer: body.network?.id ?? 'unknown', accepts: body.sly_data?.accepts ?? [], policy: body.policy }
			};
		} catch (error) {
			return {
				outcome: 'unreachable',
				source: 'demo_fallback',
				detail: error instanceof Error ? error.message : String(error)
			};
		}
	}
}
