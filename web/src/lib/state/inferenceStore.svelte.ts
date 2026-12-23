// Inference state: the default router, the visitor's BYOK slot, and the
// per-agent overrides.
//
// The profile (endpoints, models, modes) persists in origin-scoped localStorage
// so a visitor does not retype it; a BYOK key lives in this tab's memory only
// and is dropped on reload. A key is never put in sly_data, telemetry, peer
// requests, or logs.

import {
	buildApiUrl,
	DEFAULT_BYOK_ENDPOINT,
	DEFAULT_BYOK_MODEL,
	type InferenceConfig,
	type InferenceMode,
	type InferenceSettings
} from '#lib/agents/inference';
import { isToolCallingModelVerified } from '#lib/agents/modelPolicy';
import type { ModelPolicy } from '#lib/types/agent';

export type InferenceTarget = InferenceMode | 'none';

// The inference router is always same-origin: Vite/nginx forward /api/chat to
// the Go proxy locally, and the Vercel Function injects the Lambda secret in
// production. The browser never learns the Lambda Function URL.
const apiBase = '';

const STORAGE_KEY = 'dalangs.queryplan.inference.v1';

const DEFAULT_SETTINGS: InferenceSettings = {
	mode: 'router',
	routerEndpoint: buildApiUrl(apiBase, '/api/chat'),
	// Empty means "whatever UPSTREAM_MODEL the proxy holds": the site owns its
	// default model, and a pinned client id would silently override it.
	routerModel: '',
	byokEndpoint: DEFAULT_BYOK_ENDPOINT,
	byokModel: DEFAULT_BYOK_MODEL,
	byokKey: '',
	agents: {}
};

export class InferenceStore {
	settings = $state<InferenceSettings>({ ...DEFAULT_SETTINGS });
	target = $state<InferenceTarget>('none');
	agentSlotCount = $state(0);
	/** Model ids that failed this session, with the reason the picker shows. */
	failedModels = $state<Record<string, string>>({});
	/** Context windows the free-model picker learned; used by the preflight. */
	modelContexts = $state<Record<string, number>>({});

	/** The site default, for the dialog's "Use default" action. */
	get defaultRouterEndpoint(): string {
		return DEFAULT_SETTINGS.routerEndpoint;
	}

	/** Whether the visitor still uses the published router rather than an override. */
	get routerIsDefault(): boolean {
		return this.settings.routerEndpoint === DEFAULT_SETTINGS.routerEndpoint;
	}

	/** A 429/404 from one model must not be offered again in this tab. */
	markModelFailed(model: string, reason: string): void {
		const id = model.trim();
		if (id === '') return;
		this.failedModels = { ...this.failedModels, [id]: reason };
	}

	/** Explicit Refresh in the picker retries every model. */
	clearFailedModels(): void {
		this.failedModels = {};
	}

