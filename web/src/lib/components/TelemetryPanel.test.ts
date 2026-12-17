import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import TelemetryPanel from './TelemetryPanel.svelte';

const row = (name: string, value: number) => ({
	definition: { name, unit: 'ms', emitted_by: 'runtime' as const, phase: 'agent_loop' },
	value
});

describe('TelemetryPanel', () => {
	it('renders the latency total and TTFT through formatDuration', () => {
		const { body } = render(TelemetryPanel, {
			props: { rows: [row('agent_loop_total_ms', 107_333.1), row('llm_ttft_ms', 1500)] }
		});
		// Header total is a human duration, never the raw millisecond figure.
		expect(body).toContain('title="agent_loop_total_ms">1m 47s</span>');
		expect(body).toContain('LLM TTFT');
		expect(body).toContain('1.5 s');
	});

	it('falls back to an em dash when no total was emitted', () => {
		const { body } = render(TelemetryPanel, { props: { rows: [] } });
		expect(body).not.toContain('LLM TTFT');
		expect(body).toContain('title="agent_loop_total_ms">—</span>');
	});

	it('shows an em dash for unmeasured MCP counts and 0 only when emitted', () => {
		const empty = render(TelemetryPanel, { props: { rows: [] } });
		expect(empty.body).toMatch(/<th[^>]*>MCP calls<\/th><td class="num[^"]*">—<\/td>/);
		expect(empty.body).toMatch(/<th[^>]*>Destructive blocked<\/th><td class="num[^"]*">—<\/td>/);

		const measured = render(TelemetryPanel, {
			props: {
				rows: [row('mcp_calls_count', 0), row('destructive_statements_blocked_count', 0)]
			}
		});
		expect(measured.body).toMatch(/<th[^>]*>MCP calls<\/th><td class="num[^"]*">0<\/td>/);
		expect(measured.body).toMatch(/<th[^>]*>Destructive blocked<\/th><td class="num[^"]*">0<\/td>/);
	});

	it('shows import counts with the same em dash rule and the receipt status verbatim', () => {
		const empty = render(TelemetryPanel, { props: { rows: [] } });
		expect(empty.body).toMatch(/<th[^>]*>Import files<\/th><td class="num[^"]*">—<\/td>/);
		expect(empty.body).toMatch(/<th[^>]*>Import databases<\/th><td class="num[^"]*">—<\/td>/);
		expect(empty.body).toMatch(/<th[^>]*>Export receipt<\/th><td class="num[^"]*">—<\/td>/);

		const measured = render(TelemetryPanel, {
			props: {
				rows: [
					row('catalog_import_files_count', 3),
					row('catalog_import_databases_count', 0),
					{
						definition: { name: 'export_receipt_status', unit: 'enum', emitted_by: 'ui' as const, phase: 'render' },
						value: 'unknown'
					}
				]
			}
		});
		expect(measured.body).toMatch(/<th[^>]*>Import files<\/th><td class="num[^"]*">3<\/td>/);
		expect(measured.body).toMatch(/<th[^>]*>Import databases<\/th><td class="num[^"]*">0<\/td>/);
		// Raw status, never translated into a pass/fail badge.
		expect(measured.body).toMatch(/<th[^>]*>Export receipt<\/th><td class="num[^"]*">unknown<\/td>/);
	});
});
