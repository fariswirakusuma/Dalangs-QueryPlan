// Metadata-only MCP client: JSON-RPC 2.0 over HTTP POST, read tools only.
//
// The bridge exists to fill the ephemeral Wasm catalog and read EXPLAIN
// metadata, so the callable surface is a closed allowlist. A tool name outside
// it is rejected before the request leaves the browser. Authorization is read
// from a destination-scoped store by the exact endpoint URL and is only ever
// placed in that request's header: it is never added to a payload, an error
// string, telemetry, or a log.
//
// A request that was dispatched and then timed out is `unknown_outcome` and is
// never retried, because a retry may repeat a side effect.

import type { JsonSchema } from '#lib/types/agent';
import { frameData, splitSSE } from '#lib/agents/inference';
import { sha256Hex } from '#lib/agents/proxyPayload';
import { parseUntrustedJson } from '#lib/agents/json-safety';
import { validateMcpUrl } from '#lib/agents/peerUrl';
import { parseIntrospectPayload, parseExplainPayload } from './catalog';
import type { BatchDatabase } from '#lib/types/plan';

export interface McpTool {
	name: string;
	description?: string;
	inputSchema: JsonSchema;
}

export interface McpServer {
	url: string;
	name?: string;
	protocolVersion?: string;
	sessionId?: string;
	tools: McpTool[];
}

export interface McpCallResult {
	outcome: 'answered' | 'unknown_outcome' | 'refused';
	text?: string;
	isError?: boolean;
	detail?: string;
	/** JSON-RPC id of the dispatched request, when one was sent. */
	requestId?: number;
	/** Failure classification and HTTP status when the call was refused. */
	code?: McpErrorCode;
	status?: number;
}

export const MCP_ALLOWED_TOOLS = ['introspect_catalog', 'explain_plan'] as const;
export type McpAllowedTool = (typeof MCP_ALLOWED_TOOLS)[number];

export const MCP_PROTOCOL_VERSION = '2025-06-18';
const DEFAULT_TIMEOUT_MS = 15_000;
const MAX_RESPONSE_BYTES = 1_000_000;
const MAX_TOOL_PAGES = 5;
const MAX_TOOLS_PER_SERVER = 64;
const MAX_TEXT_CHARS = 20_000;

export type McpErrorCode =
	| 'invalid_endpoint'
	| 'tool_not_allowed'
	| 'http'
	| 'auth'
	| 'protocol'
	| 'timeout'
	| 'network'
	| 'too_large'
	| 'hash';

export class McpMetadataError extends Error {
	constructor(
		message: string,
		readonly code: McpErrorCode,
		readonly outcome: 'failed' | 'unknown_outcome' | 'refused' = 'failed',
		readonly status = 0,
		/** The JSON-RPC id that was dispatched, when the request left the browser. */
		readonly requestId?: number
	) {
		super(message);
		this.name = 'McpMetadataError';
	}
}

export interface MetadataClientOptions {
	/** Reads the token for one exact endpoint. A different endpoint gets nothing. */
	tokenFor?: (endpoint: string) => string | undefined;
	/** True only for the default proxy's `/api/mcp`: it needs CloudFront OAC POST signing. */
	requiresPayloadHash?: (endpoint: string) => boolean;
	timeoutMs?: number;
	fetchImpl?: typeof fetch;
}

export interface IntrospectOutcome {
	ok: boolean;
	databases?: BatchDatabase[];
	detail?: string;
	outcome?: McpCallResult['outcome'];
}

export interface ExplainOutcome {
	ok: boolean;
	plan?: Record<string, unknown>;
	detail?: string;
	outcome?: McpCallResult['outcome'];
}

interface RpcReply {
	result?: unknown;
	sessionId?: string;
	/** The JSON-RPC id of the request that produced this reply. */
	id?: number;
}

