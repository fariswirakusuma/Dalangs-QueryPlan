import { describe, expect, it } from 'vitest';
import { migrationAuditJson, migrationAuditMarkdown, summarizeMigration } from './migrationAudit';

describe('migration audit summary', () => {
	it('classifies a destructive migration and explains it in plain language', () => {
		const result = summarizeMigration({
			statements: [
				{ statement_index: 0, kind: 'DROP', classification: 'destructive', effect_classification: 'destructive', risk: 'drops table' },
				{ statement_index: 1, kind: 'CREATE', classification: 'write', effect_classification: 'write' }
			],
			read: 0,
			write: 1,
			destructive: 1,
			ignored: 2
		});
		expect(result.risk).toBe('destructive');
		expect(result.headline).toContain('destructive');
		expect(result.counts).toEqual({ total: 2, read: 0, write: 1, destructive: 1, ignored: 2 });
		expect(result.findings[0].risk).toBe('drops table');
		expect(result.summary.join(' ')).toContain('Nothing was executed');
	});

	it('treats an unknown classification as destructive fail-closed', () => {
		const result = summarizeMigration({
			statements: [{ statement_index: 0, kind: 'UNKNOWN', effect_classification: '' }],
			read: 0,
			write: 0,
			destructive: 0,
			ignored: 0
		});
		expect(result.risk).toBe('destructive');
	});

	it('fails closed when the engine returns no statements', () => {
		expect(() => summarizeMigration(undefined)).toThrow(/no statement classifications/);
	});

	it('builds a standalone Markdown and JSON audit report', () => {
		const result = summarizeMigration({
			statements: [{ statement_index: 0, kind: 'DROP', classification: 'destructive', effect_classification: 'destructive' }],
			read: 0,
			write: 0,
			destructive: 1,
			ignored: 0
		});
		const markdown = migrationAuditMarkdown(result, '2026-12-23T00:00:00.000Z');
		expect(markdown).toContain('Risk: **DESTRUCTIVE**');
		expect(markdown).toContain('| 1 | DROP | destructive |');
		const json = JSON.parse(migrationAuditJson(result, '2026-12-23T00:00:00.000Z'));
		expect(json.kind).toBe('migration_safety_audit');
		expect(json.risk).toBe('destructive');
		expect(json.counts.total).toBe(1);
	});
});
