import { describe, expect, it } from 'vitest';
import { InferenceStore } from './inferenceStore.svelte';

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
