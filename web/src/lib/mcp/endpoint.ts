// Declared MCP servers are resolved the same way the router is built: a
// relative path such as `/api/mcp` lands on the deployment's API base
// (`buildApiUrl(VITE_API_BASE, '/api/chat')`), while an absolute third-party
// URL is used exactly as declared.

import { buildApiUrl } from '#lib/agents/inference';

export function resolveDeclaredServer(
	declared: string,
	routerEndpoint: string,
	origin?: string
): string {
	const value = declared.trim();
	if (!value.startsWith('/') || value.startsWith('//')) return value;
	// The default router endpoint is the API base plus /api/chat; keep the base.
	const base = routerEndpoint.trim().replace(/\/api\/chat\/?$/, '');
	const resolved = buildApiUrl(base, value);
	// The MCP transport requires an absolute endpoint; a same-origin base still
	// needs the page origin in front of it.
	if (resolved.startsWith('/') && !resolved.startsWith('//') && origin) {
		return new URL(resolved, origin).toString();
	}
	return resolved;
}
