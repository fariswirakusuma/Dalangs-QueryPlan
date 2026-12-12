import { describe, expect, it } from 'vitest';
import {
	destinationIdentity,
	parsePeerReference,
	resolvePeerDefinitionUrl,
	validateMcpUrl
} from './peerUrl';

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

	it('rejects template placeholders before any fetch', () => {
		expect(() => validateMcpUrl('https://tools.test/a b/mcp')).toThrow(/angle brackets|placeholders/);
		expect(() => parsePeerReference('https://peer.test/<')).toThrow(/angle brackets|placeholders/);
	});

	it('rejects private, loopback, and link-local IP literals off localhost', () => {
		for (const host of ['10.0.0.5', '172.20.1.2', '192.168.1.8', '169.254.169.254', '0.0.0.0']) {
			expect(() => validateMcpUrl(`https://${host}/mcp`)).toThrow(/private|link-local/);
		}
		expect(() => parsePeerReference('https://[fe80::1]/agents/peer')).toThrow(/private|link-local/);
		expect(() => parsePeerReference('https://metadata.local/agents/peer')).toThrow(/\.local/);
	});
});

describe('parsePeerReference', () => {
	it('maps the Profile 0.3 network URL to the site manifest', () => {
		expect(parsePeerReference('https://peer.example/agents/transit')).toEqual({
			manifestUrl: 'https://peer.example/agents/agent-manifest.json',
			networkName: 'transit'
		});
	});

	it('treats a manifest URL as a single-network manifest', () => {
		expect(parsePeerReference('https://peer.example/agent-manifest.json')).toEqual({
			manifestUrl: 'https://peer.example/agent-manifest.json'
		});
	});

	it('maps a bare origin to /agent-manifest.json', () => {
		expect(parsePeerReference('https://peer.example')).toEqual({
			manifestUrl: 'https://peer.example/agent-manifest.json'
		});
	});
});

describe('destinationIdentity', () => {
	it('keys a remote destination by origin and network name', () => {
		expect(
			destinationIdentity('https://peer.example/agents/agent-manifest.json', 'transit')
		).toBe('https://peer.example/transit');
	});

	it('keys a same-origin manifest path by its path prefix', () => {
		expect(destinationIdentity('/peers/dba-policy/agent-manifest.json', 'dba_policy')).toBe('/dba_policy');
	});
});

describe('resolvePeerDefinitionUrl', () => {
	it('allows an absolute definition on another origin', () => {
		expect(
			resolvePeerDefinitionUrl('https://cdn.example/network.json', 'https://peer.example/agent-manifest.json')
		).toBe('https://cdn.example/network.json');
	});

	it('resolves a relative definition against the manifest', () => {
		expect(
			resolvePeerDefinitionUrl('network.json', 'https://peer.example/agents/agent-manifest.json')
		).toBe('https://peer.example/agents/network.json');
	});

	it('resolves a relative definition against a same-origin manifest path', () => {
		expect(resolvePeerDefinitionUrl('network.json', '/peers/dba-policy/agent-manifest.json')).toBe(
			'/peers/dba-policy/network.json'
		);
	});

	it('rejects credentials, protocol-relative URLs, and private literals', () => {
		expect(() =>
			resolvePeerDefinitionUrl('https://user:pass@cdn.example/network.json', 'https://peer.example/agent-manifest.json')
		).toThrow(/credentials/);
		expect(() => resolvePeerDefinitionUrl('//cdn.example/network.json', 'https://peer.example/agent-manifest.json')).toThrow(
			/protocol-relative/
		);
		expect(() =>
			resolvePeerDefinitionUrl('https://10.0.0.5/network.json', 'https://peer.example/agent-manifest.json')
		).toThrow(/private|link-local/);
	});
});
