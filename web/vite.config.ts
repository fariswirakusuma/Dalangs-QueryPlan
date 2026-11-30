import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
	plugins: [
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
					'connect-src': ['self', 'https:'],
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
	server: { proxy: { '/api': 'http://localhost:8080' } },
	// The wasm bridge lives in a module worker so the Go shim can be loaded with
	// a dynamic import instead of importScripts.
	worker: { format: 'es' },
	test: { include: ['src/**/*.test.ts'], environment: 'node' }
});
