// Telemetry contract shapes: web/static/telemetry.json declares the metrics, and
// these interfaces are how the panel and the recorder read them.

export interface MetricDefinition {
	name: string;
	unit: string;
	emitted_by: 'wasm_worker' | 'runtime' | 'ui';
	phase: string;
}

export type MetricValue = number | string;

export interface MetricsSink {
	record(name: string, value: MetricValue): void;
}

export interface TelemetryFile {
	version: string;
	sampling: string;
	rules: Record<string, string>;
	metrics: MetricDefinition[];
}
