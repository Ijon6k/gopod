import type { SelectedItem, TopologyGraph } from '../types';
import { isNodeStopped } from '../layout/matching';
import { computeConnectedTrace, computeEdgeTrace } from '../layout/trace';
import { computeSmoothStepPath, traceRoundedPolyline, type Point, type Viewport } from './geometry';
import { edgeColor, statusColor, type CanvasTheme } from './theme';

export interface RenderParams {
	graph: TopologyGraph;
	abs: Map<string, Point>;
	viewport: Viewport;
	width: number;
	height: number;
	dpr: number;
	theme: CanvasTheme;
	selectedItem: SelectedItem;
	selectedEdgeId: string | null;
	hoveredNodeId: string | null;
	hoveredEdgeId: string | null;
	draggingNodeId: string | null;
	dashOffset: number;
}

function roundRect(
	ctx: CanvasRenderingContext2D,
	x: number,
	y: number,
	w: number,
	h: number,
	r: number
) {
	const rr = Math.min(r, w / 2, h / 2);
	ctx.beginPath();
	ctx.moveTo(x + rr, y);
	ctx.arcTo(x + w, y, x + w, y + h, rr);
	ctx.arcTo(x + w, y + h, x, y + h, rr);
	ctx.arcTo(x, y + h, x, y, rr);
	ctx.arcTo(x, y, x + w, y, rr);
	ctx.closePath();
}

function truncateText(ctx: CanvasRenderingContext2D, text: string, maxW: number): string {
	if (!text || ctx.measureText(text).width <= maxW) return text;
	let s = text;
	while (s.length > 1 && ctx.measureText(s + '…').width > maxW) {
		s = s.slice(0, -1);
	}
	return s + '…';
}

