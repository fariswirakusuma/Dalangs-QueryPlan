import { describe, expect, it } from 'vitest';
import { validateMcpUrl } from './peerUrl';

describe('validateMcpUrl', () => {
	it('accepts https endpoints and localhost http for development', () => {
		expect(validateMcpUrl('https://tools.example/mcp')).toBe('https://tools.example/mcp');
		expect(validateMcpUrl('http://localhost:9000/mcp')).toBe('http://localhost:9000/mcp');
		expect(validateMcpUrl('http://127.0.0.1:9000/mcp')).toBe('http://127.0.0.1:9000/mcp');
	});

	it('fails closed on empty, protocol-relative, credentialed, and plaintext remote URLs', () => {
		expect(() => validateMcpUrl('')).toThrow(/empty/);
		expect(() => validateMcpUrl('//evil.example/mcp')).toThrow(/protocol-relative/);
		expect(() => validateMcpUrl('https://user:pass@tools.example/mcp')).toThrow(/credentials/);
		expect(() => validateMcpUrl('http://tools.example/mcp')).toThrow(/HTTPS/);
		expect(() => validateMcpUrl('not a url')).toThrow(/invalid/);
	});
});
