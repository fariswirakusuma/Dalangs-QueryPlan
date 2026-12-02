import { describe, expect, it } from 'vitest';
import { formatDuration } from './format';

describe('formatDuration', () => {
	it('switches from ms to s to m as the value grows', () => {
		expect(formatDuration(0.6)).toBe('0.6 ms');
		expect(formatDuration(1500)).toBe('1.5 s');
		expect(formatDuration(185_870)).toBe('3m 06s');
		expect(formatDuration(3_600_000)).toBe('1h 00m');
	});

	it('does not print a negative or non-finite duration', () => {
		expect(formatDuration(-1)).toBe('—');
		expect(formatDuration(Number.NaN)).toBe('—');
	});
});
