import { describe, expect, it } from 'vitest';
import { classifyStatement } from './apply';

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
