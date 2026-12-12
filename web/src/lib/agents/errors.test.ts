import { describe, expect, it } from 'vitest';
import { isAbort, toRunError } from './errors';

describe('abort classification', () => {
	it('recognizes the abort reason string, a plain Error, and a DOMException', () => {
		expect(isAbort('cancelled by the visitor')).toBe(true);
		expect(isAbort(new Error('cancelled by the visitor'))).toBe(true);
		expect(isAbort(new DOMException('cancelled by the visitor', 'AbortError'))).toBe(true);
		expect(isAbort(new Error('boom'))).toBe(false);
	});

	it('reports a visitor cancel as Run cancelled, not Run failed', () => {
		const error = toRunError(new Error('cancelled by the visitor'));
		expect(error.kind).toBe('cancelled');
		expect(error.title).toBe('Run cancelled');
	});
});
