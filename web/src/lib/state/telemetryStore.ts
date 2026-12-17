// Telemetry recorder: the in-memory store behind the panel. It refuses to
// record a metric telemetry.json does not declare, so a typo shows up as an
// unknown name instead of a phantom row.

import type { MetricDefinition, MetricValue, MetricsSink, TelemetryFile } from '#lib/types/telemetry';

export class Telemetry implements MetricsSink {
	#definitions: MetricDefinition[] = [];
	#values = new Map<string, MetricValue>();
	#unknown = new Set<string>();

	private constructor(definitions: MetricDefinition[]) {
		this.#definitions = definitions;
	}

	static async load(url = '/telemetry.json'): Promise<Telemetry> {
	// no-cache revalidates online and still reaches the SW offline; no-store
	// makes Firefox bypass the Service Worker, which breaks the offline shell.
		const response = await fetch(url, { cache: 'no-cache' });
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
