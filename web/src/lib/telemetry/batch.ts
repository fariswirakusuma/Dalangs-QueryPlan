// Batch counters the Go module reports in rpc.Meta. They are copied straight
// from the response: the UI never counts statements or re-serializes a summary.

import type { MetricsSink } from '#lib/types/telemetry';
import type { WasmMeta } from '#lib/types/plan';

/** Records the analyzeBatch counters after one successful call. */
export function recordBatchMetrics(sink: MetricsSink, meta: WasmMeta): void {
	sink.record('batch_statements_count', meta.batch_statements_count);
	sink.record('plan_summary_bytes', meta.plan_summary_bytes);
}
