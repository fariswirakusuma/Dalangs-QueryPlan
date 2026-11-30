// Telemetry is contract-driven: the panel renders exactly what web/static/
// telemetry.json declares, in the declared order, with the value the emitter
// reported. Nothing is recomputed or renamed in the UI.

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
		const file = (await response.json()) as TelemetryFile;
		return new Telemetry(file.metrics ?? []);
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

	/** Plain object for the run log / telemetry export. */
	snapshot(): Record<string, MetricValue | null> {
		const out: Record<string, MetricValue | null> = {};
		for (const definition of this.#definitions) {
			out[definition.name] = this.#values.get(definition.name) ?? null;
		}
		return out;
	}
}
