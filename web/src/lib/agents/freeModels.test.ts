import { describe, expect, it } from 'vitest';
import { filterFreeModels, formatContext } from './freeModels';

// The picker is a spending guardrail as much as a UI: a paid id that slipped
// through the filter would be offered to the visitor and then refused by the
// proxy, so the filter itself is pinned here.
describe('filterFreeModels', () => {
	const payload = {
		data: [
			{ id: 'openrouter/free', name: 'Free router', context_length: 0, pricing: { prompt: '0', completion: '0' } },
			{
				id: 'deepseek/deepseek-r1-0528:free',
				name: 'DeepSeek R1',
				context_length: 163840,
				pricing: { prompt: '0', completion: '0' }
			},
			// :free suffix but charged: must not be offered.
			{ id: 'sneaky/model:free', pricing: { prompt: '0', completion: '0.000001' } },
			// Paid, no suffix.
			{ id: 'openai/gpt-4o', pricing: { prompt: '0.000005', completion: '0.000015' } },
			// Free-looking id with no pricing block at all: deny by default.
			{ id: 'unknown/model:free' },
			// Free id with no display name: the id itself is the label.
			{ id: 'cheap/model:free', pricing: { prompt: '0', completion: '0' } },
			{ id: 42 }
		]
	};

	it('keeps only ids that are :free and priced at zero on both sides', () => {
		expect(filterFreeModels(payload).map((model) => model.id)).toEqual([
			'cheap/model:free',
			'deepseek/deepseek-r1-0528:free',
			'openrouter/free'
		]);
	});

	it('carries the context length and falls back to the id as the name', () => {
		const [cheap, deepseek] = filterFreeModels(payload);
		expect(deepseek.contextLength).toBe(163840);
		expect(cheap.name).toBe('cheap/model:free');
		expect(cheap.contextLength).toBe(0);
	});

	it('returns nothing for a payload without a data array', () => {
		expect(filterFreeModels(null)).toEqual([]);
		expect(filterFreeModels({ data: 'nope' })).toEqual([]);
	});

	it('filters to verified tool-capable models plus the free fallback router', () => {
		const catalog = {
			data: [
				{
					id: 'openrouter/free',
					name: 'Free router',
					supported_parameters: ['tools'],
					pricing: { prompt: '0', completion: '0' }
				},
				{
					id: 'verified/model:free',
					name: 'Verified model',
					supported_parameters: ['tools'],
					pricing: { prompt: '0', completion: '0' }
				},
				{
					id: 'no-tools/model:free',
					name: 'No tools',
					supported_parameters: [],
					pricing: { prompt: '0', completion: '0' }
				}
			]
		};
		const options = filterFreeModels(catalog, ['verified/model:free']);
		expect(options.map((model) => model.id)).toEqual(['openrouter/free', 'verified/model:free']);
		const verified = options.find((model) => model.id === 'verified/model:free');
		expect(verified?.verified).toBe(true);
		expect(verified?.supportsTools).toBe(true);
		const fallback = options.find((model) => model.id === 'openrouter/free');
		expect(fallback?.fallback).toBe(true);
		expect(fallback?.verified).toBe(false);
	});
});

describe('formatContext', () => {
	it('renders thousands of tokens', () => {
		expect(formatContext(128000)).toBe('128k ctx');
		expect(formatContext(0)).toBe('— ctx');
	});
});
