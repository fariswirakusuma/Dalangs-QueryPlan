import { describe, expect, it } from 'vitest';
import {
	WASM_RECYCLE_BEFORE_PAGES,
	WASM_RECYCLE_PAGES,
	shouldRecycleBefore,
	shouldRecycleWorker
} from './workerClient';

describe('wasm worker recycling', () => {
	it('recycles only above the high-water mark', () => {
		expect(shouldRecycleWorker(undefined)).toBe(false);
		expect(shouldRecycleWorker(12)).toBe(false);
		expect(shouldRecycleWorker(WASM_RECYCLE_PAGES)).toBe(false);
		expect(shouldRecycleWorker(WASM_RECYCLE_PAGES + 1)).toBe(true);
	});

	it('recycles before a batch once memory reaches half the threshold', () => {
		expect(WASM_RECYCLE_BEFORE_PAGES).toBe(WASM_RECYCLE_PAGES / 2);
		expect(shouldRecycleBefore(undefined)).toBe(false);
		expect(shouldRecycleBefore(12)).toBe(false);
		expect(shouldRecycleBefore(WASM_RECYCLE_BEFORE_PAGES - 1)).toBe(false);
		expect(shouldRecycleBefore(WASM_RECYCLE_BEFORE_PAGES)).toBe(true);
	});
});
