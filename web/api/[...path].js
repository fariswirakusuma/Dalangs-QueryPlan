// Vercel Function: same-origin inference proxy for /api/chat and /api/mcp.
//
// The browser never holds the Lambda secret. This function validates the
// Origin, applies a best-effort per-IP limit, injects X-Proxy-Secret, and
// streams the Lambda SSE response without buffering. Set PROXY_UPSTREAM to the
// rotated Function URL and PROXY_SECRET (Sensitive) in Vercel, never VITE_*.

const DEFAULT_ORIGINS = [
	'https://dalangs-query-plan.vercel.app',
	'https://dalangs-query-plan-git-main-bawaldev.vercel.app'
];
const MAX_BODY_BYTES = 1024 * 1024;
const WINDOW_MS = 60_000;
const MAX_BUCKETS = 10_000;

/** Parse the build/runtime limit once; a bad value must not silently disable it. */
export function parseRateLimitRpm(raw) {
	if (raw === undefined || raw === null || String(raw).trim() === '') return 30;
	const value = Number(raw);
	if (!Number.isFinite(value) || !Number.isInteger(value) || value < 1) {
		throw new Error(`RATE_LIMIT_RPM must be a positive integer, got ${JSON.stringify(String(raw))}`);
	}
	return value;
}

const RPM = parseRateLimitRpm(process.env.RATE_LIMIT_RPM);

// shortcut: per-instance memory only; Vercel WAF rate limiting is the durable
// per-region limit, and Lambda reserved concurrency bounds total spend.
const buckets = new Map();

function allowedOrigins() {
	return (process.env.ALLOWED_ORIGINS || DEFAULT_ORIGINS.join(','))
		.split(',')
		.map((value) => value.trim())
		.filter(Boolean);
}

function clientIp(req) {
	const forwarded = req.headers['x-forwarded-for'];
	if (typeof forwarded === 'string' && forwarded.trim() !== '') {
		return forwarded.split(',')[0].trim();
	}
	return req.socket?.remoteAddress || 'unknown';
}

function pruneExpired(now) {
	for (const [ip, bucket] of buckets) {
		if (now - bucket.start >= WINDOW_MS) buckets.delete(ip);
	}
}

function rateLimited(ip) {
	const now = Date.now();
	if (buckets.size >= MAX_BUCKETS) {
		pruneExpired(now);
		// Fail closed when the table is full of live buckets instead of clearing
		// every visitor's quota (which would reset an attacker's own bucket).
		if (buckets.size >= MAX_BUCKETS) return true;
	}
	const bucket = buckets.get(ip);
	if (!bucket || now - bucket.start >= WINDOW_MS) {
		buckets.set(ip, { start: now, count: 1 });
		return false;
	}
	bucket.count += 1;
	return bucket.count > RPM;
}

// Vercel's bracket filename does not always expose query.path; the request URL
// is authoritative. Only the three fixed routes are ever accepted.
function apiPath(req) {
	try {
		const match = /^\/(?:api\/)?(chat|mcp|healthz)\/?$/.exec(
			new URL(req.url || '', 'http://localhost').pathname
		);
		if (match) return match[1];
	} catch {
		// fall through to query.path
	}
	const raw = Array.isArray(req.query?.path) ? req.query.path.join('/') : req.query?.path;
	return raw === 'chat' || raw === 'mcp' || raw === 'healthz' ? raw : '';
}

function send(res, status, payload, origin) {
	res.statusCode = status;
	res.setHeader('content-type', 'application/json; charset=utf-8');
	res.setHeader('cache-control', 'no-store');
	if (origin) {
		res.setHeader('access-control-allow-origin', origin);
		res.setHeader('vary', 'Origin');
	}
	res.end(JSON.stringify(payload));
}

