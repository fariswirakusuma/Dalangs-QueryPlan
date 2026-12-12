import { describe, expect, it } from 'vitest';
import { REWRITE_BOTTLENECKS, bottleneckLabel, bottleneckTone, formatDuration } from './format';

describe('bottleneck labels', () => {
	it('names every kind the classifier emits', () => {
		expect(bottleneckLabel('missing_index')).toBe('MISSING INDEX');
		expect(bottleneckLabel('full_scan_optimal')).toBe('FULL SCAN OPTIMAL');
		expect(bottleneckLabel('correlated_subquery')).toBe('CORRELATED SUBQUERY');
		expect(bottleneckLabel('redundant_join')).toBe('REDUNDANT JOIN');
		expect(bottleneckLabel('repeated_subquery_scan')).toBe('REPEATED SUBQUERY SCAN');
		expect(bottleneckLabel('unguarded_upsert')).toBe('UNGUARDED UPSERT');
		expect(bottleneckLabel('')).toBe('—');
	});

	it('reserves red for a fixable access path', () => {
		expect(bottleneckTone('missing_index')).toBe('bad');
		expect(bottleneckTone('write_amplification_reject')).toBe('warn');
		expect(bottleneckTone('full_scan_optimal')).toBe('ok');
		expect(bottleneckTone('none')).toBe('ok');
	});

	it('tones the rewrite kids by how bad the statement is', () => {
		expect(bottleneckTone('correlated_subquery')).toBe('bad');
		expect(bottleneckTone('unguarded_upsert')).toBe('bad');
		expect(bottleneckTone('redundant_join')).toBe('warn');
		expect(bottleneckTone('repeated_subquery_scan')).toBe('warn');
		expect(REWRITE_BOTTLENECKS.size).toBe(4);
	});
});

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
