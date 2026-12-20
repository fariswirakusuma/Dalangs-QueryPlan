// Bounded JSON/remote fetch for peer, MCP OAuth, and demo fallback requests.
// A slow or huge third-party response must not hold the tab open or allocate
// without limit: every call gets an AbortController timeout and a 1 MB cap.

export const REMOTE_TIMEOUT_MS = 12_000;
export const MAX_REMOTE_BYTES = 1_000_000;

export class RemoteTimeoutError extends Error {
	constructor(timeoutMs: number) {
		super(`remote request timed out after ${timeoutMs} ms`);
		this.name = 'RemoteTimeoutError';
	}
}

export async function fetchLimited(
	input: string,
	init: RequestInit,
	fetchImpl: typeof fetch = fetch,
	timeoutMs = REMOTE_TIMEOUT_MS
): Promise<{ response: Response; text: string }> {
	const controller = new AbortController();
	let timedOut = false;
	const timer = setTimeout(() => {
		timedOut = true;
		controller.abort();
	}, timeoutMs);
	try {
		const response = await fetchImpl(input, { ...init, signal: controller.signal });
		const text = await readLimitedText(response);
		return { response, text };
	} catch (error) {
		if (timedOut) throw new RemoteTimeoutError(timeoutMs);
		throw error;
	} finally {
		clearTimeout(timer);
	}
}

async function readLimitedText(response: Response): Promise<string> {
	if (!response.body) return '';
	const reader = response.body.getReader();
	const chunks: Uint8Array[] = [];
	let total = 0;
	try {
		for (;;) {
			const { done, value } = await reader.read();
			if (done) break;
			if (!value || value.byteLength === 0) continue;
			total += value.byteLength;
			if (total > MAX_REMOTE_BYTES) {
				await reader.cancel().catch(() => undefined);
				throw new Error(`remote response exceeds ${MAX_REMOTE_BYTES} bytes`);
			}
			chunks.push(value);
		}
	} finally {
		reader.releaseLock();
	}
	const out = new Uint8Array(total);
	let offset = 0;
	for (const chunk of chunks) {
		out.set(chunk, offset);
		offset += chunk.byteLength;
	}
	return new TextDecoder().decode(out);
}
