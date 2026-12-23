// Human-readable migration audit summary built from the Go Wasm classifier.
// The UI never re-classifies SQL in TypeScript; this only shapes the engine's
// per-statement verdicts for non-DBA readers.

import type { ScriptSummary, ScriptStatement } from '#lib/types/plan';

export type MigrationRisk = 'safe' | 'caution' | 'destructive';

export interface MigrationFinding {
	index: number;
	kind: string;
	classification: 'read' | 'write' | 'destructive';
	risk?: string;
	label: string;
}

export interface MigrationAuditResult {
	risk: MigrationRisk;
	headline: string;
	summary: string[];
	counts: {
		total: number;
		read: number;
		write: number;
		destructive: number;
		ignored: number;
	};
	findings: MigrationFinding[];
}

function classificationOf(statement: ScriptStatement): 'read' | 'write' | 'destructive' {
	const value = statement.classification || statement.effect_classification;
	return value === 'read' || value === 'write' || value === 'destructive' ? value : 'destructive';
}

export function summarizeMigration(summary: ScriptSummary | undefined): MigrationAuditResult {
	const statements = summary?.statements ?? [];
	if (statements.length === 0) {
		throw new Error('the engine returned no statement classifications');
	}
	const findings: MigrationFinding[] = statements.map((statement, index) => {
		const classification = classificationOf(statement);
		const label =
			classification === 'destructive'
				? 'Destructive — do not run without review and a backup'
				: classification === 'write'
					? 'Changes data or schema — review before applying'
					: 'Read-only — safe to inspect';
		return {
			index: statement.statement_index ?? index,
			kind: statement.kind,
			classification,
			...(statement.risk ? { risk: statement.risk } : {}),
			label
		};
	});
	const destructive = findings.filter((finding) => finding.classification === 'destructive').length;
	const write = findings.filter((finding) => finding.classification === 'write').length;
	const read = findings.filter((finding) => finding.classification === 'read').length;
	const risk: MigrationRisk = destructive > 0 ? 'destructive' : write > 0 ? 'caution' : 'safe';
	const headline =
		risk === 'destructive'
			? 'This migration contains destructive statements. Review carefully before running it.'
			: risk === 'caution'
				? 'This migration changes data or schema, but no destructive statement was detected.'
				: 'No write or destructive statements were detected; this looks read-only.';
	const summaryLines = [
		`${findings.length} statement(s) analysed: ${read} read-only, ${write} write/schema change, ${destructive} destructive.`,
		...(summary?.ignored ? [`${summary.ignored} non-DDL statement(s) were ignored by the catalog importer.`] : []),
		'Nothing was executed. Classification came from the local Go Wasm engine.'
	];
	return {
		risk,
		headline,
		summary: summaryLines,
		counts: {
			total: findings.length,
			read,
			write,
			destructive,
			ignored: summary?.ignored ?? 0
		},
		findings
	};
}

export function migrationAuditMarkdown(result: MigrationAuditResult, generatedAt: string): string {
	return [
		'# Dalangs QueryPlan · Migration safety audit',
		'',
		`Generated: ${generatedAt}`,
		`Risk: **${result.risk.toUpperCase()}**`,
		'',
		result.headline,
		'',
		...result.summary.map((line) => `- ${line}`),
		'',
		'| # | Statement | Classification | Finding |',
		'| --- | --- | --- | --- |',
		...result.findings.map(
			(finding) =>
				`| ${finding.index + 1} | ${finding.kind} | ${finding.classification} | ${finding.label}${finding.risk ? ` (${finding.risk})` : ''} |`
		),
		''
	].join('\n');
}

export function migrationAuditJson(result: MigrationAuditResult, generatedAt: string): string {
	return JSON.stringify(
		{
			profile: 'worldwide-agentic-web-mvp/0.3',
			kind: 'migration_safety_audit',
			generated_at: generatedAt,
			...result
		},
		null,
		2
	);
}
