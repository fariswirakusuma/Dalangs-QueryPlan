/// <reference no-default-lib="true" />
/// <reference lib="esnext" />
/// <reference lib="webworker" />
import { self } from '$app/service-worker';
import { version } from '$app/env';
import { assets, immutable, prerendered } from '$app/manifest';

// Offline shell for the deterministic path: the workbench, its assets and the
// Wasm binaries boot without a network. /api/chat and /healthz are never
// intercepted, so an offline app still fails closed instead of pretending the
// router is up.

const staticAssets = [...immutable, ...prerendered, ...assets].map(({ path }) =>
	path.startsWith('/') ? path : `/${path}`
);

const precache = [...new Set(['/', '/200.html', ...staticAssets])];

// The cache name is the build's content hash: `immutable` holds Vite's hashed
// filenames and `assets` every static file, so any new build yields a new cache
// and no one has to bump a version by hand. `version` covers a build that
// changed nothing hashed.
const CACHE = `dalangs-shell-${hash([...precache].sort().join('|') + version)}`;

const TIMEOUT_MS = 3500;

function hash(value: string): string {
	let h = 0x811c9dc5;
	for (let i = 0; i < value.length; i += 1) {
		h ^= value.charCodeAt(i);
		h = Math.imul(h, 0x01000193);
	}
	return (h >>> 0).toString(16);
}

/**
 * Cache keys are plain URLs, never the page's Request: Firefox marks the
 * event request disturbed after fetch(), so cache.put(event.request) rejects
 * and kills the Worker mid-response. The Wasm build id travels as ?v=<hash>,
 * so one entry per artifact needs the search stripped.
 */
function cacheKey(request: Request): string {
	const url = new URL(request.url);
	if (url.pathname === '/dalangs_cost.wasm') url.search = '';
	return url.href;
}

async function fetchWithin(request: Request): Promise<Response> {
	const controller = new AbortController();
	const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);
	try {
		return await fetch(request, { signal: controller.signal });
	} finally {
		clearTimeout(timer);
	}
}

/** A full cache must never fail a response that already arrived. */
function store(event: FetchEvent, key: string, response: Response): void {
	event.waitUntil(caches.open(CACHE).then((cache) => cache.put(key, response)).catch(() => undefined));
}

async function cacheFirst(request: Request, event: FetchEvent): Promise<Response> {
	const key = cacheKey(request);
	try {
		const cache = await caches.open(CACHE);
		const hit = await cache.match(key);
		if (hit) return hit;
	} catch {
		// A cache failure must fall through to the network, not reject.
	}
	try {
		const response = await fetch(request);
		if (response.ok) store(event, key, response.clone());
		return response;
	} catch {
		return Response.error();
	}
}

async function networkFirst(request: Request, event: FetchEvent): Promise<Response> {
	const key = cacheKey(request);
	try {
		const response = await fetchWithin(request);
		if (response.ok) store(event, key, response.clone());
		return response;
	} catch {
		try {
			const cache = await caches.open(CACHE);
			const hit = await cache.match(key);
			if (hit) return hit;
		} catch {
			// No usable cache entry: fall through to Response.error().
		}
		return Response.error();
	}
}

/** A document request: the precached shell is the offline answer. */
async function navigation(request: Request): Promise<Response> {
	try {
		return await fetchWithin(request);
	} catch {
		try {
			const cache = await caches.open(CACHE);
			return (await cache.match('/')) ?? (await cache.match('/200.html')) ?? Response.error();
		} catch {
			return Response.error();
		}
	}
}

self.addEventListener('install', (event) => {
	event.waitUntil(
		(async () => {
			let cache: Cache | undefined;
			try {
				cache = await caches.open(CACHE);
			} catch {
				// A broken cache must not abort the install.
			}
			// Without the static assets a clean offline reload logs errors for /favicon.svg and the Wasm artifact.
			// One missing file must not abort the whole install.
			if (cache) await Promise.all(precache.map((url) => cache.add(url).catch(() => undefined)));
			await self.skipWaiting();
		})()
	);
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		(async () => {
			const names = await caches.keys();
			await Promise.all(
				names.filter((name) => name.startsWith('dalangs-shell-') && name !== CACHE).map((name) => caches.delete(name))
			);
			await self.clients.claim();
		})()
	);
});

self.addEventListener('fetch', (event) => {
	const { request } = event;
	if (request.method !== 'GET') return;
	const url = new URL(request.url);
	// SSE must stream, and a cached healthz would claim the router is up.
	if (url.origin !== self.location.origin) return;
	if (url.pathname.startsWith('/api/') || url.pathname === '/healthz') return;

	if (request.mode === 'navigate') event.respondWith(navigation(request));
	else if (url.pathname.startsWith('/_app/immutable/') || url.pathname.startsWith('/fonts/'))
		// Content-hashed assets and fonts never change under the same URL.
		event.respondWith(cacheFirst(request, event));
	else
		// Unhashed artifacts (contracts, wasm, presets): a stale copy is worse
		// than a failed fetch, so the network wins and the cache is the offline net.
		event.respondWith(networkFirst(request, event));
});
