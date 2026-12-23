import { afterEach, describe, expect, it, vi } from 'vitest';
import { InferenceStore } from './inferenceStore.svelte';

class MemoryStorage {
	#values = new Map<string, string>();
	getItem(key: string): string | null {
		return this.#values.get(key) ?? null;
	}
	setItem(key: string, value: string): void {
		this.#values.set(key, value);
	}
	removeItem(key: string): void {
		this.#values.delete(key);
	}
}

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('agentConfig', () => {
	it('keeps a per-agent router model and inherits the default when blank', () => {
		const store = new InferenceStore();
		store.settings.routerModel = 'default:free';
		store.settings.agents = {
			query_orchestrator: { mode: 'router', endpoint: '', model: 'own:free', key: '' },
			plan_detector: { mode: 'router', endpoint: '', model: '', key: '' }
		};

		const config = store.agentConfig();
		expect(config.query_orchestrator).toEqual({
			mode: 'router',
			endpoint: '/api/chat',
			model: 'own:free'
		});
		expect(config.plan_detector).toEqual({
			mode: 'router',
			endpoint: '/api/chat',
			model: 'default:free'
		});
	});

	it('passes a per-agent BYOK slot through unchanged', () => {
		const store = new InferenceStore();
		store.settings.agents = {
			index_projector: {
				mode: 'byok',
				endpoint: 'https://api.example/v1/chat/completions',
				model: 'google/gemini',
				key: 'sk-test'
			}
		};

		expect(store.agentConfig().index_projector).toEqual({
			mode: 'byok',
			endpoint: 'https://api.example/v1/chat/completions',
			model: 'google/gemini',
			key: 'sk-test'
		});
	});

	it('lets a BYOK slot inherit the default provider and model', () => {
		const store = new InferenceStore();
		store.settings.byokEndpoint = 'https://default.example/v1/chat/completions';
		store.settings.byokModel = 'default-model';
		store.settings.agents = {
			plan_detector: { mode: 'byok', endpoint: '', model: '', key: 'sk-test' }
		};

		expect(store.agentConfig().plan_detector).toEqual({
			mode: 'byok',
			endpoint: 'https://default.example/v1/chat/completions',
			model: 'default-model',
			key: 'sk-test'
		});
	});
});

describe('failedModels', () => {
	it('disables a failed model until the picker is refreshed', () => {
		const store = new InferenceStore();
		store.markModelFailed('gemma:free', 'HTTP 429');
		store.markModelFailed('', 'ignored');
		expect(store.failedModels).toEqual({ 'gemma:free': 'HTTP 429' });

		store.clearFailedModels();
		expect(store.failedModels).toEqual({});
	});
});

describe('origin-scoped persistence', () => {
	it('persists the BYOK profile but never the key', () => {
		vi.stubGlobal('localStorage', new MemoryStorage());
		const first = new InferenceStore();
		first.settings.mode = 'byok';
		first.settings.byokKey = 'sk-or-v1-test';
		first.settings.byokModel = 'openai/gpt-4o-mini';
		first.persist();

		const second = new InferenceStore();
		second.restore();
		expect(second.settings.mode).toBe('byok');
		expect(second.settings.byokKey).toBe('');
		expect(second.settings.byokModel).toBe('openai/gpt-4o-mini');
	});

	it('restores per-agent slots without their keys', () => {
		vi.stubGlobal('localStorage', new MemoryStorage());
		const first = new InferenceStore();
		first.settings.agents = {
			query_orchestrator: { mode: 'byok', endpoint: '', model: 'm', key: 'sk-slot' }
		};
		first.persist();

		const second = new InferenceStore();
		second.restore();
		expect(second.settings.agents.query_orchestrator).toEqual({
			mode: 'byok',
			endpoint: '',
			model: 'm',
			key: ''
		});
	});

	it('does not resurrect keys an older build left in storage', () => {
		const storage = new MemoryStorage();
		storage.setItem(
			'dalangs.queryplan.inference.v1',
			JSON.stringify({
				mode: 'byok',
				byokKey: 'sk-stale',
				agents: { plan_detector: { mode: 'byok', endpoint: '', model: 'm', key: 'sk-stale-slot' } }
			})
		);
		vi.stubGlobal('localStorage', storage);
		const store = new InferenceStore();
		store.restore();
		expect(store.settings.byokKey).toBe('');
		expect(store.settings.agents.plan_detector.key).toBe('');
	});

	it('the delete control removes the persisted keys', () => {
		vi.stubGlobal('localStorage', new MemoryStorage());
		const store = new InferenceStore();
		store.settings.byokKey = 'sk-delete-me';
		store.persist();
		store.wipeKeys();

		const restored = new InferenceStore();
		restored.restore();
		expect(restored.settings.byokKey).toBe('');
	});

	it('migrates the retired Lambda Function URL to the same-origin proxy', () => {
		const storage = new MemoryStorage();
		storage.setItem(
			'dalangs.queryplan.inference.v1',
			JSON.stringify({
				mode: 'router',
				routerEndpoint: 'https://vxsfsetdnyydoavbqqqg3ltgy40rmzlb.lambda-url.ap-southeast-3.on.aws/api/chat',
				agents: {
					plan_detector: {
						mode: 'router',
						endpoint: 'https://vxsfsetdnyydoavbqqqg3ltgy40rmzlb.lambda-url.ap-southeast-3.on.aws/api/chat',
						model: ''
					}
				}
			})
		);
		vi.stubGlobal('localStorage', storage);
		const store = new InferenceStore();
		store.restore();
		expect(store.settings.routerEndpoint).toBe('/api/chat');
		expect(store.settings.agents.plan_detector.endpoint).toBe('');
	});

	it('migrates router models outside the verified tool-calling list', () => {
		vi.stubGlobal('localStorage', new MemoryStorage());
		const store = new InferenceStore();
		store.settings.routerModel = 'nvidia/nemotron-3.5-super-vl:free';
		store.settings.agents = {
			plan_detector: {
				mode: 'router',
				endpoint: '',
				model: 'nvidia/nemotron-3.5-super-vl:free',
				key: ''
			}
		};
		store.migrateModelPolicy({
			tool_calling: true,
			min_context_tokens: 8000,
			supported_models: ['*:free'],
			tool_calling_models: ['openrouter/free']
		});
		expect(store.settings.routerModel).toBe('');
		expect(store.settings.agents.plan_detector.model).toBe('');
	});

	it('keeps a non-Lambda custom router endpoint', () => {
		const storage = new MemoryStorage();
		storage.setItem(
			'dalangs.queryplan.inference.v1',
			JSON.stringify({
				mode: 'router',
				routerEndpoint: 'https://router.example/api/chat'
			})
		);
		vi.stubGlobal('localStorage', storage);
		const store = new InferenceStore();
		store.restore();
		expect(store.settings.routerEndpoint).toBe('https://router.example/api/chat');
	});

	it('ignores a corrupt stored profile instead of failing boot', () => {
		const storage = new MemoryStorage();
		storage.setItem('dalangs.queryplan.inference.v1', '{not json');
		vi.stubGlobal('localStorage', storage);
		const store = new InferenceStore();
		expect(() => store.restore()).not.toThrow();
		expect(store.settings.mode).toBe('router');
	});

	it('records context windows for the capability preflight', () => {
		const store = new InferenceStore();
		store.rememberModels([{ id: 'gpt-4o-mini', contextLength: 128_000 }]);
		expect(store.contextTokensFor('gpt-4o-mini')).toBe(128_000);
		expect(store.contextTokensFor('')).toBeUndefined();
	});
});
