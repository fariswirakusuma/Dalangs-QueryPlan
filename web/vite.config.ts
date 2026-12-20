import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';
import tailwindcss from '@tailwindcss/vite';

// This config runs in Node while the app targets the browser, so the one global
// needed here is declared rather than pulling @types/node into the app program.
declare const process: {
	env: Record<string, string | undefined>;
	getBuiltinModule?: (id: string) => Record<string, (...args: unknown[]) => unknown> | undefined;
};

// Hash the unhashed static Wasm artifacts so worker.ts fetches `/dalangs_cost.wasm?v=<hash>`
// and never gets stuck on a stale browser disk-cache entry when the Go engine is rebuilt.
function wasmBuildId(): string {
	try {
		const fs = process.getBuiltinModule?.('node:fs');
		const crypto = process.getBuiltinModule?.('node:crypto');
		if (!fs || !crypto) return 'dev';
		const hash = crypto.createHash('sha256') as { update: (d: unknown) => void; digest: (enc: string) => string };
		for (const file of ['static/dalangs_cost.wasm', 'static/wasm_exec.js']) {
			if (fs.existsSync(file)) hash.update(fs.readFileSync(file));
		}
		return hash.digest('hex').slice(0, 12);
	} catch {
		return 'dev';
	}
}

// Not 5173/8080: the frontend is 3030, the proxy is 9090.
const webPort = Number(process.env.DALANGS_WEB_PORT ?? 3030);
const proxyURL = process.env.DALANGS_PROXY_URL ?? 'http://localhost:9090';

export default defineConfig({
	define: {
		__WASM_BUILD_ID__: JSON.stringify(wasmBuildId())
	},
	plugins: [
		tailwindcss(),
		sveltekit({
			// A hash-based CSP lets the prerendered shell keep its inline bootstrap
			// script without 'unsafe-inline'. The wasm module needs wasm-unsafe-eval.
			csp: {
				mode: 'hash',
				directives: {
					'default-src': ['self'],
					'script-src': ['self', 'wasm-unsafe-eval'],
					'style-src': ['self', 'unsafe-inline'],
					'img-src': ['self', 'data:'],
					// http://localhost is for the local proxy (and the built image talking
					// to it); a plaintext origin is otherwise refused.
					'connect-src': ['self', 'https:', 'http://localhost:*', 'http://127.0.0.1:*'],
					'worker-src': ['self', 'blob:'],
					'object-src': ['none'],
					'base-uri': ['self'],
					'frame-ancestors': ['none']
				}
			},
			// A static build keeps the origin root exactly as published: the wasm
			// artifact, contracts, and presets sit next to the app, and no server
			// runtime sits between the visitor and the Web Worker.
			adapter: adapter({ pages: 'build', assets: 'build', fallback: '200.html' })
		})
	],
	// In development the stateless Go proxy owns /api; in production /api/chat is
	// configured per origin (the SvelteKit site itself is static).
	// strictPort: a silent move to the next free port would break the proxy's
	// origin allowlist, so fail instead.
	server: { port: webPort, strictPort: true, proxy: { '/api': proxyURL, '/healthz': proxyURL } },
	// The wasm bridge lives in a module worker so the Go shim can be loaded with
	// a dynamic import instead of importScripts.
	worker: { format: 'es' },
	test: { include: ['src/**/*.test.ts', 'api/**/*.test.js'], environment: 'node' }
});
