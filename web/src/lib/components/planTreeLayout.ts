import type { PlanNode } from '#lib/types/plan';

export interface LayoutNode {
	node: PlanNode;
	x: number;
	y: number;
	w: number;
	h: number;
	children: LayoutNode[];
}

const NODE_WIDTH = 200;
const NODE_HEIGHT = 62;
const GAP_X = 24;
const GAP_Y = 36;

/** Measures and places each plan node once, without repeatedly shifting subtrees. */
export function layoutPlanTree(node: PlanNode): { root: LayoutNode; width: number } {
	const widths = new Map<PlanNode, number>();
	const childrenByNode = new Map<PlanNode, PlanNode[]>();

	function measure(current: PlanNode): number {
		const children = current.children ?? [];
		childrenByNode.set(current, children);
		const childWidth = children.reduce((total, child) => total + measure(child), 0);
		const width = children.length
			? Math.max(NODE_WIDTH, childWidth + GAP_X * (children.length - 1))
			: NODE_WIDTH;
		widths.set(current, width);
		return width;
	}

	const width = measure(node);

	function place(current: PlanNode, depth: number, offset: number): LayoutNode {
		const currentWidth = widths.get(current) ?? NODE_WIDTH;
		let childOffset = offset;
		const children = (childrenByNode.get(current) ?? []).map((child) => {
			const placed = place(child, depth + 1, childOffset);
			childOffset += widths.get(child) ?? NODE_WIDTH;
			childOffset += GAP_X;
			return placed;
		});

		return {
			node: current,
			x: offset + (currentWidth - NODE_WIDTH) / 2,
			y: depth * (NODE_HEIGHT + GAP_Y),
			w: NODE_WIDTH,
			h: NODE_HEIGHT,
			children
		};
	}

	return { root: place(node, 0, 0), width };
}
