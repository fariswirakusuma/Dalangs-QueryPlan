import { describe, expect, it } from 'vitest';
import links from '../../../static/links.json';

describe('links.json', () => {
	it('publishes the Profile 0.3 symbolic link-map shape', () => {
		expect(links.version).toBe(1);
		expect(Array.isArray(links.networks)).toBe(false);
		const networks = links.networks as Record<string, Record<string, string>>;
		expect(Object.keys(networks)).toEqual(['dalangs_queryplan']);
		for (const bindings of Object.values(networks)) {
			expect(Object.keys(bindings).length).toBeGreaterThan(0);
			for (const url of Object.values(bindings)) {
				expect(url).toMatch(/^https:\/\//);
			}
		}
	});
});
