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
import { SlyData } from './slydataGuard';
import { executePeerFrontAgent } from './peerExecutor';
import type { InferenceConfig } from './inference';
import { resolvePeerDefinitionUrl, validateMcpUrl, validatePeerUrl, type PeerResult } from './peerUrl';
import { PeerTransport } from './peerTransport';
import { validatePeerNetwork } from './validator';

export interface PeerClientOptions {
	network: NetworkDefinition;
	consent: ConsentGate;
	metrics: MetricsSink;
	inference: InferenceConfig | null;
	agentInference: Record<string, InferenceConfig>;
	/** Demo fallback served from the same origin when the peer host is absent. */
	fallback?: string;
	timeoutMs?: number;
}

export class PeerClient {
	#network: NetworkDefinition;
	#consent: ConsentGate;
	#metrics: MetricsSink;
	#inference: InferenceConfig | null;
	#agentInference: Record<string, InferenceConfig>;
	#fallback?: string;
	#transport: PeerTransport;
	#remoteCalls = 0;

	constructor(options: PeerClientOptions) {
		this.#network = options.network;
		this.#consent = options.consent;
		this.#metrics = options.metrics;
		this.#inference = options.inference;
		this.#agentInference = options.agentInference;
		this.#fallback = options.fallback;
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
	}): Promise<PeerResult> {
		const customPeer = input.peerUrl?.trim();
		if (customPeer) {
			const manifestUrl = validatePeerUrl(customPeer);
			const decision = await this.#consent.request({
				kind: 'peer_network_load',
				title: 'Load cross-origin peer network?',
				detail:
					'This fetches agent-manifest.json without credentials, validates its network fail-closed, and executes its front agent locally in this browser. Only peer_allowed sly_data fields are shared; local_only stats and BYOK keys never leave this tab.',
				target: manifestUrl,
				arguments: { manifest_url: manifestUrl, sly_data_in: ['query_text', 'plan_summary'] }
			});
			if (decision === 'denied') return { outcome: 'refused', source: 'consent', detail: 'visitor declined' };

			const exported = this.#preparePeerSlyData(input);
			return this.#loadAndExecutePeer(manifestUrl, exported);
		}

		const peer = this.#network.peers[0];
		if (!peer) throw new Error('this network declares no peer');

		const decision = await this.#consent.request({
			kind: 'peer_network_load',
			title: `Load the ${peer.id} peer network?`,
			detail:
				'This sends a same-origin-safe summary to a cross-origin agent site. Only the sly_data fields the network declares as peer_allowed will travel; everything else stays in this tab.',
			target: peer.manifest,
			arguments: { agent: peer.agent, sly_data_in: peer.sly_data_in }
		});
		if (decision === 'denied') return { outcome: 'refused', source: 'consent', detail: 'visitor declined' };

		const exported = this.#preparePeerSlyData(input);
		if (!this.#spendRemoteCall()) return this.#remoteCallsExceeded('peer');
		const direct = await this.#transport.post(peer.manifest, peer.agent, exported);
		// Falling back is only safe when the connection never opened: a request
		// that was dispatched and then timed out reports unknown_outcome and is
		// never retried, because a retry could repeat a write.
		if (direct.outcome === 'unreachable' && this.#fallback) {
			return this.#transport.readDemo(this.#fallback);
		}
		return direct;
	}

	/** MCP discovery is gated even when the network declares no MCP servers. */
	async discoverMcp(): Promise<{ servers: string[] }> {
		const decision = await this.#consent.request({
			kind: 'mcp_discovery',
			title: 'Discover MCP services?',
			detail:
				'Discovery contacts third-party MCP endpoints. This network declares none, so nothing will be contacted; the consent gate still applies.',
			target: 'mcp://declared-servers'
		});
		if (decision === 'denied') return { servers: [] };
		const declared = (this.#network as unknown as { mcp?: { servers?: string[] } }).mcp?.servers ?? [];
		return { servers: declared };
	}

	/**
	 * Probes a user-supplied MCP endpoint after explicit consent. Validation is
	 * fail-closed and the probe never sends credentials.
	 */
	async probeMcpEndpoint(rawUrl: string): Promise<{ ok: boolean; detail: string }> {
		let target: string;
		try {
			target = validateMcpUrl(rawUrl);
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			this.#metrics.record('operation_outcome_status', 'failed');
			return { ok: false, detail: `Fail-closed: ${detail}` };
		}

		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), this.#transport.timeoutMs);
		try {
			const response = await fetch(target, {
				method: 'GET',
				headers: { Accept: 'application/json, text/event-stream, */*' },
				credentials: 'omit',
				signal: controller.signal
			});
			if (!response.ok) {
				this.#metrics.record('operation_outcome_status', 'failed');
				return { ok: false, detail: `Fail-closed: MCP endpoint ${target} replied HTTP ${response.status}.` };
			}
			this.#metrics.record('operation_outcome_status', 'success');
			return { ok: true, detail: `MCP endpoint reachable with consent: ${target} (HTTP ${response.status}).` };
		} catch (error) {
			if (controller.signal.aborted) {
				this.#metrics.record('operation_outcome_status', 'unknown_outcome');
				return {
					ok: false,
					detail: `Fail-closed: MCP endpoint ${target} did not answer before timeout; no retry was attempted.`
				};
			}
			this.#metrics.record('operation_outcome_status', 'failed');
			const detail = error instanceof Error ? error.message : String(error);
			return { ok: false, detail: `Fail-closed: MCP endpoint unreachable (${detail}).` };
		} finally {
			clearTimeout(timer);
		}
	}

	#preparePeerSlyData(input: { query: string; planSummary: string; catalogStats?: unknown }): Record<string, unknown> {
		const sly = SlyData.fromNetwork(this.#network.sly_data.fields);
		sly.put('query_text', input.query);
		sly.put('plan_summary', input.planSummary);
		if (input.catalogStats !== undefined) {
			sly.put('catalog_stats', input.catalogStats);
		}
		const exported = sly.exportForPeer();
		this.#metrics.record('sly_data_filtered_fields_count', exported.filtered);
		return exported.data;
	}

	/** Hard ceiling on outbound calls, from the network definition. */
	#spendRemoteCall(): boolean {
		if (this.#remoteCalls >= this.#network.limits.max_remote_calls) return false;
		this.#remoteCalls++;
		return true;
	}

	#remoteCallsExceeded(source: string): PeerResult {
		return { outcome: 'refused', source, detail: 'max_remote_calls reached' };
	}

	async #loadAndExecutePeer(manifestUrl: string, slyData: Record<string, unknown>): Promise<PeerResult> {
		const source = 'peer_local_runtime';
		if (!this.#spendRemoteCall()) return this.#remoteCallsExceeded(source);

		const manifestFetch = await this.#transport.fetchJson(manifestUrl);
		if ('result' in manifestFetch) return manifestFetch.result;
		const manifest = isRecord(manifestFetch.data) ? manifestFetch.data : {};
		const networkMeta = isRecord(manifest.network) ? manifest.network : {};

		const peerSly =
			isRecord(manifest.sly_data) && Array.isArray(manifest.sly_data.accepts)
				? new Set(manifest.sly_data.accepts.filter((f): f is string => typeof f === 'string'))
				: null;
		const peerScopedData = peerSly
			? Object.fromEntries(Object.entries(slyData).filter(([key]) => peerSly.has(key)))
			: slyData;

		let definitionUrl: string;
		try {
			definitionUrl = resolvePeerDefinitionUrl(networkMeta.network_definition, manifestUrl);
		} catch (error) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'refused',
				source: 'peer_validation',
				detail: error instanceof Error ? error.message : String(error)
			};
		}

		let definition: unknown = manifest;
		if (definitionUrl !== manifestUrl) {
			if (!this.#spendRemoteCall()) return this.#remoteCallsExceeded(source);
			const defFetch = await this.#transport.fetchJson(definitionUrl);
			if ('result' in defFetch) return defFetch.result;
			definition = defFetch.data;
		}

		const declaredFront = typeof networkMeta.front_agent === 'string' ? networkMeta.front_agent : undefined;
		const validated = validatePeerNetwork(definition, declaredFront);
		if (validated.problems.length > 0 || !validated.frontAgent) {
			this.#metrics.record('operation_outcome_status', 'failed');
			return {
				outcome: 'refused',
				source: 'peer_validation',
				detail: `peer network rejected before execution: ${validated.problems.join('; ')}`
			};
		}

		const peerId = typeof networkMeta.id === 'string' && networkMeta.id ? networkMeta.id : manifestUrl;
		const slot = this.#inference ?? Object.values(this.#agentInference)[0] ?? null;
		return executePeerFrontAgent({
			slot,
			peerId,
			frontAgent: validated.frontAgent,
			slyData: peerScopedData,
			policy: manifest.policy,
			metrics: this.#metrics,
			timeoutMs: this.#transport.timeoutMs
		});
	}
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}
