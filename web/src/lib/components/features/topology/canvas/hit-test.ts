import type { TopologyEdge, TopologyGraph, TopologyNode } from '../types';
import { computeSmoothStepPath, distToPolyline, type Point } from './geometry';

export interface HitResult {
	node: TopologyNode | null;
	edge: TopologyEdge | null;
}

/**
 * Hit-tests the canvas in priority order:
 * 1. Regular nodes (topmost / reverse draw order)
 * 2. Orthogonal cables (distance <= 9 / zoom world units)
 * 3. Group container frames (reverse draw order)
 */
export function hitTestCanvas(
	wx: number,
	wy: number,
	graph: TopologyGraph,
	abs: Map<string, Point>,
	zoom: number
): HitResult {
	const nodeById = new Map(graph.nodes.map((n) => [n.id, n]));

	// 1. Regular nodes first
	for (let i = graph.nodes.length - 1; i >= 0; i--) {
		const n = graph.nodes[i];
		if (n.isGroup || n.type === 'group') continue;
		const p = abs.get(n.id);
		if (!p) continue;
		if (wx >= p.x && wx <= p.x + n.width && wy >= p.y && wy <= p.y + n.height) {
			return { node: n, edge: null };
		}
	}

	// 2. Smooth-step cables
	const threshold = 9 / zoom;
	let bestEdge: TopologyEdge | null = null;
	let bestDist = threshold;
	for (const e of graph.edges) {
		const path = computeSmoothStepPath(e, nodeById, abs);
		if (!path) continue;
		const d = distToPolyline(wx, wy, path.points);
		if (d < bestDist) {
			bestDist = d;
			bestEdge = e;
		}
	}
	if (bestEdge) return { node: null, edge: bestEdge };

	// 3. Group frames last
	for (let i = graph.nodes.length - 1; i >= 0; i--) {
		const n = graph.nodes[i];
		if (!n.isGroup && n.type !== 'group') continue;
		const p = abs.get(n.id);
		if (!p) continue;
		if (wx >= p.x && wx <= p.x + n.width && wy >= p.y && wy <= p.y + n.height) {
			return { node: n, edge: null };
		}
	}

	return { node: null, edge: null };
}
