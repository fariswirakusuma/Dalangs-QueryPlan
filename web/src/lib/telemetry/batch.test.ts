import { describe, expect, it } from 'vitest';
import type { MetricValue, MetricsSink } from '#lib/types/telemetry';
import type { WasmMeta } from '#lib/types/plan';
import { recordBatchMetrics } from './batch';

function sink() {
	const values = new Map<string, MetricValue>();
	const recorder: MetricsSink = { record: (name, value) => void values.set(name, value) };
	return { values, recorder };
}

function meta(overrides: Partial<WasmMeta> = {}): WasmMeta {
	return {
		wasm_exec_duration_ms: 0,
		wasm_linear_memory_pages: 0,
		wasm_heap_alloc_bytes: 0,
		wasm_gc_pause_ms: 0,
		wasm_cold_boot_ms: 0,
		wasm_parse_lower_ms: 0,
		wasm_cost_solve_ms: 0,
		go_heap_inuse_bytes: 0,
		go_gc_cycles: 0,
		go_goroutines: 0,
		batch_statements_count: 0,
		plan_summary_bytes: 0,
		...overrides
	};
}

describe('recordBatchMetrics', () => {
	it('copies the counters the module emitted, including zero', () => {
		const { values, recorder } = sink();
		recordBatchMetrics(recorder, meta({ batch_statements_count: 0, plan_summary_bytes: 0 }));

		expect(values.get('batch_statements_count')).toBe(0);
		expect(values.get('plan_summary_bytes')).toBe(0);
	});

	it('records the response values verbatim rather than deriving them', () => {
		const { values, recorder } = sink();
		recordBatchMetrics(recorder, meta({ batch_statements_count: 7, plan_summary_bytes: 4096 }));

		expect(values.get('batch_statements_count')).toBe(7);
		expect(values.get('plan_summary_bytes')).toBe(4096);
	});
});
