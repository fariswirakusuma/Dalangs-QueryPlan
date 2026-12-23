// Free-tier model discovery.
//
// OpenRouter publishes its catalog without a key, so the browser can list what
// costs nothing and let the visitor pick from it. The list lives in the tab's
// memory for the life of the tab — no localStorage, no IndexedDB — which is what
// keeps the zero-storage promise and the 256 MB proxy budget untouched.

import { matchesModelPattern } from './modelPolicy';

export interface FreeModelOption {
	id: string;
	name: string;
	contextLength: number;
	/** OpenRouter advertises `tools` in supported_parameters. */
	supportsTools?: boolean;
	/** Matches the manifest's verified tool-calling list. */
	verified?: boolean;
	/** The label `openrouter/free` is only the last-resort fallback router. */
	fallback?: boolean;
}

const CATALOG_URL = 'https://openrouter.ai/api/v1/models';

/** What the picker offers when the catalog cannot be reached. */
export const FREE_FALLBACK: FreeModelOption[] = [
	{
		id: 'openrouter/free',
		name: 'OpenRouter free router',
		contextLength: 0,
		supportsTools: true,
		verified: false,
		fallback: true
	}
];

interface CatalogEntry {
	id?: unknown;
	name?: unknown;
	context_length?: unknown;
	pricing?: { prompt?: unknown; completion?: unknown } | null;
	supported_parameters?: unknown;
}

/**
 * Keeps only ids that are explicitly free and priced at zero on both sides.
 * When toolCallingModels is supplied (the manifest's verified list), options
 * outside that list are hidden unless they are the openrouter/free fallback;
 * the picker must not offer an unverified model for the full agent loop.
 */
export function filterFreeModels(payload: unknown, toolCallingModels?: string[]): FreeModelOption[] {
	const data = (payload as { data?: unknown })?.data;
	if (!Array.isArray(data)) return [];

	return (data as CatalogEntry[])
		.filter((model) => {
			if (typeof model?.id !== 'string') return false;
			if (model.id !== 'openrouter/free' && !model.id.endsWith(':free')) return false;
			return Number(model.pricing?.prompt ?? 1) === 0 && Number(model.pricing?.completion ?? 1) === 0;
		})
		.map((model) => {
			const id = model.id as string;
			const params = Array.isArray(model.supported_parameters) ? model.supported_parameters : [];
			const supportsTools = params.includes('tools');
			const fallback = id === 'openrouter/free';
			const verified = Boolean(
				!fallback &&
					toolCallingModels &&
					toolCallingModels.length > 0 &&
					supportsTools &&
					matchesModelPattern(toolCallingModels, id)
			);
			return {
				id,
				name: typeof model.name === 'string' ? model.name : id,
				contextLength: Number(model.context_length ?? 0) || 0,
				supportsTools,
				verified,
				fallback
			};
		})
		.filter((model) => {
			if (model.fallback) return true;
			if (!toolCallingModels || toolCallingModels.length === 0) return true;
			return model.verified === true;
		})
		.sort((a, b) => a.id.localeCompare(b.id));
}

export async function fetchFreeModels(
	signal?: AbortSignal,
	toolCallingModels?: string[]
): Promise<FreeModelOption[]> {
	const response = await fetch(CATALOG_URL, { signal });
	if (!response.ok) throw new Error(`model catalog: HTTP ${response.status}`);
	return filterFreeModels(await response.json(), toolCallingModels);
}

/** 128000 -> "128k ctx"; kept next to the picker so both agree on the format. */
export function formatContext(tokens: number): string {
	if (tokens <= 0) return '— ctx';
	return `${Math.round(tokens / 1000)}k ctx`;
}
