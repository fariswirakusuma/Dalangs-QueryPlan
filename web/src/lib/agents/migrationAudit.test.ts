import { describe, expect, it } from 'vitest';
import { summarizeMigration } from './migrationAudit';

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
});
