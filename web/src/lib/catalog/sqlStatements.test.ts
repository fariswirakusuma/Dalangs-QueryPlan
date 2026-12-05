import { describe, expect, it } from 'vitest';
import { splitStatements } from './sqlStatements';

describe('splitStatements', () => {
	it('splits multiple SELECTs and drops the trailing terminator', () => {
		expect(splitStatements('SELECT 1; SELECT 2;\nSELECT 3;')).toEqual([
			'SELECT 1',
			'SELECT 2',
			'SELECT 3'
		]);
	});

	it('ignores semicolons inside quotes and parentheses', () => {
		expect(
			splitStatements(
				"SELECT 'a;b', \"c;d\", `e;f` FROM t; SELECT (1; 2); SELECT 3"
			)
		).toEqual(["SELECT 'a;b', \"c;d\", `e;f` FROM t", 'SELECT (1; 2)', 'SELECT 3']);
	});

	it('strips line and block comments, including comment-only input', () => {
		expect(splitStatements('-- one\nSELECT 1 /* two */; -- trailing')).toEqual(['SELECT 1']);
		expect(splitStatements('-- only\n/* comments */')).toEqual([]);
	});

	it('treats a doubled quote as an escaped quote', () => {
		expect(splitStatements("SELECT 'it''s; fine'; SELECT 2")).toEqual([
			"SELECT 'it''s; fine'",
			'SELECT 2'
		]);
	});
});
