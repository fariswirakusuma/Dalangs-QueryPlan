import { describe, expect, it } from 'vitest';
import { classifyStatement, validateApplyRequest } from './apply';

describe('MCP statement classification', () => {
	it('treats reads as read', () => {
		expect(classifyStatement('SELECT * FROM orders')).toBe('read');
		expect(classifyStatement('-- comment\nEXPLAIN SELECT 1')).toBe('read');
	});

	it('treats CREATE/INSERT/UPDATE with WHERE as write', () => {
		expect(classifyStatement('CREATE INDEX idx ON orders (id)')).toBe('write');
		expect(classifyStatement('INSERT INTO orders (id) VALUES (1)')).toBe('write');
		expect(classifyStatement('UPDATE orders SET total = 1 WHERE id = 2')).toBe('write');
	});

	it('treats DROP/TRUNCATE/ALTER DROP/UPDATE without WHERE as destructive', () => {
		expect(classifyStatement('DROP INDEX idx')).toBe('destructive');
		expect(classifyStatement('TRUNCATE orders')).toBe('destructive');
		expect(classifyStatement('ALTER TABLE orders DROP COLUMN total')).toBe('destructive');
		expect(classifyStatement('DELETE FROM orders')).toBe('destructive');
		expect(classifyStatement('UPDATE orders SET total = 0')).toBe('destructive');
	});

	it('any destructive statement makes the script destructive', () => {
		expect(classifyStatement('CREATE INDEX idx ON orders (id); DROP INDEX old_idx;')).toBe('destructive');
	});
});

describe('MCP apply request validation', () => {
	const valid = {
		server: 'https://db.example/mcp',
		origin: 'https://db.example',
		ddl: 'CREATE INDEX idx ON orders (id)',
		classification: 'write'
	};

	it('accepts a complete apply request', () => {
		expect(validateApplyRequest(valid)).toEqual([]);
	});

	it('fails closed on a missing or empty ddl, origin, or server', () => {
		expect(validateApplyRequest({ ...valid, ddl: '' })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, ddl: undefined })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, origin: undefined })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, server: '' })).not.toEqual([]);
	});

	it('rejects an unknown classification and extra properties', () => {
		expect(validateApplyRequest({ ...valid, classification: 'drop' })).not.toEqual([]);
		expect(validateApplyRequest({ ...valid, extra: true })).not.toEqual([]);
	});
});
