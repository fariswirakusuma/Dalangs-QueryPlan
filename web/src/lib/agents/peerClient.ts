// The peer federation client.
//
// A cross-origin peer is loaded only after explicit consent, fetched without
// credentials, validated fail-closed, and then executed locally in this tab
// with the visitor's own inference slot. sly_data crosses the boundary only
// through SlyData.exportForPeer(), so a field the network does not mark
// peer_allowed never leaves the browser.

import type { NetworkDefinition } from '#lib/types/agent';
import type { MetricsSink } from '#lib/types/telemetry';
import type { ConsentGate } from './consentGuard';
import { SlyData, stripInboundSlyData } from './slydataGuard';
import { executePeerFrontAgent } from './peerExecutor';
import { endpointOrigin, type InferenceConfig } from './inference';
import {
	destinationIdentity,
	parsePeerReference,
	resolvePeerDefinitionUrl,
	validateMcpUrl,
	type PeerReference,
	type PeerResult
} from './peerUrl';
import { originProblem, selectPeerNetwork } from './peerManifest';
import { PeerTransport } from './peerTransport';
import { clampLimits, validatePeerNetwork } from './validator';

export interface PeerClientOptions {
	network: NetworkDefinition;
	consent: ConsentGate;
	metrics: MetricsSink;
	inference: InferenceConfig | null;
	agentInference: Record<string, InferenceConfig>;
	/** Demo fallback served from the same origin when the peer host is absent. */
	fallback?: string;
	timeoutMs?: number;
	/** Fired just before the peer manifest is fetched. */
	onContact?: (origin: string, purpose: string) => void;
}

export class PeerClient {
	#network: NetworkDefinition;
	#consent: ConsentGate;
	#metrics: MetricsSink;
	#inference: InferenceConfig | null;
	#agentInference: Record<string, InferenceConfig>;
	#fallback?: string;
	#transport: PeerTransport;
	#onContact?: (origin: string, purpose: string) => void;

	constructor(options: PeerClientOptions) {
		this.#network = options.network;
		this.#consent = options.consent;
		this.#metrics = options.metrics;
		this.#inference = options.inference;
		this.#agentInference = options.agentInference;
		this.#fallback = options.fallback;
		this.#onContact = options.onContact;
		this.#transport = new PeerTransport({ metrics: options.metrics, timeoutMs: options.timeoutMs });
	}

	/**
	 * Cross-site peer call. Consent is required before the network is loaded, and
	 * the payload is the peer export of sly_data, which drops every field the
	 * contract does not allow to cross. When `peerUrl` is provided, loads that
	 * peer site's agent-manifest.json and network definition via CORS GET
	 * without credentials, validates fail-closed, and executes its front agent
	 * locally in this browser using only the caller's inference config.
	 */
	async callPeer(input: {
		query: string;
		planSummary: string;
		preset?: string;
		peerUrl?: string;
		catalogStats?: unknown;
	}, spend?: () => boolean): Promise<PeerResult> {
		// One counter per run: the orchestrator supplies it so every peer fetch
		// and every MCP call share the same budget. A standalone call gets its
		// own bounded counter, never a lifetime one.
		const budget = spend ?? this.#localSpend();
		const customPeer = input.peerUrl?.trim();
		if (customPeer) {
			const ref = parsePeerReference(customPeer);
			const decision = await this.#consent.request({
				kind: 'peer_network_load',
				title: 'Load cross-origin peer network?',
				detail:
					'This fetches agent-manifest.json without credentials, validates its network fail-closed, and executes its front agent locally in this browser. The delegated request text is forwarded; no private sly_data field is shared unless the loaded peer identity exactly matches a peer declared with an allow rule. BYOK keys never leave this tab.',
				target: ref.manifestUrl,
				arguments: {
					manifest_url: ref.manifestUrl,
					network: ref.networkName ?? '(single)',
					sly_data: 'destination-scoped allow rule, deny by default'
				}
			});
			if (decision === 'denied') {
				return { outcome: 'refused', source: 'consent', detail: 'visitor declined', keySent: false };
			}