interface RpcMessage {
	id?: unknown;
	result?: unknown;
	error?: { message?: unknown } | unknown;
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function isAllowedMcpTool(name: string): name is McpAllowedTool {
	return (MCP_ALLOWED_TOOLS as readonly string[]).includes(name);
}

const INTROSPECT_ARG_KEYS = new Set(['database', 'schema']);
// The demo fixture answers with catalog-derived metadata for preset/table;
// sql/dry_run stay allowed for a real third-party server. No row keys.
const EXPLAIN_ARG_KEYS = new Set(['sql', 'dry_run', 'preset', 'table']);

/**
 * Only metadata arguments are forwarded. A model that adds `include_rows` or a
 * sample cap cannot turn the bridge into a row reader, even if the server's own
 * schema would accept it.
 */
export function metadataArgs(tool: string, args: unknown): Record<string, unknown> {
	if (!isRecord(args)) return {};
	const allowed = tool === 'introspect_catalog' ? INTROSPECT_ARG_KEYS : tool === 'explain_plan' ? EXPLAIN_ARG_KEYS : null;
	if (!allowed) return {};
	return Object.fromEntries(Object.entries(args).filter(([key]) => allowed.has(key)));
}

export class MetadataMcpClient {
	#seq = 0;
	#requests = 0;
	#options: MetadataClientOptions;
	#fetch: typeof fetch;

	constructor(options: MetadataClientOptions = {}) {
		this.#options = options;
		this.#fetch = options.fetchImpl ?? ((input, init) => fetch(input, init));
	}

	/** One network request was dispatched (for `mcp_calls_count`). */
	get requests(): number {
		return this.#requests;
	}

