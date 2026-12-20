// The two network operations a peer call can make, and nothing else.
//
// Every fetch is credential-less, has a hard timeout, and maps its failure onto
// a PeerResult: a dispatched request that times out is unknown_outcome (it is
// never retried, because it may have been a write), while a connection that
// never opened is unreachable.

import type { MetricsSink } from '#lib/types/telemetry';
import { isAbort } from './errors';
import { parseUntrustedJson } from './json-safety';
import { fetchLimited, RemoteTimeoutError } from './remoteFetch';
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
	async fetchJson(
		url: string
	): Promise<{ data: unknown } | { result: PeerResult } | { redirect: string }> {
		try {
			let current = url;
			for (let hop = 0; hop < 4; hop++) {
				const { response, text } = await fetchLimited(
					current,
					{
						method: 'GET',
						headers: { Accept: 'application/json' },
						credentials: 'omit',
						// A redirect to another origin is a new destination. Same-origin
						// redirects are followed here; a cross-origin target is returned
						// to PeerClient, which asks consent before any contact.
						redirect: 'manual'
					},
					fetch,
					this.#timeoutMs
				);
				if (response.type === 'opaqueredirect') {
					this.#metrics.record('operation_outcome_status', 'refused');
					return {
						result: {
							outcome: 'refused',
							source: 'peer',
							detail: 'the peer redirected to an unknown origin; enter the final URL to consent'
						}
					};
				}
				if (response.status >= 300 && response.status < 400) {
					const location = response.headers.get('location');
					if (!location) {
						this.#metrics.record('operation_outcome_status', 'refused');
						return {
							result: {
								outcome: 'refused',
								source: 'peer',
								detail: 'the peer redirected without a destination; enter the final URL to consent'
							}
						};
					}
					const next = new URL(location, current).toString();
					if (new URL(next).origin !== new URL(current).origin) return { redirect: next };
					current = next;
					continue;
				}
				if (!response.ok) {
					this.#metrics.record('operation_outcome_status', 'failed');
					return {
						result: {
							outcome: 'unreachable',
							source: 'peer',
							detail: `peer replied ${response.status} for ${current}`
						}
					};
				}
				const data: unknown = parseUntrustedJson(text);
				return { data };
			}
			this.#metrics.record('operation_outcome_status', 'refused');
			return {
				result: { outcome: 'refused', source: 'peer', detail: 'too many same-origin redirects' }
			};
		} catch (error) {
			if (error instanceof RemoteTimeoutError || isAbort(error)) {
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
			const { response, text } = await fetchLimited(
				url,
				{ headers: { Accept: 'application/json' }, credentials: 'omit' },
				fetch,
				this.#timeoutMs
			);
			if (!response.ok) return { outcome: 'unreachable', source: 'demo_fallback', detail: `${response.status}` };
			const body = parseUntrustedJson<{
				network?: { id?: string };
				sly_data?: { accepts?: string[] };
				policy?: unknown;
			}>(text);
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
