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
