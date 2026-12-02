// Free-tier model discovery.
//
// OpenRouter publishes its catalog without a key, so the browser can list what
// costs nothing and let the visitor pick from it. The list lives in the tab's
// memory for the life of the tab — no localStorage, no IndexedDB — which is what
// keeps the zero-storage promise and the 256 MB proxy budget untouched.

export interface FreeModelOption {
	id: string;
	name: string;
	contextLength: number;
}

const CATALOG_URL = 'https://openrouter.ai/api/v1/models';

/** What the picker offers when the catalog cannot be reached. */
export const FREE_FALLBACK: FreeModelOption[] = [
	{ id: 'openrouter/free', name: 'OpenRouter free router', contextLength: 0 },
	{ id: 'deepseek/deepseek-r1-0528:free', name: 'DeepSeek R1 (free)', contextLength: 163840 },
	{ id: 'meta-llama/llama-3.3-70b-instruct:free', name: 'Llama 3.3 70B Instruct (free)', contextLength: 131072 }
];

interface CatalogEntry {
	id?: unknown;
	name?: unknown;
	context_length?: unknown;
	pricing?: { prompt?: unknown; completion?: unknown } | null;
}

/** Keeps only ids that are explicitly free and priced at zero on both sides. */
export function filterFreeModels(payload: unknown): FreeModelOption[] {
	const data = (payload as { data?: unknown })?.data;
	if (!Array.isArray(data)) return [];

	return (data as CatalogEntry[])
		.filter((model) => {
			if (typeof model?.id !== 'string') return false;
			if (model.id !== 'openrouter/free' && !model.id.endsWith(':free')) return false;
			return Number(model.pricing?.prompt ?? 1) === 0 && Number(model.pricing?.completion ?? 1) === 0;
		})
		.map((model) => ({
			id: model.id as string,
			name: typeof model.name === 'string' ? model.name : (model.id as string),
			contextLength: Number(model.context_length ?? 0) || 0
		}))
		.sort((a, b) => a.id.localeCompare(b.id));
}

export async function fetchFreeModels(signal?: AbortSignal): Promise<FreeModelOption[]> {
	const response = await fetch(CATALOG_URL, { signal });
	if (!response.ok) throw new Error(`model catalog: HTTP ${response.status}`);
	return filterFreeModels(await response.json());
}

/** 128000 -> "128k ctx"; kept next to the picker so both agree on the format. */
export function formatContext(tokens: number): string {
	if (tokens <= 0) return '— ctx';
	return `${Math.round(tokens / 1000)}k ctx`;
}
