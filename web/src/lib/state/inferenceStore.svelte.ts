// Inference state: the default router, the visitor's BYOK slot, and the
// per-agent overrides.
//
// A key lives in this tab's memory only. It is never persisted, never put in
// sly_data, and wiped on unload. Nothing here builds an AgentRuntime; the
// session does that from the config these methods return.

import {
	buildApiUrl,
	DEFAULT_BYOK_ENDPOINT,
	DEFAULT_BYOK_MODEL,
	type InferenceConfig,
	type InferenceMode,
	type InferenceSettings
} from '#lib/agents/inference';

export type InferenceTarget = InferenceMode | 'none';

// Where the inference router lives. Empty means same-origin (the Vite dev proxy),
// which is the default. A static deployment sets VITE_API_BASE to the proxy
// origin. VITE_* is public by design: it is a Config value, never a secret.
const apiBase = import.meta.env.VITE_API_BASE ?? '';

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

	/** Drops every key from memory. Called on unload. */
	wipeKeys(): void {
		const clearedAgents: InferenceSettings['agents'] = {};
		for (const [name, slot] of Object.entries(this.settings.agents ?? {})) {
			clearedAgents[name] = { ...slot, key: '' };
		}
		this.settings = { ...this.settings, byokKey: '', agents: clearedAgents };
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
