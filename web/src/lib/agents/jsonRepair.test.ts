import { describe, expect, it } from 'vitest';
import { parseJsonLoose, stripTrailingCommas } from './jsonRepair';

describe('parseJsonLoose', () => {
	it('repairs fenced JSON and trailing commas', () => {
		expect(parseJsonLoose('```json\n{"a":1,}\n```')).toEqual({ a: 1 });
		expect(parseJsonLoose('here {"a":[1,2,],} done')).toEqual({ a: [1, 2] });
	});

	it('unwraps double- and triple-encoded JSON', () => {
		const once = JSON.stringify({ sql: 'SELECT 1' });
		const twice = JSON.stringify(once);
		const thrice = JSON.stringify(twice);
		expect(parseJsonLoose(once)).toEqual({ sql: 'SELECT 1' });
		expect(parseJsonLoose(twice)).toEqual({ sql: 'SELECT 1' });
		expect(parseJsonLoose(thrice)).toEqual({ sql: 'SELECT 1' });
	});

	it('does not let braces or commas inside strings break extraction', () => {
		expect(parseJsonLoose('prefix {"sql":"select \'}\' , from t","b":[1,2,]} suffix')).toEqual({
			sql: "select '}' , from t",
			b: [1, 2]
		});
	});

	it('still rejects non-JSON', () => {
		expect(() => parseJsonLoose('not json at all')).toThrow();
	});
});

describe('stripTrailingCommas', () => {
	it('only removes structural trailing commas', () => {
		expect(stripTrailingCommas('{"a":"x, }","b":[1,2,],}')).toBe('{"a":"x, }","b":[1,2]}');
	});
});
