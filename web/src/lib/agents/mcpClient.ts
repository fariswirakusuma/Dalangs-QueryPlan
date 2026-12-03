// A small MCP client for browser-hosted, multi-server tool discovery and calls.
//
// The transport is JSON-RPC over HTTPS POST (Streamable HTTP). Every request is
// credential-less, origin-validated by validateMcpUrl, bounded in time and size,
// and a call that was dispatched and then timed out is reported as
// unknown_outcome without a retry. A server may be stateless or return an
// Mcp-Session-Id; both shapes are supported.

import type { JsonSchema } from '#lib/types/agent';
import { frameData, splitSSE } from './inference';
import { validateMcpUrl } from './peerUrl';

export const MCP_PROTOCOL_VERSION = '2025-06-18';
const REQUEST_TIMEOUT_MS = 15_000;
const MAX_RESPONSE_BYTES = 1_000_000;
const MAX_TOOL_PAGES = 5;
const MAX_TOOLS_PER_SERVER = 64;
const MAX_TEXT_CHARS = 20_000;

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
}

export class McpError extends Error {
	constructor(
		message: string,
		readonly status = 0,
		readonly outcome: 'failed' | 'unknown_outcome' = 'failed'
	) {
		super(message);
		this.name = 'McpError';
	}
}

interface RpcReply {
	result?: unknown;
	sessionId?: string;
}

interface RpcMessage {
	id?: unknown;
	result?: unknown;
	error?: { code?: unknown; message?: unknown } | unknown;
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export class McpClient {
	#seq = 0;

	/** initialize + tools/list. Consent is obtained by the caller first. */
	async discover(rawUrl: string): Promise<McpServer> {
		const url = validateMcpUrl(rawUrl);
		const init = await this.#rpc(url, 'initialize', {
			protocolVersion: MCP_PROTOCOL_VERSION,
			capabilities: {},
			clientInfo: { name: 'dalangs-queryplan', version: '1.0.0' }
		});
		const result = isRecord(init.result) ? init.result : {};
		const serverInfo = isRecord(result.serverInfo) ? result.serverInfo : {};
		const sessionId = init.sessionId;
		// A notification has no JSON-RPC response; a server may answer 202/204.
		await this.#notify(url, sessionId, 'notifications/initialized').catch(() => undefined);
		const tools = await this.#listTools(url, sessionId);
		return {
			url,
			name: typeof serverInfo.name === 'string' ? serverInfo.name : undefined,
			protocolVersion:
				typeof result.protocolVersion === 'string' ? result.protocolVersion : MCP_PROTOCOL_VERSION,
			sessionId,
			tools
		};
	}

	/** One tools/call. Never retries: a timeout may hide a side effect. */
	async call(server: McpServer, tool: string, args: unknown): Promise<McpCallResult> {
		try {
			const reply = await this.#rpc(server.url, 'tools/call', { name: tool, arguments: args }, server.sessionId);
			const result = isRecord(reply.result) ? reply.result : {};
			return {
				outcome: 'answered',
				text: renderContent(result),
				isError: result.isError === true
			};
		} catch (error) {
			const detail = error instanceof Error ? error.message : String(error);
			if (error instanceof McpError && error.outcome === 'unknown_outcome') {
				return { outcome: 'unknown_outcome', detail };
			}
			return { outcome: 'refused', detail };
		}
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
		const timer = setTimeout(() => controller.abort('mcp timeout'), REQUEST_TIMEOUT_MS);
		const id = withId ? ++this.#seq : undefined;
		try {
			const headers: Record<string, string> = {
				'Content-Type': 'application/json',
				Accept: 'application/json, text/event-stream'
			};
			if (sessionId) headers['Mcp-Session-Id'] = sessionId;
			// 2025-06-18 clients send the negotiated version after initialize.
			if (method !== 'initialize') headers['MCP-Protocol-Version'] = MCP_PROTOCOL_VERSION;
			const response = await fetch(url, {
				method: 'POST',
				headers,
				credentials: 'omit',
				body: JSON.stringify({
					jsonrpc: '2.0',
					...(id !== undefined ? { id } : {}),
					method,
					...(params !== undefined ? { params } : {})
				}),
				signal: controller.signal
			});
			const nextSession = response.headers.get('mcp-session-id') ?? sessionId;
			if (!response.ok) {
				throw new McpError(`MCP ${method} answered HTTP ${response.status}`, response.status);
			}
			if (!withId || id === undefined) return { sessionId: nextSession };
			const text = await response.text();
			if (text.length > MAX_RESPONSE_BYTES) {
				throw new McpError(`MCP ${method} response exceeded the size cap`);
			}
			const message = parseResponse(text, response.headers.get('content-type') ?? '', id);
			if (!message) throw new McpError(`MCP ${method} returned no JSON-RPC response`);
			if (message.error !== undefined) {
				const detail = isRecord(message.error) ? message.error.message : message.error;
				throw new McpError(`MCP ${method} rejected the request: ${String(detail ?? 'unknown error')}`);
			}
			return { result: message.result, sessionId: nextSession };
		} catch (error) {
			if (controller.signal.aborted) {
				throw new McpError(`MCP ${method} timed out; outcome unknown`, 0, 'unknown_outcome');
			}
			if (error instanceof McpError) throw error;
			throw new McpError(`MCP ${method} unreachable (${error instanceof Error ? error.message : String(error)})`);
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
				messages.push(JSON.parse(data));
			} catch {
				// A notification may carry non-JSON data; ignore it.
			}
		}
	} else if (text.trim() !== '') {
		try {
			const parsed = JSON.parse(text);
			if (Array.isArray(parsed)) messages.push(...parsed);
			else messages.push(parsed);
		} catch {
			return null;
		}
	}
	return (messages.find((message) => isRecord(message) && message.id === id) as RpcMessage | undefined) ?? null;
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