export function renderTopologyCanvas(ctx: CanvasRenderingContext2D, params: RenderParams): void {
	const {
		graph,
		abs,
		viewport,
		width,
		height,
		dpr,
		theme,
		selectedItem,
		selectedEdgeId,
		hoveredNodeId,
		hoveredEdgeId,
		draggingNodeId,
		dashOffset
	} = params;
	const { panX, panY, zoom } = viewport;

	const nodeById = new Map(graph.nodes.map((n) => [n.id, n]));
	const activeNodeId = selectedItem?.kind === 'node' ? selectedItem.item.id : null;
	const hasFocus = Boolean(activeNodeId || selectedEdgeId);
	const trace = selectedEdgeId
		? computeEdgeTrace(selectedEdgeId, graph.edges, graph.nodes)
		: computeConnectedTrace(activeNodeId, graph.edges, graph.nodes);

	ctx.save();
	ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

	// Background
	ctx.fillStyle = theme.bgCanvas;
	ctx.fillRect(0, 0, width, height);

	// Subtle dot grid
	const gridStep = Math.max(16, 24 * zoom);
	if (gridStep >= 12) {
		const ox = ((panX % gridStep) + gridStep) % gridStep;
		const oy = ((panY % gridStep) + gridStep) % gridStep;
		ctx.fillStyle = theme.borderSubtle;
		for (let gx = ox; gx < width; gx += gridStep) {
			for (let gy = oy; gy < height; gy += gridStep) {
				ctx.fillRect(gx - 0.75, gy - 0.75, 1.5, 1.5);
			}
		}
	}

	ctx.translate(panX, panY);
	ctx.scale(zoom, zoom);

	// 1. Group frames
	for (const n of graph.nodes) {
		if (!n.isGroup && n.type !== 'group') continue;
		const pos = abs.get(n.id);
		if (!pos) continue;
		const focused = !hasFocus || trace.nodeIds.has(n.id);
		const isHighlighted = activeNodeId === n.id || draggingNodeId === n.id;

		ctx.save();
		roundRect(ctx, pos.x, pos.y, n.width, n.height, 10);
		ctx.fillStyle = theme.bgHeader;
		ctx.globalAlpha = focused ? 0.45 : 0.08;
		ctx.fill();
		ctx.globalAlpha = focused ? 1 : 0.16;
		ctx.lineWidth = isHighlighted ? 2 : 1;
		ctx.strokeStyle = isHighlighted
			? theme.accent
			: hoveredNodeId === n.id
				? theme.textSecondary
				: theme.border;
		ctx.setLineDash(n.groupType === 'pod' ? [5, 4] : []);
		ctx.stroke();
		ctx.setLineDash([]);

		ctx.fillStyle = theme.textPrimary;
		ctx.font = '600 12px ui-sans-serif, system-ui, sans-serif';
		ctx.fillText(truncateText(ctx, n.title, n.width - 70), pos.x + 12, pos.y + 20);
		if (n.subtitle) {
			ctx.fillStyle = theme.textTertiary;
			ctx.font = '500 10px ui-sans-serif, system-ui, sans-serif';
			ctx.fillText(truncateText(ctx, n.subtitle, n.width - 24), pos.x + 12, pos.y + 34);
		}
		ctx.beginPath();
		ctx.arc(pos.x + n.width - 14, pos.y + 16, 3.5, 0, Math.PI * 2);
		ctx.fillStyle = statusColor(n.status, theme);
		ctx.fill();
		ctx.restore();
	}

	// 2. Rounded orthogonal (smooth-step) cables
	for (const e of graph.edges) {
		const path = computeSmoothStepPath(e, nodeById, abs);
		if (!path) continue;
		const src = nodeById.get(e.sourceId);
		const tgt = nodeById.get(e.targetId);
		const stopped = isNodeStopped(src?.status) || isNodeStopped(tgt?.status);
		const focused = !hasFocus || trace.edgeIds.has(e.id);
		const isHovered = hoveredEdgeId === e.id;
		const isEdgeSelected = selectedEdgeId === e.id;
		const col = edgeColor(e.kind, stopped, theme);

		ctx.save();
		ctx.globalAlpha = focused ? 1 : 0.14;
		traceRoundedPolyline(ctx, path.points, 10);
		ctx.strokeStyle = col;
		ctx.lineWidth = isEdgeSelected ? 3 : hasFocus && focused ? 2.5 : isHovered ? 2.5 : 1.5;
		ctx.lineJoin = 'round';
		ctx.lineCap = 'round';

		if (hasFocus && focused) {
			ctx.setLineDash([7, 5]);
			ctx.lineDashOffset = -dashOffset;
		} else if (e.dashed || stopped) {
			ctx.setLineDash([5, 5]);
		}
		ctx.stroke();
		ctx.setLineDash([]);

		// Arrowhead
		const end = path.points[path.points.length - 1];
		const al = 7;
		ctx.beginPath();
		ctx.moveTo(end.x, end.y);
		ctx.lineTo(
			end.x - al * Math.cos(path.endAngle - 0.45),
			end.y - al * Math.sin(path.endAngle - 0.45)
		);
		ctx.lineTo(
			end.x - al * Math.cos(path.endAngle + 0.45),
			end.y - al * Math.sin(path.endAngle + 0.45)
		);
		ctx.closePath();
		ctx.fillStyle = col;
		ctx.fill();

		// Label pill
		if (e.label && (zoom >= 0.65 || (hasFocus && focused) || isHovered)) {
			ctx.font = '500 10px ui-monospace, SFMono-Regular, monospace';
			const labelText = truncateText(ctx, e.label, 160);
			const tw = ctx.measureText(labelText).width;
			const pw = tw + 12;
			const ph = 18;
			roundRect(ctx, path.midpoint.x - pw / 2, path.midpoint.y - ph / 2, pw, ph, 5);
			ctx.fillStyle = theme.bgPanel;
			ctx.fill();
			ctx.lineWidth = 1;
			ctx.strokeStyle = focused && hasFocus ? col : theme.border;
			ctx.stroke();
			ctx.fillStyle = focused && hasFocus ? theme.textPrimary : theme.textSecondary;
			ctx.textBaseline = 'middle';
			ctx.fillText(labelText, path.midpoint.x - tw / 2, path.midpoint.y + 0.5);
			ctx.textBaseline = 'alphabetic';
		}
		ctx.restore();
	}

	// 3. Regular node cards
	for (const n of graph.nodes) {
		if (n.isGroup || n.type === 'group') continue;
		const pos = abs.get(n.id);
		if (!pos) continue;
		const focused = !hasFocus || trace.nodeIds.has(n.id);
		const isSelected = activeNodeId === n.id || draggingNodeId === n.id;
		const isHovered = hoveredNodeId === n.id;

		ctx.save();
		ctx.globalAlpha = focused ? 1 : 0.16;

		roundRect(ctx, pos.x, pos.y, n.width, n.height, 8);
		ctx.fillStyle = theme.bgPanel;
		ctx.fill();
		ctx.lineWidth = isSelected ? 2 : hasFocus && focused ? 1.5 : 1;
		ctx.strokeStyle = isSelected
			? theme.accent
			: hasFocus && focused
				? theme.accent
				: isHovered
					? theme.textSecondary
					: theme.border;
		ctx.stroke();

		ctx.beginPath();
		ctx.arc(pos.x + n.width - 13, pos.y + 16, 3.5, 0, Math.PI * 2);
		ctx.fillStyle = statusColor(n.status, theme);
		ctx.fill();

		ctx.fillStyle = theme.textPrimary;
		ctx.font = '600 12px ui-sans-serif, system-ui, sans-serif';
		ctx.fillText(truncateText(ctx, n.title, n.width - 34), pos.x + 12, pos.y + 20);

		if (n.subtitle) {
			ctx.fillStyle = theme.textSecondary;
			ctx.font = '400 11px ui-sans-serif, system-ui, sans-serif';
			ctx.fillText(truncateText(ctx, n.subtitle, n.width - 24), pos.x + 12, pos.y + 38);
		}

		if (n.monoDetail && n.height >= 54) {
			ctx.fillStyle = theme.textTertiary;
			ctx.font = '500 10px ui-monospace, SFMono-Regular, monospace';
			ctx.fillText(
				truncateText(ctx, n.monoDetail, n.width - 24),
				pos.x + 12,
				pos.y + n.height - 10
			);
		}

		ctx.restore();
	}

	ctx.restore();
}
