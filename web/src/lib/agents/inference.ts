// Minimal OpenAI-compatible streaming client.
//
// Two modes share one code path:
//   router -> the stateless Go proxy at /api/chat, which holds the server key;
//   byok   -> the visitor's own endpoint, with the visitor's key kept in memory.
// The key is only ever placed in an Authorization header for the byok mode; it
// never enters a message, a log line, or telemetry.

import type { JsonSchema } from '#lib/types/agent';
import { stripReasoning } from './outputNormalizer';
import { parseJsonLoose } from './jsonRepair';
import { sha256Hex } from './proxyPayload';

export interface ToolCall {
	id: string;
	type: 'function';
	function: { name: string; arguments: string };
}

export interface ChatMessage {
	role: 'system' | 'user' | 'assistant' | 'tool';
	content: string;
	tool_calls?: ToolCall[];
	tool_call_id?: string;
}

export interface ChatTool {
	type: 'function';
	function: { name: string; description?: string; parameters: JsonSchema };
}

export type InferenceMode = 'router' | 'byok';

/** BYOK defaults: the same provider family the site's default router uses. */
export const DEFAULT_BYOK_ENDPOINT = 'https://openrouter.ai/api/v1/chat/completions';
export const DEFAULT_BYOK_MODEL = 'openai/gpt-4o-mini';

export interface InferenceConfig {
	mode: InferenceMode;
	endpoint: string;
	/** The model to ask for. The router validates it against the free tier. */
	model?: string;
	key?: string;
}

/**
 * One endpoint slot. The three AI tasks are separate agents (orchestrator,
 * detector, projector) and a scenario may route them to different models, so
 * each agent can override the default slot; "inherit" leaves it to the default.
 */
export interface InferenceSlot {
	mode: 'inherit' | InferenceMode;
	endpoint: string;
	model: string;
	key: string;
}

/** Dialog state for the two default modes plus any per-agent overrides. */
export interface InferenceSettings {
	mode: InferenceMode;
	routerEndpoint: string;
	/** Free-tier model id sent to the router; empty means "proxy default". */
	routerModel: string;
	byokEndpoint: string;
	byokModel: string;
	byokKey: string;
	/** Keyed by agent name; a missing entry means "inherit the default slot". */
	agents: Record<string, InferenceSlot>;
}

export interface StreamResult {
	text: string;
	toolCalls: ToolCall[];
	ttftMs: number;
	streamMs: number;
	status: number;
	/** Concrete model the proxy resolved (X-Resolved-Model) or the BYOK id. */
	resolvedModel?: string;
	/** Number of SSE frames received from the proxy. */
	chunkCount: number;
	/** Byte size of the SSE body received from the proxy. */
	bytesTransferred: number;
}

/** Abstract labels: the deployment URL never reaches the DOM. */
export const ROUTER_LABEL = 'Default proxy (/api/chat, origin-locked)';
export const BYOK_LABEL = 'Custom BYOK endpoint';

export function endpointLabel(mode: InferenceMode): string {
	return mode === 'byok' ? BYOK_LABEL : ROUTER_LABEL;
}

/** The origin a browser request reaches, for the contacted-origins audit list. */
export function endpointOrigin(endpoint: string): string {
	try {
		const base = typeof location === 'undefined' ? 'http://localhost' : location.href;
		return new URL(endpoint, base).origin;
	} catch {
		return '(unresolved origin)';
	}
}

/**
 * Joins a configured base with an API path without the double slash the AWS
 * console leaves on a copied Function URL. A markdown link artifact such as
 * `|(https://host/)` is stripped before the trailing slashes are removed.
 */
export function buildApiUrl(base: string, path: string): string {
	const cleanBase = base
		.trim()
		// A copied Markdown link arrives as [url](url); keep the first URL.
		.replace(/^\[([^\]]+)\]\([^)]+\)$/, '$1')
		.replace(/\/+$/, '');
	const cleanPath = path.startsWith('/') ? path : `/${path}`;
	return `${cleanBase}${cleanPath}`;
}

export class InferenceError extends Error {
	constructor(
		message: string,
		readonly status: number
	) {
		super(message);
		this.name = 'InferenceError';
	}
}