	/** initialize + notifications/initialized + tools/list, filtered to the allowlist. */
	async discover(rawUrl: string): Promise<McpServer> {
		let url: string;
		try {
			url = validateMcpUrl(rawUrl);
		} catch (error) {
			throw new McpMetadataError(
				error instanceof Error ? error.message : String(error),
				'invalid_endpoint',
				'refused'
			);
		}
		const init = await this.#rpc(url, 'initialize', {
			protocolVersion: MCP_PROTOCOL_VERSION,
			capabilities: {},
			clientInfo: { name: 'dalangs-queryplan', version: '1.0.0' }
		});
		const result = isRecord(init.result) ? init.result : {};
		const serverInfo = isRecord(result.serverInfo) ? result.serverInfo : {};
		const sessionId = init.sessionId;
		await this.#notify(url, sessionId, 'notifications/initialized').catch(() => undefined);
		const discovered = await this.#listTools(url, sessionId);
		return {
			url,
			name: typeof serverInfo.name === 'string' ? serverInfo.name : undefined,
			protocolVersion:
				typeof result.protocolVersion === 'string' ? result.protocolVersion : MCP_PROTOCOL_VERSION,
			sessionId,
			tools: discovered.filter((tool) => isAllowedMcpTool(tool.name))
		};
	}

	/** One tools/call. Never retries: a timeout may hide a side effect. */
	async call(server: McpServer, tool: string, args: unknown): Promise<McpCallResult> {
		// Reject an undeclared tool before any consent prompt or network contact.
		if (!isAllowedMcpTool(tool)) {
			return {
				outcome: 'refused',
				detail: `MCP tool "${tool}" is outside the metadata allowlist (${MCP_ALLOWED_TOOLS.join(', ')})`
			};
		}
		try {
			const reply = await this.#rpc(server.url, 'tools/call', { name: tool, arguments: metadataArgs(tool, args) }, server.sessionId);
			const result = isRecord(reply.result) ? reply.result : {};
			return {
				outcome: 'answered',
				text: renderContent(result),
				isError: result.isError === true,
				requestId: reply.id
			};
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			const requestId = error instanceof McpMetadataError ? error.requestId : undefined;
			const code = error instanceof McpMetadataError ? error.code : undefined;
			const status = error instanceof McpMetadataError ? error.status : undefined;
			if (error instanceof McpMetadataError && error.outcome === 'unknown_outcome') {
				return { outcome: 'unknown_outcome', detail, requestId, code, status };
			}
			return { outcome: 'refused', detail, requestId, code, status };
		}
	}

	/** Fills the ephemeral catalog. Only metadata fields survive parsing. */
	async introspect(server: McpServer, args: Record<string, unknown> = {}): Promise<IntrospectOutcome> {
		const result = await this.call(server, 'introspect_catalog', args);
		if (result.outcome !== 'answered') {
			return { ok: false, outcome: result.outcome, detail: result.detail ?? result.outcome };
		}
		if (result.isError) return { ok: false, outcome: 'answered', detail: result.text ?? 'tool reported an error' };
		const parsed = parseIntrospectPayload(result.text ?? '');
		if ('error' in parsed) return { ok: false, outcome: 'answered', detail: parsed.error };
		return { ok: true, databases: parsed.databases };
	}

	/** Returns plan metadata only; row data is dropped by parseExplainPayload. */
	async explain(server: McpServer, args: Record<string, unknown>): Promise<ExplainOutcome> {
		const result = await this.call(server, 'explain_plan', args);
		if (result.outcome !== 'answered') {
			return { ok: false, outcome: result.outcome, detail: result.detail ?? result.outcome };
		}
		if (result.isError) return { ok: false, outcome: 'answered', detail: result.text ?? 'tool reported an error' };
		const parsed = parseExplainPayload(result.text ?? '');
		if ('error' in parsed) return { ok: false, outcome: 'answered', detail: parsed.error };
		return { ok: true, plan: parsed.plan };
	}

	async #listTools(url: string, sessionId?: string): Promise<McpTool[]> {
		const tools: McpTool[] = [];
		let cursor: string | undefined;
		for (let page = 0; page < MAX_TOOL_PAGES; page++) {
			const reply = await this.#rpc(url, 'tools/list', cursor ? { cursor } : {}, sessionId);
			const result = isRecord(reply.result) ? reply.result : {};
			const list = Array.isArray(result.tools) ? result.tools : [];
			for (const item of list) {
				if (!isRecord(item) || typeof item.name !== 'string' || item.name.trim() === '') continue;
				tools.push({
					name: item.name,
					description: typeof item.description === 'string' ? item.description : undefined,
					inputSchema: isRecord(item.inputSchema) ? (item.inputSchema as JsonSchema) : { type: 'object' }
				});
				if (tools.length >= MAX_TOOLS_PER_SERVER) return tools;
			}
			const next = result.nextCursor;
			if (typeof next !== 'string' || next === '') return tools;
			cursor = next;
		}
		return tools;
	}

	async #notify(url: string, sessionId: string | undefined, method: string): Promise<void> {
		await this.#rpc(url, method, undefined, sessionId, false);
	}

	async #rpc(
		url: string,
		method: string,
		params?: unknown,
		sessionId?: string,
		withId = true
	): Promise<RpcReply> {
		const controller = new AbortController();
		const timeoutMs = this.#options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
		const timer = setTimeout(() => controller.abort('mcp timeout'), timeoutMs);
		const id = withId ? ++this.#seq : undefined;
		try {
			const body = JSON.stringify({
				jsonrpc: '2.0',
				...(id !== undefined ? { id } : {}),
				method,
				...(params !== undefined ? { params } : {})
			});
			const headers: Record<string, string> = {
				'Content-Type': 'application/json',
				Accept: 'application/json, text/event-stream'
			};
			if (sessionId) headers['Mcp-Session-Id'] = sessionId;
			if (method !== 'initialize') headers['MCP-Protocol-Version'] = MCP_PROTOCOL_VERSION;
			// Destination-scoped: the token is read by this exact URL and only
			// ever appears in this header. It is not threaded through params.
			const token = this.#options.tokenFor?.(url);
			if (token) headers.Authorization = `Bearer ${token}`;
			if (this.#options.requiresPayloadHash?.(url)) {
				try {
					headers['x-amz-content-sha256'] = await sha256Hex(body);
				} catch (error) {
					throw new McpMetadataError(
						`MCP ${method} cannot hash request body: ${error instanceof Error ? error.message : String(error)}`,
						'hash',
						'refused',
						0,
						id
					);
				}
			}
			this.#requests++;
			const response = await this.#fetch(url, {
				method: 'POST',
				headers,
				credentials: 'omit',
				body,
				signal: controller.signal
			});
			const nextSession = response.headers.get('mcp-session-id') ?? sessionId;
			if (response.status === 401 || response.status === 403) {
				throw new McpMetadataError(
					`MCP ${method} requires authorization (HTTP ${response.status}); no retry`,
					'auth',
					'refused',
					response.status,
					id
				);
			}
			if (!response.ok) {
				throw new McpMetadataError(`MCP ${method} answered HTTP ${response.status}`, 'http', 'failed', response.status, id);
			}
			if (!withId || id === undefined) return { sessionId: nextSession };
			const text = await response.text();
			if (text.length > MAX_RESPONSE_BYTES) {
				throw new McpMetadataError(`MCP ${method} response exceeded the size cap`, 'too_large', 'failed', 0, id);
			}
			const message = parseResponse(text, response.headers.get('content-type') ?? '', id);
			if (!message) throw new McpMetadataError(`MCP ${method} returned no JSON-RPC response`, 'protocol', 'failed', 0, id);
			if (message.error !== undefined) {
				const detail = isRecord(message.error) ? message.error.message : message.error;
				throw new McpMetadataError(
					`MCP ${method} rejected the request: ${String(detail ?? 'unknown error')}`,
					'protocol',
					'failed',
					0,
					id
				);
			}
			return { result: message.result, sessionId: nextSession, id };
		} catch (error) {
			if (controller.signal.aborted) {
				throw new McpMetadataError(`MCP ${method} timed out; outcome unknown`, 'timeout', 'unknown_outcome', 0, id);
			}
			if (error instanceof McpMetadataError) throw error;
			throw new McpMetadataError(
				`MCP ${method} unreachable (${error instanceof Error ? error.message : String(error)})`,
				'network',
				'failed',
				0,
				id
			);
		} finally {
			clearTimeout(timer);
		}
	}
}

