import { describe, expect, it } from 'vitest';
import { SlyData, stripInboundSlyData } from './slydataGuard';

const fields = [
	{ name: 'catalog_stats', scope: 'local_only' as const },
	{ name: 'query_text', scope: 'peer_allowed' as const },
	{ name: 'plan_summary', scope: 'peer_allowed' as const }
];

describe('SlyData', () => {
	it('refuses a field the network never declared', () => {
		const sly = new SlyData(fields);
		expect(() => sly.put('visitor_email', 'a@b.c')).toThrow(/not declared/);
	});

	it('refuses a credential-shaped field even if it were declared', () => {
		const sly = new SlyData([...fields, { name: 'byok_key', scope: 'peer_allowed' }]);
		expect(() => sly.put('byok_key', 'sk-live-123')).toThrow(/credential-shaped/);
		expect(sly.rejectedCount).toBe(1);
	});

	it('refuses a value that looks like a provider key', () => {
		const sly = new SlyData(fields);
		expect(() => sly.put('query_text', 'sk-proj-abc123')).toThrow(/credential-shaped/);
	});

	it('denies local_only fields at the peer boundary and counts them', () => {
		const sly = new SlyData(fields);
		sly.put('catalog_stats', { orders: 5_000_000 });
		sly.put('query_text', 'SELECT 1');
		sly.put('plan_summary', 'SeqScan');

		const exported = sly.exportForPeer();
		expect(exported.data).toEqual({ query_text: 'SELECT 1', plan_summary: 'SeqScan' });
		expect(exported.filtered).toBe(1);
	});

	it('exports nothing when no field is allowed to cross', () => {
		const sly = new SlyData(fields);
		sly.put('catalog_stats', { rows: 1 });
		expect(sly.exportForPeer()).toEqual({ data: {}, filtered: 1 });
	});
});

describe('stripInboundSlyData', () => {
	const declared = fields.map((field) => field.name);

	it('keeps only allow-listed sly_data keys and strips declared top-level fields', () => {
		const body = {
			sly_data: { query_text: 'SELECT 1', catalog_stats: { rows: 5 } },
			catalog_stats: { rows: 5 },
			peer: 'p'
		};
		expect(stripInboundSlyData(body, ['query_text'], declared)).toEqual({
			sly_data: { query_text: 'SELECT 1' },
			peer: 'p'
		});
		// The input is untouched.
		expect(body.sly_data.catalog_stats).toEqual({ rows: 5 });
		expect(body.catalog_stats).toEqual({ rows: 5 });
	});

	it('returns a non-object body unchanged', () => {
		expect(stripInboundSlyData('plain', ['query_text'], declared)).toBe('plain');
		expect(stripInboundSlyData(null, [], declared)).toBeNull();
	});
});
