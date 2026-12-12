// Main-thread half of the Wasm bridge.
//
// Concurrency contract (AGENTS.md section 8): every request carries a monotonic
// id, and a response older than the latest id is dropped. A new call supersedes
// the previous one instead of leaving two answers racing into the UI.

import type { WasmEnvelope, WasmMeta } from '#lib/types/plan';

export type { WasmMeta };

export interface WasmCall<T = unknown> {
	result: T;
	meta: WasmMeta;
	roundTripMs: number;
	/** Round trip minus the module's own execution time: postMessage + JSON. */
	bridgeOverheadMs: number;
	/** Byte size of the JSON-RPC request posted to the worker. */
	ipcBytesIn: number;
	/** Byte size of the JSON-RPC response received from the worker. */
	ipcBytesOut: number;
}

export class SupersededError extends Error {
	constructor() {
		super('superseded by a newer request');
		this.name = 'SupersededError';
	}
}

interface Pending {
	id: number;
	resolve: (value: WasmCall) => void;
	reject: (reason: unknown) => void;
	startedAt: number;
	ipcBytesIn: number;
	timer?: ReturnType<typeof setTimeout>;
}

const DEFAULT_TIMEOUT_MS = 10_000;

/**
 * TinyGo's linear memory never shrinks back to the browser after a jumbo batch.
 * Recycle the worker once it crosses this high-water mark; the next call boots a
 * fresh worker lazily. 256 pages = 16 MiB, well above the normal 12-page start.
 */
export const WASM_RECYCLE_PAGES = 256;

/**
 * Pre-call ceiling: a batch recycles the worker first once linear memory has
 * climbed halfway to the post-call high-water mark.
 */
export const WASM_RECYCLE_BEFORE_PAGES = WASM_RECYCLE_PAGES / 2;

export function shouldRecycleWorker(pages: number | undefined): boolean {
	return typeof pages === 'number' && Number.isFinite(pages) && pages > WASM_RECYCLE_PAGES;
}

export function shouldRecycleBefore(pages: number | undefined): boolean {
	return typeof pages === 'number' && Number.isFinite(pages) && pages >= WASM_RECYCLE_BEFORE_PAGES;
}

/** One request in flight, by contract. */
export class WasmBridge {
	#worker!: Worker;
	#seq = 0;
	#latest = -1;
	#pending: Pending | null = null;
	#closed = false;
	#ready!: Promise<void>;
	#resolveReady!: () => void;
	#rejectReady!: (reason: unknown) => void;
	/** Last wasm_linear_memory_pages the module reported, for the pre-call gate. */
	#lastPages?: number;

	constructor() {
		this.#spawn();
	}

	#spawn() {
		this.#ready = new Promise<void>((resolve, reject) => {
			this.#resolveReady = resolve;
			this.#rejectReady = reject;
		});
		this.#worker = new Worker(new URL('./worker.ts', import.meta.url), { type: 'module' });
		this.#worker.addEventListener('message', (event: MessageEvent<WasmEnvelope & { ready?: boolean }>) => {
			if (typeof event.data?.ready === 'boolean') {
				if (event.data.ready) this.#resolveReady();
				else this.#rejectReady(new Error(event.data.error ?? 'wasm worker failed to boot'));
				return;
			}
			this.#receive(event.data);
		});
		this.#worker.addEventListener('error', (event) => {
			this.#fail(new Error(event.message || 'wasm worker crashed'));
			this.#rejectReady(new Error(event.message || 'wasm worker crashed'));
		});
	}

	/** Resolves once the module is instantiated and dalangsCall exists. */
	ready(): Promise<void> {
		return this.#ready;
	}

	get closed(): boolean {
		return this.#closed;
	}

	/** Last measured linear-memory page count; undefined before the first reply. */
	get lastMemoryPages(): number | undefined {
		return this.#lastPages;
	}

	call<T>(method: string, params: unknown, signal?: AbortSignal, timeoutMs = DEFAULT_TIMEOUT_MS): Promise<WasmCall<T>> {
		if (this.#closed) return Promise.reject(new Error('wasm bridge is closed'));
		// A batch posted onto an already-high heap grows it further; recycle
		// first so TinyGo starts from a fresh linear memory.
		if (method === 'analyzeBatch' && shouldRecycleBefore(this.#lastPages)) this.#recycle();

		const id = ++this.#seq;
		this.#latest = id;
		this.#fail(new SupersededError());

		const envelope = { id: String(id), method, params };
		const ipcBytesIn = new TextEncoder().encode(JSON.stringify(envelope)).length;

		return new Promise<WasmCall<T>>((resolve, reject) => {
			const timer = timeoutMs > 0
				? setTimeout(() => {
						const fired = this.#settle(id, (pending) =>
							pending.reject(new Error(`wasm ${method} timed out after ${timeoutMs}ms`))
						);
						if (fired) {
							this.#closed = true;
							this.#worker.terminate();
						}
					}, timeoutMs)
				: undefined;

			this.#pending = {
				id,
				startedAt: performance.now(),
				reject: (reason) => {
					clearTimeout(timer);
					reject(reason);
				},
				resolve: (value) => {
					clearTimeout(timer);
					resolve(value as WasmCall<T>);
				},
				ipcBytesIn,
				timer
			};

			if (signal) {
				if (signal.aborted) {
					this.#settle(id, (pending) => pending.reject(abortError()));
					return;
				}
				signal.addEventListener(
					'abort',
					() => this.#settle(id, (pending) => pending.reject(abortError())),
					{ once: true }
				);
			}

			this.#worker.postMessage(envelope);
		});
	}

	terminate() {
		this.#closed = true;
		this.#fail(new Error('wasm bridge was terminated'));
		this.#worker.terminate();
	}

	/** Fresh worker on the same bridge; the next request waits for its ready. */
	#recycle() {
		this.#worker.terminate();
		this.#lastPages = undefined;
		this.#spawn();
	}

	#settle(id: number, action: (pending: Pending) => void): boolean {
		if (!this.#pending || this.#pending.id !== id) return false;
		const pending = this.#pending;
		this.#pending = null;
		clearTimeout(pending.timer);
		action(pending);
		return true;
	}

	#receive(message: WasmEnvelope) {
		const id = Number(message?.id);
		// Drop anything that is not the newest request: a slow older answer must
		// never overwrite a newer one.
		if (!Number.isFinite(id) || id !== this.#latest) return;
		const pending = this.#pending;
		if (!pending || pending.id !== id) return;

		const ipcBytesOut = new TextEncoder().encode(JSON.stringify(message)).length;
		const roundTripMs = performance.now() - pending.startedAt;
		this.#pending = null;
		clearTimeout(pending.timer);

		if (message.error) {
			pending.reject(new Error(message.error));
			return;
		}
		const meta = message.meta;
		if (!meta) {
			pending.reject(new Error('wasm response carried no meta block'));
			return;
		}
		this.#lastPages = meta.wasm_linear_memory_pages;
		pending.resolve({
			result: message.result as never,
			meta,
			roundTripMs,
			bridgeOverheadMs: Math.max(0, roundTripMs - meta.wasm_exec_duration_ms),
			ipcBytesIn: pending.ipcBytesIn,
			ipcBytesOut
		});
	}

	#fail(error: unknown) {
		const pending = this.#pending;
		if (!pending) return;
		this.#pending = null;
		clearTimeout(pending.timer);
		pending.reject(error);
	}
}

function abortError() {
	return new DOMException('request aborted', 'AbortError');
}
