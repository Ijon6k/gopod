import type { TopologyEdge, TopologyGraph, TopologyNode } from '../types';

export interface Point {
	x: number;
	y: number;
}

export interface Viewport {
	panX: number;
	panY: number;
	zoom: number;
}

export interface OrthogonalPath {
	points: Point[];
	midpoint: Point;
	endAngle: number;
}

export function clampZoom(z: number): number {
	return Math.min(2.2, Math.max(0.25, z));
}

/**
 * Computes the next viewport during a two-finger pinch gesture so the world point
 * under the initial pinch midpoint tracks the current midpoint while scaling.
 */
export function computePinchViewport(
	startViewport: Viewport,
	startMid: Point,
	startDist: number,
	curMid: Point,
	curDist: number
): Viewport {
	if (startDist < 1 || curDist < 1) {
		return startViewport;
	}
	const zoom = clampZoom(startViewport.zoom * (curDist / startDist));
	const worldX = (startMid.x - startViewport.panX) / startViewport.zoom;
	const worldY = (startMid.y - startViewport.panY) / startViewport.zoom;
	return {
		zoom,
		panX: curMid.x - worldX * zoom,
		panY: curMid.y - worldY * zoom
	};
}

export function screenToWorld(
	clientX: number,
	clientY: number,
	rect: Pick<DOMRect, 'left' | 'top'>,
	viewport: Viewport
): Point {
	return {
		x: (clientX - rect.left - viewport.panX) / viewport.zoom,
		y: (clientY - rect.top - viewport.panY) / viewport.zoom
	};
}

export function computeFitView(
	bounds: TopologyGraph['bounds'] | undefined,
	width: number,
	height: number,
	pad = 48
): Viewport {
	if (!bounds || bounds.width <= 0 || bounds.height <= 0) {
		return { panX: 40, panY: 40, zoom: 1 };
	}
	const sx = (width - pad * 2) / bounds.width;
	const sy = (height - pad * 2) / bounds.height;
	const zoom = clampZoom(Math.min(1.15, Math.min(sx, sy)));
	return {
		zoom,
		panX: (width - bounds.width * zoom) / 2 - bounds.minX * zoom,
		panY: (height - bounds.height * zoom) / 2 - bounds.minY * zoom
	};
}

/**
 * Resolves absolute world positions for all nodes.
 * - If a group has a drag delta override, all its children move with it automatically.
 * - If a child node has an override, that override represents its world position delta
 *   added on top of its parent's resolved position so dragging either stays consistent.
 */
export function buildAbsPositions(
	nodes: TopologyNode[],
	overrides?: Map<string, Point>
): Map<string, Point> {
	const byId = new Map(nodes.map((n) => [n.id, n]));
	const abs = new Map<string, Point>();

	const resolve = (n: TopologyNode): Point => {
		const cached = abs.get(n.id);
		if (cached) return cached;

		const ov = overrides?.get(n.id);
		let x = n.x;
		let y = n.y;
		if (n.parentId) {
			const p = byId.get(n.parentId);
			if (p) {
				const pp = resolve(p);
				x += pp.x;
				y += pp.y;
			}
		}
		if (ov) {
			x += ov.x;
			y += ov.y;
		}
		const pos = { x, y };
		abs.set(n.id, pos);
		return pos;
	};

	for (const n of nodes) resolve(n);
	return abs;
}

function longestSegmentMidpoint(points: Point[]): Point {
	if (points.length === 0) return { x: 0, y: 0 };
	if (points.length === 1) return points[0];

	let bestLen = -1;
	let bestMid: Point = points[0];
	for (let i = 0; i < points.length - 1; i++) {
		const a = points[i];
		const b = points[i + 1];
		const len = Math.hypot(b.x - a.x, b.y - a.y);
		if (len > bestLen) {
			bestLen = len;
			bestMid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
		}
	}
	return bestMid;
}

/**
 * Computes clean orthogonal smooth-step polyline points between source & target nodes.
 */