/**
 * Fail-closed transport guard for inference endpoints:
 * - Same-origin relative paths (e.g. `/api/chat`) are allowed;
 * - Absolute URLs must use `https:`, except `http://localhost` / `http://127.0.0.1` / `http://[::1]` for local dev;
 * - Embedded URL credentials (`user:pass@host`) are always rejected.
 */
export function validateInferenceEndpoint(endpoint: string): void {
	const trimmed = endpoint.trim();
	if (trimmed === '') throw new InferenceError('inference endpoint must not be empty', 0);
	if (/[<>\s]/.test(trimmed)) {
		throw new InferenceError(
			'invalid inference endpoint: spaces, angle brackets, or template placeholders are not allowed',
			0
		);
	}
	if (trimmed.startsWith('/')) {
		if (trimmed.startsWith('//')) throw new InferenceError('protocol-relative inference endpoints are not allowed', 0);
		return;
	}
	let parsed: URL;
	try {
		parsed = new URL(trimmed);
	} catch {
		throw new InferenceError('invalid inference endpoint URL', 0);
	}
	if (parsed.username !== '' || parsed.password !== '') {
		throw new InferenceError('inference endpoint URL must not embed credentials', 0);
	}
	if (parsed.protocol === 'https:') return;
	const host = parsed.hostname.toLowerCase();
	const local = host === 'localhost' || host === '127.0.0.1' || host === '[::1]' || host === '::1';
	if (parsed.protocol === 'http:' && local) return;
	throw new InferenceError('inference endpoint must use HTTPS (http is only allowed for localhost)', 0);
}

/** Splits a decoded SSE buffer into complete frames, returning the remainder. */
export function splitSSE(buffer: string): { frames: string[]; rest: string } {
	const normalised = buffer.replace(/\r\n/g, '\n');
	const frames: string[] = [];
	let rest = normalised;
	let index = rest.indexOf('\n\n');
	while (index >= 0) {
		frames.push(rest.slice(0, index));
		rest = rest.slice(index + 2);
		index = rest.indexOf('\n\n');
	}
	return { frames, rest };
}

/** Concatenates the data lines of one SSE frame, or null when it has none. */
export function frameData(frame: string): string | null {
	const lines = frame.split('\n').filter((line) => line.startsWith('data:'));
	if (lines.length === 0) return null;
	return lines.map((line) => line.slice(5).replace(/^ /, '')).join('\n');
}

interface StreamDelta {
	/** OpenAI-compatible providers and OpenRouter put the concrete model here. */
	model?: string;
	choices?: {
		delta?: {
			content?: string | null;
			tool_calls?: { index?: number; id?: string; function?: { name?: string; arguments?: string } }[];
		};
		/** Non-null on the provider's final chunk even when it omits `[DONE]`. */
		finish_reason?: string | null;
	}[];
}

/**
 * Hard ceiling for one model turn even when the provider keeps sending
 * keep-alive bytes. Kept under the Lambda Function URL timeout (120 s) so
 * the browser aborts with a readable reason instead of a truncated stream.
 * The two-phase timer is the fast failure path; this only bounds a stream
 * that never ends.
 */
const MAX_TURN_MS = 115_000;

/**
 * Every default-router turn is capped: a reasoning model left unbounded can
 * stream for the whole turn budget. The proxy clamps this server-side too.
 */
export const ROUTER_MAX_TOKENS = 700;

