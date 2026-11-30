// The telemetry contract: types mirroring web/static/telemetry.json, plus the
// recorder that enforces it.
//
// Two rules the recorder exists to keep:
//   - a metric name that telemetry.json does not declare is never reported;
//   - a value is recorded exactly as emitted, never recomputed by the panel.
//
// LongTaskMeter lives here too: it is the emitter for the two `ui` metrics, and
// it reports what the browser measured rather than an estimate.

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

export class Telemetry implements MetricsSink {
	#definitions: MetricDefinition[] = [];
	#values = new Map<string, MetricValue>();
	#unknown = new Set<string>();

	private constructor(definitions: MetricDefinition[]) {
		this.#definitions = definitions;
	}

	static async load(url = '/telemetry.json'): Promise<Telemetry> {
		const response = await fetch(url, { cache: 'no-store' });
		if (!response.ok) throw new Error(`telemetry.json: ${response.status}`);
		return Telemetry.fromFile((await response.json()) as TelemetryFile);
	}

	static fromFile(file: TelemetryFile): Telemetry {
		return new Telemetry(file.metrics ?? []);
	}

	get definitions(): MetricDefinition[] {
		return this.#definitions;
	}

	/** Names emitted without a matching declaration. Should stay empty. */
	get unknownMetrics(): string[] {
		return [...this.#unknown];
	}

	record(name: string, value: MetricValue): void {
		if (!this.#definitions.some((metric) => metric.name === name)) {
			this.#unknown.add(name);
			return;
		}
		this.#values.set(name, value);
	}

	value(name: string): MetricValue | undefined {
		return this.#values.get(name);
	}

	rows(): { definition: MetricDefinition; value: MetricValue | undefined }[] {
		return this.#definitions.map((definition) => ({ definition, value: this.#values.get(definition.name) }));
	}

	reset(): void {
		this.#values.clear();
	}

	/** Plain object for a run log or a telemetry export. */
	snapshot(): Record<string, MetricValue | null> {
		const out: Record<string, MetricValue | null> = {};
		for (const definition of this.#definitions) {
			out[definition.name] = this.#values.get(definition.name) ?? null;
		}
		return out;
	}
}

type PerformanceWithMemory = Performance & { memory?: { usedJSHeapSize: number } };

/** Emits main_thread_blocking_ms and js_heap_used_bytes for one run. */
export class LongTaskMeter {
	#total = 0;
	#observer: PerformanceObserver | null = null;

	start(): void {
		if (typeof PerformanceObserver === 'undefined') return;
		try {
			this.#observer = new PerformanceObserver((list) => {
				for (const entry of list.getEntries()) this.#total += entry.duration;
			});
			this.#observer.observe({ type: 'longtask' });
		} catch {
			// Not every browser exposes longtask; the metric stays unreported
			// rather than invented.
			this.#observer = null;
		}
	}

	stop(sink: MetricsSink): void {
		this.#observer?.disconnect();
		this.#observer = null;
		sink.record('main_thread_blocking_ms', Number(this.#total.toFixed(2)));
		this.#total = 0;

		const heap = (performance as PerformanceWithMemory).memory?.usedJSHeapSize;
		if (typeof heap === 'number') sink.record('js_heap_used_bytes', heap);
	}
}
