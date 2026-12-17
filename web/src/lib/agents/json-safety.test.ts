import { describe, expect, it } from 'vitest';
import { parseUntrustedJson } from './json-safety';

describe('parseUntrustedJson', () => {
	it('rejects a nested __proto__ key', () => {
		expect(() => parseUntrustedJson('{"a":{"b":{"__proto__":{"polluted":true}}}}')).toThrow(
			'untrusted JSON declares reserved key "__proto__"'
		);
	});

	it('rejects a constructor key', () => {
		expect(() => parseUntrustedJson('{"a":{"constructor":"x"}}')).toThrow(
			'untrusted JSON declares reserved key "constructor"'
		);
	});

	it('passes a normal document unchanged', () => {
		const text = '{"network":{"id":"peer","origin":"https://peer.example"},"tools":[{"name":"a"}]}';
		expect(parseUntrustedJson(text)).toEqual(JSON.parse(text));
	});
});
