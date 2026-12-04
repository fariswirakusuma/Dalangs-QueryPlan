import { describe, expect, it } from 'vitest';
import { resolveDeclaredServer } from './endpoint';

describe('resolveDeclaredServer', () => {
	it('resolves a relative server against the same-origin API base', () => {
		expect(resolveDeclaredServer('/api/mcp', '/api/chat')).toBe('/api/mcp');
	});

	it('resolves a relative server against an absolute deployment base', () => {
		expect(resolveDeclaredServer('/api/mcp', 'https://proxy.example.com/api/chat')).toBe(
			'https://proxy.example.com/api/mcp'
		);
	});

	it('absolutises a same-origin relative server with the page origin', () => {
		expect(resolveDeclaredServer('/api/mcp', '/api/chat', 'http://localhost:3030')).toBe(
			'http://localhost:3030/api/mcp'
		);
	});

	it('keeps a third-party absolute URL exactly as declared', () => {
		expect(resolveDeclaredServer('https://mcp.deepwiki.com/mcp', 'https://proxy.example.com/api/chat')).toBe(
			'https://mcp.deepwiki.com/mcp'
		);
	});

	it('rejects protocol-relative paths by leaving them for the URL validator', () => {
		expect(resolveDeclaredServer('//evil.example/mcp', 'https://proxy.example.com/api/chat')).toBe(
			'//evil.example/mcp'
		);
	});
});