	/** Re-reads whether the router holds a key, and how many slots are set. */
	async refresh(): Promise<void> {
		this.target =
			this.settings.mode === 'byok'
				? this.settings.byokKey.trim() === ''
					? 'none'
					: 'byok'
				: (await this.#routerConfigured(this.settings.routerEndpoint))
					? 'router'
					: 'none';
		this.agentSlotCount = Object.keys(this.agentConfig()).length;
	}

	/** True when at least one slot can reach a model. */
	get hasInference(): boolean {
		return this.config() !== null || Object.keys(this.agentConfig()).length > 0;
	}

	config(): InferenceConfig | null {
		if (this.settings.mode === 'byok') {
			if (this.settings.byokKey.trim() === '') return null;
			return {
				mode: 'byok',
				endpoint: this.settings.byokEndpoint,
				model: this.settings.byokModel,
				key: this.settings.byokKey
			};
		}
		if (this.target === 'none') return null;
		return {
			mode: 'router',
			endpoint: this.settings.routerEndpoint,
			model: this.settings.routerModel || undefined
		};
	}

	/**
	 * One endpoint per AI task, when the visitor configured a slot. An empty or
	 * keyless slot inherits the default so a half-filled dialog never breaks a run.
	 */
	agentConfig(): Record<string, InferenceConfig> {
		const out: Record<string, InferenceConfig> = {};
		for (const [agent, slot] of Object.entries(this.settings.agents ?? {})) {
			if (slot.mode === 'inherit') continue;
			if (slot.mode === 'byok') {
				if (slot.key.trim() === '') continue;
				// A half-filled BYOK slot inherits the default provider/model, so
				// picking BYOK and pasting only a key still runs.
				out[agent] = {
					mode: 'byok',
					endpoint: slot.endpoint || this.settings.byokEndpoint,
					model: slot.model || this.settings.byokModel,
					key: slot.key
				};
			} else {
				// An explicit router slot inherits the default model unless it
				// names one; otherwise switching a slot to "router" would
				// silently drop the model the visitor picked.
				const model = slot.model.trim() || this.settings.routerModel.trim();
				out[agent] = {
					mode: 'router',
					endpoint: slot.endpoint || this.settings.routerEndpoint,
					...(model ? { model } : {})
				};
			}
		}
		return out;
	}

	/** Drops every key from memory. */
	wipeKeys(): void {
		const clearedAgents: InferenceSettings['agents'] = {};
		for (const [name, slot] of Object.entries(this.settings.agents ?? {})) {
			clearedAgents[name] = { ...slot, key: '' };
		}
		this.settings = { ...this.settings, byokKey: '', agents: clearedAgents };
		this.persist();
	}

	/** Rehydrates the origin-scoped profile; corrupt or foreign data is ignored. */
	restore(): void {
		const store = browserStorage();
		if (!store) return;
		let raw: string | null = null;
		try {
			raw = store.getItem(STORAGE_KEY);
		} catch {
			return;
		}
		if (!raw) return;
		try {
			const parsed = JSON.parse(raw) as Partial<InferenceSettings>;
			if (!parsed || typeof parsed !== 'object') return;
			this.settings = restoreSettings(parsed);
		} catch {
			// A corrupt entry must not break boot; the defaults stay in place.
		}
	}

	/**
	 * Resets router models that are no longer verified for the full tool-calling
	 * loop (for example an old `:free` pick from before capability policy).
	 * BYOK models are untouched: any visitor endpoint is allowed with a warning.
	 */
	migrateModelPolicy(policy: ModelPolicy | null): void {
		const verified = policy?.tool_calling_models;
		if (!Array.isArray(verified) || verified.length === 0) return;
		const routerModel =
			this.settings.routerModel.trim() !== '' && !isToolCallingModelVerified(policy, this.settings.routerModel)
				? ''
				: this.settings.routerModel;
		let agentsChanged = false;
		const agents: InferenceSettings['agents'] = {};
		for (const [name, slot] of Object.entries(this.settings.agents)) {
			if (
				slot.mode === 'router' &&
				slot.model.trim() !== '' &&
				!isToolCallingModelVerified(policy, slot.model)
			) {
				agents[name] = { ...slot, model: '' };
				agentsChanged = true;
			} else {
				agents[name] = slot;
			}
		}
		if (routerModel === this.settings.routerModel && !agentsChanged) return;
		this.settings = { ...this.settings, routerModel, agents };
		this.persist();
	}

	/** Writes the profile to origin-scoped localStorage, never the key. */
	persist(): void {
		const store = browserStorage();
		if (!store) return;
		const agents: InferenceSettings['agents'] = {};
		for (const [name, slot] of Object.entries(this.settings.agents ?? {})) {
			agents[name] = { ...slot, key: '' };
		}
		try {
			// The key stays tab-scoped: a reload drops it instead of rehydrating it.
			store.setItem(STORAGE_KEY, JSON.stringify({ ...this.settings, byokKey: '', agents }));
		} catch {
			// Private mode or a full quota: the in-memory slot still works.
		}
	}

	/** Records the catalog's context windows so the preflight can check them. */
	rememberModels(models: { id: string; contextLength: number }[]): void {
		const next = { ...this.modelContexts };
		for (const model of models) {
			if (model.contextLength > 0) next[model.id] = model.contextLength;
		}
		this.modelContexts = next;
	}

	contextTokensFor(model?: string): number | undefined {
		const id = (model ?? '').trim();
		return id === '' ? undefined : this.modelContexts[id];
	}

	/** The router answers /healthz with upstream=configured when it holds a key. */
	async #routerConfigured(endpoint: string): Promise<boolean> {
		try {
			const url = new URL(endpoint, window.location.href);
			const health = await fetch(new URL('/healthz', url), { cache: 'no-store' });
			if (!health.ok) return false;
			const body = (await health.json()) as { upstream?: string };
			return body.upstream === 'configured';
		} catch {
			return false;
		}
	}
}

function browserStorage(): Storage | null {
	try {
		return typeof localStorage === 'undefined' ? null : localStorage;
	} catch {
		// A blocked storage accessor must not crash boot.
		return null;
	}
}

/**
 * Older builds persisted the direct Lambda Function URL as the router default.
 * That URL is now rotated and unauthenticated direct requests are forbidden;
 * migrate it to the same-origin `/api/chat` proxy on restore.
 */
function isLegacyLambdaFunctionUrl(endpoint: string): boolean {
	try {
		return /\.lambda-url\.[^.]+\.on\.aws$/i.test(new URL(endpoint, 'https://local.invalid').hostname);
	} catch {
		return false;
	}
}

function restoreSettings(raw: Partial<InferenceSettings>): InferenceSettings {
	const agents: InferenceSettings['agents'] = {};
	const stored = raw.agents && typeof raw.agents === 'object' ? raw.agents : {};
	for (const [name, slot] of Object.entries(stored)) {
		if (!slot || typeof slot !== 'object') continue;
		const endpoint = typeof slot.endpoint === 'string' ? slot.endpoint : '';
		agents[name] = {
			mode: slot.mode === 'router' || slot.mode === 'byok' ? slot.mode : 'inherit',
			// A per-agent endpoint on the retired Function URL inherits the default.
			endpoint: isLegacyLambdaFunctionUrl(endpoint) ? '' : endpoint,
			model: typeof slot.model === 'string' ? slot.model : '',
			// Older builds stored keys; a stale entry must not resurrect a secret.
			key: ''
		};
	}
	const routerEndpoint =
		typeof raw.routerEndpoint === 'string' && raw.routerEndpoint.trim() !== ''
			? raw.routerEndpoint
			: DEFAULT_SETTINGS.routerEndpoint;
	return {
		mode: raw.mode === 'byok' ? 'byok' : 'router',
		routerEndpoint: isLegacyLambdaFunctionUrl(routerEndpoint)
			? DEFAULT_SETTINGS.routerEndpoint
			: routerEndpoint,
		routerModel: typeof raw.routerModel === 'string' ? raw.routerModel : '',
		byokEndpoint:
			typeof raw.byokEndpoint === 'string' && raw.byokEndpoint.trim() !== ''
				? raw.byokEndpoint
				: DEFAULT_SETTINGS.byokEndpoint,
		byokModel:
			typeof raw.byokModel === 'string' && raw.byokModel.trim() !== ''
				? raw.byokModel
				: DEFAULT_SETTINGS.byokModel,
		byokKey: '',
		agents
	};
}