export async function streamChat(
	config: InferenceConfig,
	messages: ChatMessage[],
	tools: ChatTool[],
	options: {
		signal?: AbortSignal;
		onDelta?: (text: string) => void;
		/** Time allowed for headers plus the first byte (free tiers are slow to start). */
		ttftTimeoutMs?: number;
		/** Time allowed between bytes once the stream has started. */
		idleTimeoutMs?: number;
		/** Router only: a caller's own cap wins over the default. */
		maxTokens?: number;
	} = {}
): Promise<StreamResult> {
	const ttftMs = options.ttftTimeoutMs ?? 0;
	const idleMs = options.idleTimeoutMs ?? 0;
	if (ttftMs <= 0 && idleMs <= 0) return streamChatOnce(config, messages, tools, options);

	const controller = new AbortController();
	const relay = () => controller.abort(options.signal?.reason);
	if (options.signal?.aborted) relay();
	else options.signal?.addEventListener('abort', relay, { once: true });

	// Two phases: a free model may take 30s to emit its first chunk, but once
	// bytes flow a 10s silence means the connection is dead, not thinking.
	let failure = '';
	let firstChunk = false;
	let timer: ReturnType<typeof setTimeout> | undefined;
	let rejectFailure: ((error: InferenceError) => void) | undefined;
	// Race the timer as well as aborting the request: a mocked body that ignores
	// the signal must still fail the same way a real connection does.
	const deadline = new Promise<never>((_, reject) => {
		rejectFailure = reject;
	});
	const arm = () => {
		clearTimeout(timer);
		const ms = firstChunk ? idleMs : ttftMs;
		if (ms <= 0) return;
		timer = setTimeout(() => {
			failure = firstChunk ? `Stream stalled for ${ms} ms` : `TTFT timeout after ${ms} ms`;
			controller.abort();
			rejectFailure?.(new InferenceError(failure, 0));
		}, ms);
	};
	const hardTimer = setTimeout(() => {
		failure = `${endpointLabel(config.mode)} exceeded the ${MAX_TURN_MS} ms turn limit`;
		controller.abort();
		rejectFailure?.(new InferenceError(failure, 0));
	}, MAX_TURN_MS);
	arm();

	try {
		return await Promise.race([
			streamChatOnce(config, messages, tools, {
				...options,
				signal: controller.signal,
				onActivity: () => {
					firstChunk = true;
					arm();
				}
			}),
			deadline
		]);
	} catch (error) {
		// A caller abort is a cancellation, not a provider failure.
		if (options.signal?.aborted) throw error;
		if (failure !== '') throw new InferenceError(failure, 0);
		if (error instanceof InferenceError) throw error;
		// A cut stream (Lambda timeout, provider reset, DNS failure) is a
		// transport failure too: classify it so the agent loop opens the
		// breaker instead of spending another deadline per agent.
		throw new InferenceError(error instanceof Error ? error.message : String(error), 0);
	} finally {
		clearTimeout(timer);
		clearTimeout(hardTimer);
		options.signal?.removeEventListener('abort', relay);
	}
}

