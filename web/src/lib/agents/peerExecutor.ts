// Executes a validated peer front agent inside this browser.
//
// The peer definition is read-only data, so nothing here can write to the peer
// site. With no inference slot the answer is assembled deterministically from
// the validated definition; with a slot, the visitor's own router answers from
// the peer-scoped sly_data only. A timeout after dispatch is unknown_outcome and
// is never retried.

import type { MetricsSink } from '#lib/types/telemetry';
import { isAbort } from './errors';
import { parseJsonAnswer, streamChat, type ChatMessage, type InferenceConfig } from './inference';
import type { PeerResult } from './peerUrl';
import type { PeerFrontAgent } from './validator';

export interface PeerExecution {
	slot: InferenceConfig | null;
	peerId: string;
	frontAgent: PeerFrontAgent;
	slyData: Record<string, unknown>;
	policy: unknown;
	metrics: MetricsSink;
	timeoutMs: number;
}

export async function executePeerFrontAgent(exec: PeerExecution): Promise<PeerResult> {
	const source = 'peer_local_runtime';
	const slyDataSent = Object.keys(exec.slyData);

	if (!exec.slot) {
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
				policy: exec.policy ?? null
			}
		};
	}

	const controller = new AbortController();
	const timer = setTimeout(() => controller.abort(), Math.max(exec.timeoutMs, 15000));
	try {
		const messages: ChatMessage[] = [
			{
				role: 'system',
				content: `${exec.frontAgent.instructions}\nRespond read-only with a concise JSON verdict or summary based only on the provided sly_data.`
			},
			{
				role: 'user',
				content: JSON.stringify({
					peer: exec.peerId,
					front_agent: exec.frontAgent.name,
					sly_data: exec.slyData
				})
			}
		];
		const result = await streamChat(exec.slot, messages, [], { signal: controller.signal });
		exec.metrics.record('llm_ttft_ms', result.ttftMs);
		exec.metrics.record('llm_stream_duration_ms', result.streamMs);
		exec.metrics.record('proxy_sse_chunks', result.chunkCount);
		exec.metrics.record('proxy_bytes_transferred', result.bytesTransferred);
		exec.metrics.record('operation_outcome_status', 'success');
		const parsed = parseJsonAnswer(result.text);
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
				response: parsed ?? result.text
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