function parseResponse(text: string, contentType: string, id: number): RpcMessage | null {
	const messages: unknown[] = [];
	if (contentType.includes('text/event-stream')) {
		for (const frame of splitSSE(text).frames) {
			const data = frameData(frame);
			if (!data) continue;
			try {
				messages.push(parseUntrustedJson(data));
			} catch {
				// A notification may carry non-JSON data; ignore it.
			}
		}
	} else if (text.trim() !== '') {
		try {
			const parsed = parseUntrustedJson(text);
			if (Array.isArray(parsed)) messages.push(...parsed);
			else messages.push(parsed);
		} catch {
			return null;
		}
	}
	return (
		(messages.find((message) => isRecord(message) && message.id === id) as RpcMessage | undefined) ?? null
	);
}

function renderContent(result: Record<string, unknown>): string {
	const parts: string[] = [];
	const content = Array.isArray(result.content) ? result.content : [];
	for (const item of content) {
		if (!isRecord(item)) continue;
		if (typeof item.text === 'string') parts.push(item.text);
		else if (isRecord(item.resource) && typeof item.resource.text === 'string') parts.push(item.resource.text);
		else parts.push(JSON.stringify(item));
	}
	if (parts.length === 0 && result.structuredContent !== undefined) {
		parts.push(JSON.stringify(result.structuredContent));
	}
	const text = parts.join('\n').trim();
	return text.length > MAX_TEXT_CHARS ? `${text.slice(0, MAX_TEXT_CHARS)}\n… truncated` : text;
}