async function streamChatOnce(
	config: InferenceConfig,
	messages: ChatMessage[],
	tools: ChatTool[],
	options: {
		signal?: AbortSignal;
		onDelta?: (text: string) => void;
		onActivity?: () => void;
		maxTokens?: number;
	} = {}
): Promise<StreamResult> {
	validateInferenceEndpoint(config.endpoint);
	const headers: Record<string, string> = { 'Content-Type': 'application/json' };
	if (config.mode === 'byok') {
		if (!config.key) throw new InferenceError('BYOK mode needs a key in memory', 0);
		headers.Authorization = `Bearer ${config.key}`;
	}

	// The router owns the credential, so the payload stays inside the published
	// contract (contracts/openapi.yaml): model, messages, tools and a max_tokens
	// cap. BYOK talks to the provider directly, so there the visitor's model and
	// stream flag are required and its shape is unchanged.
	const payload =
		config.mode === 'byok'
			? { model: config.model, stream: true, messages, ...(tools.length > 0 ? { tools } : {}) }
			: {
					...(config.model ? { model: config.model } : {}),
					messages,
					...(tools.length > 0 ? { tools } : {}),
					max_tokens: options.maxTokens ?? ROUTER_MAX_TOKENS
				};

	const body = JSON.stringify(payload);
	if (config.mode === 'router') {
		// CloudFront OAC rejects an unsigned POST to the Function URL, so the
		// default proxy path signs the exact body bytes it sends.
		try {
			headers['x-amz-content-sha256'] = await sha256Hex(body);
		} catch (error) {
			throw new InferenceError(
				`cannot hash router request body: ${error instanceof Error ? error.message : String(error)}`,
				0
			);
		}
	}

	const started = performance.now();
	const response = await fetch(config.endpoint, {
		method: 'POST',
		headers,
		// The proxy is stateless and needs no cookie, but a cookie left on
		// localhost by another dev app is sent on every same-origin request and
		// the proxy's strict header guard rejects it. Omit ambient credentials.
		credentials: 'omit',
		signal: options.signal,
		body
	});

	if (!response.ok) {
		// The proxy forwards upstream statuses, so surface the provider's own words.
		const detail = await response.text().catch(() => '');
		throw new InferenceError(detail.trim() || `inference failed with ${response.status}`, response.status);
	}
	if (!response.body) throw new InferenceError('inference returned no body', response.status);

	const reader = response.body.getReader();
	const decoder = new TextDecoder();
	let buffer = '';
	let text = '';
	let ttftMs = -1;
	let chunkCount = 0;
	let bytesTransferred = 0;
	// A stream is complete only when it says so: `[DONE]` or a final choice with
	// a non-null finish_reason. Without this a cut upstream stream looks like a
	// finished answer, so the run reports success on partial output.
	let sawTerminal = false;
	let resolvedModel: string | undefined =
		response.headers.get('X-Resolved-Model') ?? config.model ?? undefined;
	const calls = new Map<number, { id: string; name: string; arguments: string }>();

	const handle = (payload: string) => {
		if (payload === '[DONE]') {
			sawTerminal = true;
			return;
		}
		let frame: StreamDelta;
		try {
			frame = JSON.parse(payload) as StreamDelta;
		} catch {
			return; // keep-alive or provider-specific noise
		}
		const choice = frame.choices?.[0];
		if (choice?.finish_reason !== undefined && choice.finish_reason !== null) sawTerminal = true;
		const delta = choice?.delta;
		// The chunk names the concrete model, which is the only way to see what
		// `openrouter/free` actually routed to.
		if (typeof frame.model === 'string' && frame.model.trim() !== '') resolvedModel = frame.model;
		if (!delta) return;

		if (delta.content) {
			if (ttftMs < 0) ttftMs = performance.now() - started;
			text += delta.content;
			options.onDelta?.(delta.content);
		}
		for (const part of delta.tool_calls ?? []) {
			if (ttftMs < 0) ttftMs = performance.now() - started;
			const index = part.index ?? 0;
			const current = calls.get(index) ?? { id: '', name: '', arguments: '' };
			if (part.id) current.id = part.id;
			if (part.function?.name) current.name += part.function.name;
			if (part.function?.arguments) current.arguments += part.function.arguments;
			calls.set(index, current);
		}
	};

	for (;;) {
		const { value, done } = await reader.read();
		if (done) break;
		options.onActivity?.();
		bytesTransferred += value.byteLength;
		buffer += decoder.decode(value, { stream: true });
		const { frames, rest } = splitSSE(buffer);
		buffer = rest;
		for (const frame of frames) {
			const data = frameData(frame);
			if (data !== null) {
				chunkCount++;
				handle(data);
			}
		}
	}
	buffer += decoder.decode();
	if (buffer.trim() !== '') {
		const data = frameData(buffer);
		if (data !== null) handle(data);
	}
	// A zero-chunk 200 is handled by the caller's explicit "no SSE chunks" error;
	// a stream that delivered data but never terminated is a truncated answer.
	if (!sawTerminal && chunkCount > 0) {
		throw new InferenceError('stream ended before [DONE]', response.status);
	}

	const streamMs = performance.now() - started;
	const toolCalls: ToolCall[] = [...calls.entries()]
		.sort(([a], [b]) => a - b)
		.filter(([, call]) => call.name !== '')
		.map(([index, call]) => ({
			id: call.id || `call_${index}`,
			type: 'function' as const,
			function: { name: call.name, arguments: call.arguments || '{}' }
		}));

	return {
		text,
		toolCalls,
		ttftMs: ttftMs < 0 ? streamMs : ttftMs,
		streamMs,
		status: response.status,
		resolvedModel,
		chunkCount,
		bytesTransferred
	};
}

/** Extracts the first JSON object or array from a model answer. */
export function parseJsonAnswer(text: string): unknown | null {
	try {
		// Some models answer with a reasoning block before the JSON.
		return parseJsonLoose(stripReasoning(text));
	} catch {
		return null;
	}
}
