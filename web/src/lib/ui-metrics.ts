// Long-task meter for the UI. It measures what the main thread actually spent
// blocked, and reports the JS heap when the browser exposes it, without ever
// recomputing a number the emitters already produced.

import type { MetricsSink } from './telemetry';

type PerformanceWithMemory = Performance & { memory?: { usedJSHeapSize: number } };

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