export function computeSmoothStepPath(
	edge: TopologyEdge,
	nodeById: Map<string, TopologyNode>,
	abs: Map<string, Point>
): OrthogonalPath | null {
	const src = nodeById.get(edge.sourceId);
	const tgt = nodeById.get(edge.targetId);
	const sp = abs.get(edge.sourceId);
	const tp = abs.get(edge.targetId);
	if (!src || !tgt || !sp || !tp) return null;

	let points: Point[];

	if (edge.kind === 'localhost') {
		const p0 = { x: sp.x + src.width / 2, y: sp.y };
		const p3 = { x: tp.x + tgt.width / 2, y: tp.y + tgt.height };
		const midY = (p0.y + p3.y) / 2;
		points = [p0, { x: p0.x, y: midY }, { x: p3.x, y: midY }, p3];
	} else if (edge.sourceHandle === 'wan-bottom') {
		const p0 = { x: sp.x + src.width / 2, y: sp.y + src.height };
		const p2 = { x: tp.x, y: tp.y + tgt.height / 2 };
		points = [p0, { x: p0.x, y: p2.y }, p2];
	} else {
		const p0 = { x: sp.x + src.width, y: sp.y + src.height / 2 };
		const pEnd = { x: tp.x, y: tp.y + tgt.height / 2 };
		const stub = 24;
		if (pEnd.x >= p0.x + stub * 2) {
			const midX = (p0.x + pEnd.x) / 2;
			points = [p0, { x: midX, y: p0.y }, { x: midX, y: pEnd.y }, pEnd];
		} else {
			// Detour around when target sits left of or very close to source
			const midY =
				p0.y <= pEnd.y
					? Math.max(sp.y + src.height, tp.y + tgt.height) + 28
					: Math.min(sp.y, tp.y) - 28;
			points = [
				p0,
				{ x: p0.x + stub, y: p0.y },
				{ x: p0.x + stub, y: midY },
				{ x: pEnd.x - stub, y: midY },
				{ x: pEnd.x - stub, y: pEnd.y },
				pEnd
			];
		}
	}

	const last = points[points.length - 1];
	const prev = points[points.length - 2] ?? points[0];
	const endAngle = Math.atan2(last.y - prev.y, last.x - prev.x);

	return {
		points,
		midpoint: longestSegmentMidpoint(points),
		endAngle
	};
}

/**
 * Draws a polyline with smooth rounded corners using arcTo (clamping radius to half
 * the shortest adjacent segment length so tight bends never artifact).
 */
export function traceRoundedPolyline(
	ctx: CanvasRenderingContext2D,
	points: Point[],
	radius = 10
): void {
	if (points.length === 0) return;
	ctx.beginPath();
	ctx.moveTo(points[0].x, points[0].y);
	if (points.length === 2) {
		ctx.lineTo(points[1].x, points[1].y);
		return;
	}
	for (let i = 1; i < points.length - 1; i++) {
		const prev = points[i - 1];
		const cur = points[i];
		const next = points[i + 1];
		const len1 = Math.hypot(cur.x - prev.x, cur.y - prev.y);
		const len2 = Math.hypot(next.x - cur.x, next.y - cur.y);
		const r = Math.min(radius, len1 / 2, len2 / 2);
		if (r <= 0.5) {
			ctx.lineTo(cur.x, cur.y);
		} else {
			ctx.arcTo(cur.x, cur.y, next.x, next.y, r);
		}
	}
	const last = points[points.length - 1];
	ctx.lineTo(last.x, last.y);
}

function distToSegment(px: number, py: number, a: Point, b: Point): number {
	const dx = b.x - a.x;
	const dy = b.y - a.y;
	const lenSq = dx * dx + dy * dy;
	if (lenSq === 0) return Math.hypot(px - a.x, py - a.y);
	const t = Math.max(0, Math.min(1, ((px - a.x) * dx + (py - a.y) * dy) / lenSq));
	return Math.hypot(px - (a.x + t * dx), py - (a.y + t * dy));
}

export function distToPolyline(px: number, py: number, points: Point[]): number {
	let best = Infinity;
	for (let i = 0; i < points.length - 1; i++) {
		const d = distToSegment(px, py, points[i], points[i + 1]);
		if (d < best) best = d;
	}
	return best;
}
