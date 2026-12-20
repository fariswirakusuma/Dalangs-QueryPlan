import { describe, expect, it } from 'vitest';
import { isAbort, toRunError } from './errors';
import { InferenceError } from './inference';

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

describe('proxy error diagnosis', () => {
	it('distinguishes missing proxy config from missing upstream key', () => {
		const notConfigured = toRunError(new InferenceError('{"error":"proxy_not_configured"}', 503));
		expect(notConfigured.title).toBe('Inference proxy not configured');
		expect(notConfigured.detail).toContain('PROXY_UPSTREAM');

		const noKey = toRunError(new InferenceError('{"error":"no_inference_credential"}', 503));
		expect(noKey.kind).toBe('no-credential');
		expect(noKey.title).toBe('No inference credential');
	});

	it('reports a rejected proxy secret', () => {
		const rejected = toRunError(new InferenceError('{"error":"unauthorized"}', 401));
		expect(rejected.title).toBe('Proxy secret rejected');
		expect(rejected.detail).toContain('X-Proxy-Secret');
	});
});