			// The destination identity is not known until the manifest loads, so
			// the allow-list is resolved there. An undeclared peer gets nothing.
			return this.#loadAndExecutePeer(ref, input, budget);
		}

		const peer = this.#network.peers[0];
		if (!peer) throw new Error('this network declares no peer');

		// Profile 0.3: the peer is a published network, not a remote execution
		// service. Resolve its manifest (or `<base>/<network>` link) and run the
		// front agent locally with the caller's router.
		const ref = parsePeerReference(peer.manifest);
		const decision = await this.#consent.request({
			kind: 'peer_network_load',
			title: `Load the ${peer.id} peer network?`,
			detail:
				'This fetches the peer manifest without credentials, validates its network fail-closed, and executes its front agent locally in this browser. Only peer_allowed sly_data fields are shared; local_only stats and BYOK keys stay in this tab.',
			target: ref.manifestUrl,
			arguments: { agent: peer.agent, sly_data_in: peer.sly_data_in }
		});
		if (decision === 'denied') {
			return { outcome: 'refused', source: 'consent', detail: 'visitor declined', keySent: false };
		}

		// The destination identity is resolved from the loaded manifest; the
		// peer manifest may narrow the allow-list further but never widen it.
		const direct = await this.#loadAndExecutePeer(ref, input, budget);
		// Falling back is only safe when the connection never opened: a request
		// that was dispatched and then timed out reports unknown_outcome and is
		// never retried, because a retry could repeat a write.
		if (direct.outcome === 'unreachable' && this.#fallback) {
			// The demo document is same-origin and read-only: nothing private crossed.
			this.#metrics.record('sly_data_filtered_fields_count', 0);
			return { ...(await this.#transport.readDemo(this.#fallback)), keySent: false };
		}
		return direct;
	}

	/**
	 * Probes a user-supplied MCP endpoint after explicit consent. Validation is
	 * fail-closed, the probe never sends credentials, and it speaks the MCP
	 * JSON-RPC handshake instead of guessing with a GET.
	 */
	async probeMcpEndpoint(rawUrl: string): Promise<string> {
		let target: string;
		try {
			target = validateMcpUrl(rawUrl);
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			this.#metrics.record('operation_outcome_status', 'failed');
			return `Fail-closed: ${detail}`;
		}

		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), this.#transport.timeoutMs);
		try {
			const response = await fetch(target, {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					Accept: 'application/json, text/event-stream'
				},
				credentials: 'omit',
				body: JSON.stringify({
					jsonrpc: '2.0',
					id: 1,
					method: 'initialize',
					params: {
						protocolVersion: '2025-06-18',
						capabilities: {},
						clientInfo: { name: 'dalangs-queryplan', version: '1.0.0' }
					}
				}),
				signal: controller.signal
			});
			if (response.status === 401 || response.status === 403) {
				this.#metrics.record('operation_outcome_status', 'refused');
				return `Fail-closed: MCP endpoint ${target} requires authorization (HTTP ${response.status}); no credentials were sent.`;
			}
			if (!response.ok) {
				this.#metrics.record('operation_outcome_status', 'failed');
				return `Fail-closed: MCP endpoint ${target} rejected initialize with HTTP ${response.status}.`;
			}
			this.#metrics.record('operation_outcome_status', 'success');
			return `MCP endpoint answered initialize with consent: ${target} (HTTP ${response.status}).`;
		} catch (error) {
			if (controller.signal.aborted) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return `Fail-closed: MCP endpoint ${target} did not answer before timeout; no retry was attempted.`;
			}
			this.#metrics.record('operation_outcome_status', 'failed');
			const detail = error instanceof Error ? error.message : String(error);
			return `Fail-closed: MCP endpoint unreachable (${detail}).`;
		} finally {
			clearTimeout(timer);
		}
	}

	/**
	 * Both directions of the published private-context rule, keyed by the exact
	 * destination identity. `sly_data_in` is what this network may send to the
	 * peer; `sly_data_out` is what it accepts back. An undeclared destination,
	 * or a peer without a rule, gets nothing in either direction.
	 */
	#destinationPolicy(destination: string): { inbound: readonly string[]; outbound: readonly string[] } {
		for (const peer of this.#network.peers) {
			let ref: PeerReference;
			try {
				ref = parsePeerReference(peer.manifest);
			} catch {
				continue;
			}
			if (!ref.networkName) continue;
			if (destinationIdentity(ref.manifestUrl, ref.networkName) === destination) {
				return { inbound: peer.sly_data_in, outbound: peer.sly_data_out ?? [] };
			}
		}
		return { inbound: [], outbound: [] };
	}

	/** Standalone calls (no run) still get a bounded counter for this call only. */
	#localSpend(): () => boolean {
		const ceiling = clampLimits(this.#network.limits).max_remote_calls;
		let used = 0;
		return () => used++ < ceiling;
	}

	#preparePeerSlyData(
		input: { query: string; planSummary: string; catalogStats?: unknown },
		allowed: readonly string[]
	): Record<string, unknown> {
		const sly = SlyData.fromNetwork(this.#network.sly_data.fields);
		sly.put('query_text', input.query);
		sly.put('plan_summary', input.planSummary);
		if (input.catalogStats !== undefined) {
			sly.put('catalog_stats', input.catalogStats);
		}
		const exported = sly.exportForPeer();
		const allow = new Set(allowed);
		const data = Object.fromEntries(Object.entries(exported.data).filter(([name]) => allow.has(name)));
		const dropped = Object.keys(exported.data).length - Object.keys(data).length;
		this.#metrics.record('sly_data_filtered_fields_count', exported.filtered + dropped);
		return data;
	}

	/** Hard ceiling on outbound calls, from the run context or this call. */
	#remoteCallsExceeded(source: string): PeerResult {
		return { outcome: 'refused', source, detail: 'max_remote_calls reached', keySent: false };
	}

	/**
	 * Fetches a peer document. A cross-origin redirect is a new destination:
	 * the visitor is asked before that origin is contacted. Same-origin hops are
	 * handled by the transport.
	 */
	async #fetchWithConsent(
		url: string,
		spend: () => boolean
	): Promise<{ data: unknown } | { result: PeerResult }> {
		let current = url;
		for (let hop = 0; hop < 4; hop++) {
			if (!spend()) return { result: this.#remoteCallsExceeded('peer') };
			const fetched = await this.#transport.fetchJson(current);
			if (!('redirect' in fetched)) return fetched;
			const decision = await this.#consent.request({
				kind: 'peer_network_load',
				title: 'Follow the peer redirect?',
				detail:
					'The peer redirected to another origin. That origin is a new destination; it is contacted without credentials only if you approve.',
				target: fetched.redirect,
				arguments: { from: current, to: fetched.redirect }
			});
			if (decision === 'denied') {
				return {
					result: { outcome: 'refused', source: 'consent', detail: 'visitor declined the redirect' }
				};
			}
			current = fetched.redirect;
		}
		return {
			result: { outcome: 'refused', source: 'peer', detail: 'too many peer redirects' }
		};
	}

	async #loadAndExecutePeer(
		ref: PeerReference,
		input: { query: string; planSummary: string; catalogStats?: unknown },
		spend: () => boolean
	): Promise<PeerResult> {
		// No fallback URL: the manifest is the exact one the visitor consented
		// to. A miss is a failure, never a retry against a different document.
		const manifestUrl = ref.manifestUrl;
		this.#onContact?.(endpointOrigin(manifestUrl), 'peer network');
		const manifestFetch = await this.#fetchWithConsent(manifestUrl, spend);
		if ('result' in manifestFetch) return { ...manifestFetch.result, keySent: false };
		const manifestData: unknown = manifestFetch.data;

		const manifest = isRecord(manifestData) ? manifestData : {};
		const selected = selectPeerNetwork(manifest, ref.networkName);
		if ('error' in selected) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return { outcome: 'refused', source: 'peer_validation', detail: selected.error, keySent: false };
		}
		// The manifest must belong to the origin it was served from, or a
		// malicious document could borrow another site's identity.
		const originError = originProblem(manifest, manifestUrl);
		if (originError) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return { outcome: 'refused', source: 'peer_validation', detail: originError, keySent: false };
		}
		const { definitionRef, declaredFront, peerId } = selected;

		// Destination-scoped: the policy is keyed by the loaded network's exact
		// identity, never inherited from the caller's peer entry or the first
		// hop. An undeclared identity means no private field travels either way.
		const destination = destinationIdentity(manifestUrl, selected.networkName);
		const policy = this.#destinationPolicy(destination);
		const exported = this.#preparePeerSlyData(input, policy.inbound);

		const peerSly =
			isRecord(manifest.sly_data) && Array.isArray(manifest.sly_data.accepts)
				? new Set(manifest.sly_data.accepts.filter((f): f is string => typeof f === 'string'))
				: null;
		const peerScopedData = peerSly
			? Object.fromEntries(Object.entries(exported).filter(([key]) => peerSly.has(key)))
			: exported;

		let definitionUrl: string;
		try {
			definitionUrl = resolvePeerDefinitionUrl(definitionRef, manifestUrl);
		} catch (error) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'refused',
				source: 'peer_validation',
				detail: error instanceof Error ? error.message : String(error),
				keySent: false
			};
		}

		const manifestOrigin = manifestUrl.startsWith('/') ? '' : new URL(manifestUrl).origin;
		const definitionOrigin = definitionUrl.startsWith('/') ? manifestOrigin : new URL(definitionUrl).origin;
		if (definitionOrigin !== manifestOrigin) {
			const decision = await this.#consent.request({
				kind: 'peer_network_load',
				title: 'Load the peer network definition from another origin?',
				detail:
					'The manifest points to a network definition on a different origin. It is fetched without credentials and validated fail-closed before execution.',
				target: definitionUrl,
				arguments: { manifest_url: manifestUrl, definition_url: definitionUrl }
			});
			if (decision === 'denied') {
				return { outcome: 'refused', source: 'consent', detail: 'visitor declined', keySent: false };
			}
		}

		let definition: unknown = manifest;
		if (definitionUrl !== manifestUrl) {
			const defFetch = await this.#fetchWithConsent(definitionUrl, spend);
			if ('result' in defFetch) return { ...defFetch.result, keySent: false };
			definition = defFetch.data;
		}

		const validated = validatePeerNetwork(definition, declaredFront);
		if (validated.problems.length > 0 || !validated.frontAgent) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'refused',
				source: 'peer_validation',
				detail: `peer network rejected before execution: ${validated.problems.join('; ')}`,
				keySent: false
			};
		}

		const slot = this.#inference ?? Object.values(this.#agentInference)[0] ?? null;
		const result = await executePeerFrontAgent({
			slot,
			peerId,
			frontAgent: validated.frontAgent,
			requestText: input.query,
			slyData: peerScopedData,
			policy: manifest.policy,
			metrics: this.#metrics,
			timeoutMs: this.#transport.timeoutMs
		});
		// Inbound is filtered by the published upstream rule: a peer cannot hand
		// back a private field this network did not allow in `sly_data_out`.
		const declared = this.#network.sly_data.fields.map((field) => field.name);
		return { ...result, body: stripInboundSlyData(result.body, policy.outbound, declared), keySent: false };
	}
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}
