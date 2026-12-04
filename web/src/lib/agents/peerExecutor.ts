// Executes a validated peer graph inside this browser.
//
// The peer definition is read-only data, so nothing here can write to the peer
// site. With no inference slot the answer lists the validated graph; with a
// slot, the caller's own router runs the front agent and its declared internal
// agents (bounded) and returns a per-agent trace. A timeout after dispatch is
// unknown_outcome and is never retried. The credential is only ever attached by
// streamChat to the caller's router; the peer receives sly_data only.

import type { MetricsSink } from '#lib/types/telemetry';
import { isAbort } from './errors';
import { parseJsonAnswer, streamChat, type ChatMessage, type InferenceConfig } from './inference';
import type { PeerResult } from './peerUrl';
import type { PeerFrontAgent, PeerGraphAgent } from './validator';

export interface PeerExecution {
	slot: InferenceConfig | null;
	peerId: string;
	frontAgent: PeerFrontAgent;
	/** The delegated request text: conversation, not private sly_data. */
	requestText?: string;
	slyData: Record<string, unknown>;
	policy: unknown;
	metrics: MetricsSink;
	timeoutMs: number;
}

interface PeerTraceStep {
	agent: string;
	mode: 'inference' | 'deterministic' | 'failed';
	ms: number;
	summary: string;
}

const MAX_PEER_AGENTS = 6;
const MAX_PEER_DEPTH = 3;

function nodes(front: PeerFrontAgent): PeerGraphAgent[] {
	if (front.graph.length > 0) return front.graph;
	return [{ name: front.name, instructions: front.instructions, delegates: [] }];
}

export async function executePeerFrontAgent(exec: PeerExecution): Promise<PeerResult> {
	const source = 'peer_local_runtime';
	const slyDataSent = Object.keys(exec.slyData);
	const graph = nodes(exec.frontAgent);
	const trace: PeerTraceStep[] = [];

	if (!exec.slot) {
		for (const agent of graph) {
			trace.push({
				agent: agent.name,
				mode: 'deterministic',
				ms: 0,
				summary: 'validated read-only peer agent'
			});
		}
		exec.metrics.record('operation_outcome_status', 'success');
		return {
			outcome: 'answered',
			source,
			keySent: false,
			body: {
				peer: exec.peerId,
				front_agent: exec.frontAgent.name,
				validated_agents: exec.frontAgent.agents,
				mode: 'deterministic',
				router: 'caller',
				credential_sent: false,
				sly_data_sent: slyDataSent,
				instructions_preview: exec.frontAgent.instructions.slice(0, 180),
				policy: exec.policy ?? null,
				trace
			}
		};
	}

	const controller = new AbortController();
	const timer = setTimeout(() => controller.abort(), Math.max(exec.timeoutMs, 15000));
	const byName = new Map(graph.map((agent) => [agent.name, agent]));
	const ran = new Set<string>();
	let frontText = '';

	const run = async (name: string, depth: number, parent: string | null): Promise<string | null> => {
		if (depth > MAX_PEER_DEPTH || ran.size >= MAX_PEER_AGENTS) return null;
		const agent = byName.get(name);
		if (!agent || ran.has(name)) return null;
		ran.add(name);
		const started = performance.now();
		try {
			const messages: ChatMessage[] = [
				{
					role: 'system',
					content: `${agent.instructions}\nRespond read-only with a concise JSON verdict or summary based only on the provided sly_data.`
				},
				{
					role: 'user',
					content: JSON.stringify({
						peer: exec.peerId,
						agent: name,
						...(exec.requestText ? { request: exec.requestText } : {}),
						sly_data: exec.slyData,
						...(parent ? { parent: parent.slice(0, 1200) } : {})
					})
				}
			];
			const result = await streamChat(exec.slot!, messages, [], { signal: controller.signal });
			exec.metrics.record('llm_ttft_ms', result.ttftMs);
			exec.metrics.record('llm_stream_duration_ms', result.streamMs);
			exec.metrics.record('proxy_sse_chunks', result.chunkCount);
			exec.metrics.record('proxy_bytes_transferred', result.bytesTransferred);
			const parsed = parseJsonAnswer(result.text);
			trace.push({
				agent: name,
				mode: 'inference',
				ms: performance.now() - started,
				summary: (parsed ? JSON.stringify(parsed) : result.text).slice(0, 300)
			});
			if (name === exec.frontAgent.name) frontText = result.text;
			for (const child of agent.delegates) {
				await run(child, depth + 1, result.text);
			}
			return result.text;
		} catch (error) {
			if (controller.signal.aborted || isAbort(error)) throw error;
			trace.push({
				agent: name,
				mode: 'failed',
				ms: performance.now() - started,
				summary: error instanceof Error ? error.message : String(error)
			});
			if (name === exec.frontAgent.name) throw error;
			return null;
		}
	};

	try {
		const answer = await run(exec.frontAgent.name, 0, null);
		exec.metrics.record('operation_outcome_status', 'success');
		const parsed = parseJsonAnswer(frontText || answer || '');
		return {
			outcome: 'answered',
			source,
			keySent: false,
			body: {
				peer: exec.peerId,
				front_agent: exec.frontAgent.name,
				validated_agents: exec.frontAgent.agents,
				mode: 'inference',
				router: 'caller',
				credential_sent: false,
				sly_data_sent: slyDataSent,
				response: parsed ?? frontText ?? answer,
				trace
			}
		};
	} catch (error) {
		if (controller.signal.aborted || isAbort(error)) {
			exec.metrics.record('operation_outcome_status', 'unknown_outcome');
			return {
				outcome: 'unknown_outcome',
				source,
				keySent: false,
				detail: 'peer inference timed out in the browser; operation outcome is unknown'
			};
		}
		exec.metrics.record('operation_outcome_status', 'failed');
		return {
			outcome: 'unreachable',
			source,
			keySent: false,
			detail: error instanceof Error ? error.message : String(error)
		};
	} finally {
		clearTimeout(timer);
	}
}
