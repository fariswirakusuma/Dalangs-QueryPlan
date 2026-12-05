// The five kinds the Wasm classifier emits; one shared map so no view invents
// its own vocabulary.
const BOTTLENECK_LABELS: Record<string, string> = {
	missing_index: 'MISSING INDEX',
	full_scan_optimal: 'FULL SCAN OPTIMAL',
	write_amplification_reject: 'WRITE AMPLIFICATION',
	non_sargable_predicate: 'NON-SARGABLE FILTER',
	none: 'NONE'
};

export function bottleneckLabel(kind: string): string {
	return BOTTLENECK_LABELS[kind] ?? (kind ? kind.toUpperCase() : '—');
}

/** Red only for a fixable access-path problem; teal when the scan is optimal. */
export function bottleneckTone(kind: string): 'bad' | 'warn' | 'ok' | 'neutral' {
	if (kind === 'missing_index' || kind === 'non_sargable_predicate') return 'bad';
	if (kind === 'write_amplification_reject') return 'warn';
	if (kind === 'full_scan_optimal' || kind === 'none') return 'ok';
	return 'neutral';
}

/**
 * Human duration: milliseconds are unreadable once a free-tier turn runs for
 * minutes, so switch units as the value grows instead of printing 185870.1 ms.
 */
export function formatDuration(ms: number): string {
	if (!Number.isFinite(ms) || ms < 0) return '—';
	if (ms < 1000) return `${ms.toFixed(1)} ms`;
	if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`;
	const totalSeconds = Math.round(ms / 1000);
	const minutes = Math.floor(totalSeconds / 60);
	const seconds = String(totalSeconds % 60).padStart(2, '0');
	if (minutes < 60) return `${minutes}m ${seconds}s`;
	const hours = Math.floor(minutes / 60);
	return `${hours}h ${String(minutes % 60).padStart(2, '0')}m`;
}
