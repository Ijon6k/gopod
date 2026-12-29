import type { TopologyNode } from '../types';

export function computeBounds(nodes: TopologyNode[]) {
	let minX = Infinity;
	let minY = Infinity;
	let maxX = -Infinity;
	let maxY = -Infinity;

	for (const n of nodes) {
		if (n.parentId) continue;
		minX = Math.min(minX, n.x);
		minY = Math.min(minY, n.y);
		maxX = Math.max(maxX, n.x + n.width);
		maxY = Math.max(maxY, n.y + n.height);
	}

	if (minX === Infinity) {
		minX = 0;
		minY = 0;
		maxX = 1200;
		maxY = 800;
	}

	return {
		minX,
		minY,
		maxX,
		maxY,
		width: Math.max(800, maxX - minX),
		height: Math.max(600, maxY - minY)
	};
}
