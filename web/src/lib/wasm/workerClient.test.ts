import { describe, expect, it } from 'vitest';
import { WASM_RECYCLE_PAGES, shouldRecycleWorker } from './workerClient';

describe('wasm worker recycling', () => {
	it('recycles only above the high-water mark', () => {
		expect(shouldRecycleWorker(undefined)).toBe(false);
		expect(shouldRecycleWorker(12)).toBe(false);
		expect(shouldRecycleWorker(WASM_RECYCLE_PAGES)).toBe(false);
		expect(shouldRecycleWorker(WASM_RECYCLE_PAGES + 1)).toBe(true);
	});
});
