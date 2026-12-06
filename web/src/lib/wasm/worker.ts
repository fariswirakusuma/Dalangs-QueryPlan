/// <reference lib="webworker" />
// Module worker that owns the Go Wasm instance. Nothing here touches the DOM, so
// the main thread never blocks on compilation, instantiation, or a plan cost.
//
// Requests arrive already validated by the runtime; the worker only forwards
// them to the module and returns the module's own envelope, including the
// wasm_worker metrics the contract requires.

type WorkerRequest = { id: string; method: string; params?: unknown };

const scope = self as unknown as DedicatedWorkerGlobalScope;

let booted: Promise<void> | null = null;
let coldBootMs = 0;

function boot(): Promise<void> {
	booted ??= (async () => {
		const started = performance.now();
		const v = typeof __WASM_BUILD_ID__ === 'string' && __WASM_BUILD_ID__ ? `?v=${encodeURIComponent(__WASM_BUILD_ID__)}` : '';
		// wasm_exec.js is a classic script that only assigns to globalThis, so a
		// dynamic import executes it safely inside a module worker.
		//
		// The specifier is built at runtime on purpose: web/static is copied as-is,
		// and Vite's dev import-analysis rejects a literal import of a public file
		// ("cannot import non-asset file /wasm_exec.js which is inside /public").
		// A runtime URL keeps it out of static analysis in dev and in the build.
		const execURL = `${self.location.origin}/wasm_exec.js${v}`;
		// Both halves of the boot are fetched at once: the TinyGo runtime shim must not
		// delay the multi-megabyte module behind it.
		const ctl = new AbortController();
		const fetchTimer = setTimeout(() => ctl.abort(), 15_000);
		const bytes = fetch(`/dalangs_cost.wasm${v}`, { signal: ctl.signal })
			.then((response) => {
				if (!response.ok) throw new Error(`dalangs_cost.wasm: HTTP ${response.status}`);
				return response.arrayBuffer();
			})
			.finally(() => clearTimeout(fetchTimer));
		await import(/* @vite-ignore */ execURL);

		const go = new Go();
		const { instance } = await WebAssembly.instantiate(await bytes, go.importObject);
		// go.run never resolves: the Go main blocks on select{} to serve calls.
		void go.run(instance);

		const deadline = Date.now() + 10_000;
		while (typeof globalThis.dalangsCall !== 'function') {
			if (Date.now() > deadline) throw new Error('dalangsCall never appeared');
			await new Promise((resolve) => setTimeout(resolve, 10));
		}
		coldBootMs = performance.now() - started;
	})();
	return booted;
}

// Boot eagerly and announce it: the bridge then measures a call's round trip
// without the one-off cost of fetching and instantiating the module.
void boot().then(
	() => scope.postMessage({ ready: true }),
	(error: unknown) =>
		scope.postMessage({ ready: false, error: error instanceof Error ? error.message : String(error) })
);

scope.addEventListener('message', async (event: MessageEvent<WorkerRequest>) => {
	const { id, method, params } = event.data ?? ({} as WorkerRequest);
	if (typeof id !== 'string' || typeof method !== 'string') {
		scope.postMessage({ id: String(id ?? ''), error: 'malformed worker request' });
		return;
	}
	try {
		await boot();
		const envelope = JSON.parse(globalThis.dalangsCall(JSON.stringify({ id, method, params: params ?? {} })));
		// Go cannot measure the browser-side instantiation, so the worker injects
		// its own measurement into the meta before posting.
		if (envelope && typeof envelope === 'object') {
			if (!envelope.id) envelope.id = id;
			if (envelope.meta) envelope.meta.wasm_cold_boot_ms = coldBootMs;
		}
		scope.postMessage(envelope && typeof envelope === 'object' ? envelope : { id, error: 'malformed wasm response' });
	} catch (error) {
		scope.postMessage({ id, error: error instanceof Error ? error.message : String(error) });
	}
});
