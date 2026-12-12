import { describe, expect, it } from 'vitest';
import type { PlanNode } from '#lib/types/plan';
import { layoutPlanTree } from './planTreeLayout';

function node(children: PlanNode[] = []): PlanNode {
	return { op: 'HashJoin', relation: 'orders', rows: 1, pages: 1, cost: 1, children };
}

describe('layoutPlanTree', () => {
	it('preserves centered layout and child spacing', () => {
		const root = node([node(), node(), node()]);
		const layout = layoutPlanTree(root);

		expect(layout.width).toBe(648);
		expect(layout.root.x).toBe(224);
		expect(layout.root.children.map((child) => [child.x, child.y])).toEqual([
			[0, 98],
			[224, 98],
			[448, 98]
		]);
	});

	it('reads each child list once for a deep plan tree', () => {
		let childListReads = 0;
		let root: PlanNode = node();

		for (let depth = 1; depth < 128; depth++) {
			const child = root;
			const current: PlanNode = {
				op: 'NestedLoop',
				relation: 'orders',
				rows: 1,
				pages: 1,
				cost: 1
			};
			Object.defineProperty(current, 'children', {
				get: () => {
					childListReads++;
					return [child];
				}
			});
			root = current;
		}

		layoutPlanTree(root);

		expect(childListReads).toBe(127);
	});
});