export default async function handler(req, res) {
	const path = apiPath(req);
	if (!path) {
		send(res, 404, { error: 'not_found' });
		return;
	}

	// The SvelteKit boot probe calls /healthz through the Vercel rewrite. Proxy
	// the Lambda probe without the secret so the UI can tell configured from
	// missing proxy env; missing Vercel env must still say not configured.
	if (path === 'healthz') {
		if (req.method !== 'GET') {
			send(res, 405, { error: 'method_not_allowed' });
			return;
		}
		const upstream = process.env.PROXY_UPSTREAM;
		if (!upstream || !process.env.PROXY_SECRET) {
			send(res, 503, { error: 'proxy_not_configured' });
			return;
		}
		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), 5000);
		try {
			const health = await fetch(`${upstream.replace(/\/+$/, '')}/healthz`, {
				method: 'GET',
				headers: { accept: 'application/json' },
				signal: controller.signal
			});
			const body = await health.text();
			res.statusCode = health.status;
			res.setHeader('content-type', health.headers.get('content-type') || 'application/json; charset=utf-8');
			res.setHeader('cache-control', 'no-store');
			res.end(body);
		} catch {
			send(res, 502, { error: 'upstream_unreachable' });
		} finally {
			clearTimeout(timer);
		}
		return;
	}

	const origin = req.headers.origin;
	const allowed = origin && allowedOrigins().includes(origin);

	if (req.method === 'OPTIONS') {
		if (!allowed) {
			send(res, 403, { error: 'origin_not_allowed' });
			return;
		}
		res.statusCode = 204;
		res.setHeader('access-control-allow-origin', origin);
		res.setHeader('access-control-allow-methods', 'POST, OPTIONS');
		res.setHeader(
			'access-control-allow-headers',
			'content-type, accept, mcp-protocol-version, mcp-session-id, x-request-id, x-dalangs-peer'
		);
		res.setHeader('vary', 'Origin');
		res.end();
		return;
	}

	if (!allowed) {
		send(res, 403, { error: 'origin_not_allowed' });
		return;
	}
	if (req.method !== 'POST') {
		send(res, 405, { error: 'method_not_allowed' }, allowed ? origin : undefined);
		return;
	}
	if (rateLimited(clientIp(req))) {
		send(res, 429, { error: 'rate_limited' }, allowed ? origin : undefined);
		return;
	}

	const secret = process.env.PROXY_SECRET;
	const upstream = process.env.PROXY_UPSTREAM;
	if (!secret || !upstream) {
		send(res, 503, { error: 'proxy_not_configured' }, allowed ? origin : undefined);
		return;
	}

	const body =
		typeof req.body === 'string'
			? req.body
			: Buffer.isBuffer(req.body)
				? req.body.toString('utf8')
				: JSON.stringify(req.body ?? {});
	if (Buffer.byteLength(body, 'utf8') > MAX_BODY_BYTES) {
		send(res, 413, { error: 'body_too_large' }, allowed ? origin : undefined);
		return;
	}

	const headers = {
		'content-type': 'application/json',
		accept: req.headers.accept || 'text/event-stream',
		origin,
		'x-proxy-secret': secret
	};
	for (const name of ['x-request-id', 'x-dalangs-peer', 'mcp-protocol-version', 'mcp-session-id']) {
		const value = req.headers[name];
		if (typeof value === 'string' && value !== '') headers[name] = value;
	}

	const controller = new AbortController();
	res.on('close', () => {
		if (!res.writableEnded) controller.abort();
	});

	let upstreamRes;
	try {
		upstreamRes = await fetch(`${upstream.replace(/\/+$/, '')}/api/${path}`, {
			method: 'POST',
			headers,
			body,
			signal: controller.signal
		});
	} catch {
		send(res, 502, { error: 'upstream_unreachable' }, allowed ? origin : undefined);
		return;
	}

	res.statusCode = upstreamRes.status;
	for (const name of ['content-type', 'x-resolved-model']) {
		const value = upstreamRes.headers.get(name);
		if (value) res.setHeader(name, value);
	}
	res.setHeader('cache-control', 'no-cache, no-transform');
	res.setHeader('x-accel-buffering', 'no');
	res.setHeader('access-control-allow-origin', origin);
	res.setHeader('access-control-expose-headers', 'X-Resolved-Model');
	res.setHeader('vary', 'Origin');

	if (!upstreamRes.body) {
		res.end();
		return;
	}
	try {
		for await (const chunk of upstreamRes.body) res.write(chunk);
	} catch {
		// Client disconnect or upstream reset mid-stream; never retry a started completion.
	} finally {
		res.end();
	}
}
