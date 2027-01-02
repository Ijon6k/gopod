<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import type { TopologyGraph, TopologyNode, TopologyEdge, SelectedItem } from './types';
	import { isNodeStopped } from './layout/matching';
	import { computeConnectedTrace, computeEdgeTrace } from './layout/trace';

	interface Props {
		graph: TopologyGraph;
		selectedItem: SelectedItem;
		onselect: (item: SelectedItem) => void;
		onzoomchange?: (zoomPercent: number) => void;
	}

	let { graph, selectedItem, onselect, onzoomchange }: Props = $props();

	let containerEl = $state<HTMLDivElement | null>(null);
	let canvasEl = $state<HTMLCanvasElement | null>(null);

	// Viewport transform (world -> screen: screen = world * zoom + pan)
	let panX = 40;
	let panY = 40;
	let zoom = 1;
	let width = 800;
	let height = 680;
	let dpr = 1;

	// Interaction state
	let selectedEdgeId = $state<string | null>(null);
	let hoveredNodeId: string | null = null;
	let hoveredEdgeId: string | null = null;
	let dragging = false;
	let dragMoved = false;
	let dragStartX = 0;
	let dragStartY = 0;
	let dragPanStartX = 0;
	let dragPanStartY = 0;

	// Animation loop (active ONLY while a node or cable is focused)
	let rafId: number | null = null;
	let dashOffset = 0;
	let lastGraphRef: TopologyGraph | null = null;

	// Clear cable focus when parent clears or changes node selection
	$effect(() => {
		if (selectedItem?.kind === 'node') {
			selectedEdgeId = null;
		}
	});

	interface Theme {
		bgCanvas: string;
		bgPanel: string;
		bgHeader: string;
		border: string;
		borderSubtle: string;
		textPrimary: string;
		textSecondary: string;
		textTertiary: string;
		accent: string;
		green: string;
		amber: string;
		red: string;
		blue: string;
	}

	function readTheme(): Theme {
		const cs = canvasEl ? getComputedStyle(canvasEl) : getComputedStyle(document.documentElement);
		const get = (name: string, fb: string) => cs.getPropertyValue(name).trim() || fb;
		return {
			bgCanvas: get('--bg-canvas', '#0b0c0f'),
			bgPanel: get('--bg-panel', '#14161b'),
			bgHeader: get('--bg-table-header', '#181b21'),
			border: get('--border', '#2a2f3a'),
			borderSubtle: get('--border-subtle', '#1f232c'),
			textPrimary: get('--text-primary', '#f4f4f5'),
			textSecondary: get('--text-secondary', '#a1a1aa'),
			textTertiary: get('--text-tertiary', '#71717a'),
			accent: get('--accent', '#6366f1'),
			green: get('--status-green', '#22c55e'),
			amber: get('--status-amber', '#f59e0b'),
			red: get('--status-red', '#ef4444'),
			blue: get('--status-blue', '#3b82f6')
		};
	}

	function statusColor(status: string | undefined, theme: Theme): string {
		const s = (status || '').toLowerCase();
		if (s === 'running' || s === 'healthy' || s === 'active') return theme.green;
		if (s === 'degraded' || s === 'unhealthy' || s === 'starting' || s === 'warning')
			return theme.amber;
		if (s === 'failed' || s === 'error' || s === 'exited' || s === 'stopped') return theme.red;
		return theme.textTertiary;
	}

	function edgeColor(kind: TopologyEdge['kind'], stopped: boolean, theme: Theme): string {
		if (stopped) return theme.textTertiary;
		if (kind === 'direct-port' || kind === 'storage') return theme.amber;
		if (kind === 'localhost-port' || kind === 'localhost') return theme.blue;
		return theme.accent;
	}

	// Build absolute world positions (children are relative to parentId)
	function buildAbsPositions(nodes: TopologyNode[]): Map<string, { x: number; y: number }> {
		const byId = new Map(nodes.map((n) => [n.id, n]));
		const abs = new Map<string, { x: number; y: number }>();
		const resolve = (n: TopologyNode): { x: number; y: number } => {
			const cached = abs.get(n.id);
			if (cached) return cached;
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
			const pos = { x, y };
			abs.set(n.id, pos);
			return pos;
		};
		for (const n of nodes) resolve(n);
		return abs;
	}

	interface CurvePts {
		x0: number;
		y0: number;
		cx1: number;
		cy1: number;
		cx2: number;
		cy2: number;
		x1: number;
		y1: number;
		mx: number;
		my: number;
	}

	function getEdgeCurve(
		e: TopologyEdge,
		nodeById: Map<string, TopologyNode>,
		abs: Map<string, { x: number; y: number }>
	): CurvePts | null {
		const src = nodeById.get(e.sourceId);
		const tgt = nodeById.get(e.targetId);
		const sp = abs.get(e.sourceId);
		const tp = abs.get(e.targetId);
		if (!src || !tgt || !sp || !tp) return null;

		let x0: number;
		let y0: number;
		let x1: number;
		let y1: number;
		let cx1: number;
		let cy1: number;
		let cx2: number;
		let cy2: number;

		if (e.kind === 'localhost') {
			x0 = sp.x + src.width / 2;
			y0 = sp.y;
			x1 = tp.x + tgt.width / 2;
			y1 = tp.y + tgt.height;
			const dy = Math.max(36, Math.abs(y0 - y1) * 0.5);
			cx1 = x0;
			cy1 = y0 - dy;
			cx2 = x1;
			cy2 = y1 + dy;
		} else if (e.sourceHandle === 'wan-bottom') {
			x0 = sp.x + src.width / 2;
			y0 = sp.y + src.height;
			x1 = tp.x;
			y1 = tp.y + tgt.height / 2;
			cx1 = x0;
			cy1 = y1;
			cx2 = x1 - 40;
			cy2 = y1;
		} else {
			x0 = sp.x + src.width;
			y0 = sp.y + src.height / 2;
			x1 = tp.x;
			y1 = tp.y + tgt.height / 2;
			const dx = Math.max(48, Math.abs(x1 - x0) * 0.45);
			cx1 = x0 + dx;
			cy1 = y0;
			cx2 = x1 - dx;
			cy2 = y1;
		}

		// Midpoint of cubic Bezier at t=0.5
		const mx = 0.125 * x0 + 0.375 * cx1 + 0.375 * cx2 + 0.125 * x1;
		const my = 0.125 * y0 + 0.375 * cy1 + 0.375 * cy2 + 0.125 * y1;
		return { x0, y0, cx1, cy1, cx2, cy2, x1, y1, mx, my };
	}

	function distToCurve(px: number, py: number, c: CurvePts): number {
		let best = Infinity;
		const steps = 20;
		for (let i = 0; i <= steps; i++) {
			const t = i / steps;
			const mt = 1 - t;
			const x =
				mt * mt * mt * c.x0 + 3 * mt * mt * t * c.cx1 + 3 * mt * t * t * c.cx2 + t * t * t * c.x1;
			const y =
				mt * mt * mt * c.y0 + 3 * mt * mt * t * c.cy1 + 3 * mt * t * t * c.cy2 + t * t * t * c.y1;
			const d = Math.hypot(px - x, py - y);
			if (d < best) best = d;
		}
		return best;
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

	function draw() {
		const canvas = canvasEl;
		if (!canvas) return;
		const ctx = canvas.getContext('2d');
		if (!ctx) return;

		const theme = readTheme();
		const currentGraph = graph;
		const nodeById = new Map(currentGraph.nodes.map((n) => [n.id, n]));
		const abs = buildAbsPositions(currentGraph.nodes);

		// Active focus trace (node or cable)
		const activeNodeId = selectedItem?.kind === 'node' ? selectedItem.item.id : null;
		const hasFocus = Boolean(activeNodeId || selectedEdgeId);
		const trace = selectedEdgeId
			? computeEdgeTrace(selectedEdgeId, currentGraph.edges, currentGraph.nodes)
			: computeConnectedTrace(activeNodeId, currentGraph.edges, currentGraph.nodes);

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

		// 1. Groups first
		for (const n of currentGraph.nodes) {
			if (!n.isGroup && n.type !== 'group') continue;
			const pos = abs.get(n.id);
			if (!pos) continue;
			const focused = !hasFocus || trace.nodeIds.has(n.id);
			const isSelected = activeNodeId === n.id;

			ctx.save();
			ctx.globalAlpha = focused ? 1 : 0.16;
			roundRect(ctx, pos.x, pos.y, n.width, n.height, 10);
			ctx.fillStyle = theme.bgHeader;
			ctx.globalAlpha = focused ? 0.45 : 0.08;
			ctx.fill();
			ctx.globalAlpha = focused ? 1 : 0.16;
			ctx.lineWidth = isSelected ? 2 : 1;
			ctx.strokeStyle = isSelected
				? theme.accent
				: hoveredNodeId === n.id
					? theme.textSecondary
					: theme.border;
			ctx.setLineDash(n.groupType === 'pod' ? [5, 4] : []);
			ctx.stroke();
			ctx.setLineDash([]);

			// Group header title
			ctx.fillStyle = theme.textPrimary;
			ctx.font = '600 12px ui-sans-serif, system-ui, sans-serif';
			ctx.fillText(truncateText(ctx, n.title, n.width - 70), pos.x + 12, pos.y + 20);
			if (n.subtitle) {
				ctx.fillStyle = theme.textTertiary;
				ctx.font = '500 10px ui-sans-serif, system-ui, sans-serif';
				ctx.fillText(truncateText(ctx, n.subtitle, n.width - 24), pos.x + 12, pos.y + 34);
			}
			// Status dot
			ctx.beginPath();
			ctx.arc(pos.x + n.width - 14, pos.y + 16, 3.5, 0, Math.PI * 2);
			ctx.fillStyle = statusColor(n.status, theme);
			ctx.fill();
			ctx.restore();
		}

		// 2. Edges (cables)
		for (const e of currentGraph.edges) {
			const c = getEdgeCurve(e, nodeById, abs);
			if (!c) continue;
			const src = nodeById.get(e.sourceId);
			const tgt = nodeById.get(e.targetId);
			const stopped = isNodeStopped(src?.status) || isNodeStopped(tgt?.status);
			const focused = !hasFocus || trace.edgeIds.has(e.id);
			const isHovered = hoveredEdgeId === e.id;
			const isEdgeSelected = selectedEdgeId === e.id;
			const col = edgeColor(e.kind, stopped, theme);

			ctx.save();
			ctx.globalAlpha = focused ? 1 : 0.14;
			ctx.beginPath();
			ctx.moveTo(c.x0, c.y0);
			ctx.bezierCurveTo(c.cx1, c.cy1, c.cx2, c.cy2, c.x1, c.y1);
			ctx.strokeStyle = col;
			ctx.lineWidth = isEdgeSelected ? 3 : hasFocus && focused ? 2.5 : isHovered ? 2.5 : 1.5;

			if (hasFocus && focused) {
				ctx.setLineDash([7, 5]);
				ctx.lineDashOffset = -dashOffset;
			} else if (e.dashed || stopped) {
				ctx.setLineDash([5, 5]);
			}
			ctx.stroke();
			ctx.setLineDash([]);

			// Arrowhead at target
			const angle = Math.atan2(c.y1 - c.cy2, c.x1 - c.cx2);
			const al = 7;
			ctx.beginPath();
			ctx.moveTo(c.x1, c.y1);
			ctx.lineTo(c.x1 - al * Math.cos(angle - 0.45), c.y1 - al * Math.sin(angle - 0.45));
			ctx.lineTo(c.x1 - al * Math.cos(angle + 0.45), c.y1 - al * Math.sin(angle + 0.45));
			ctx.closePath();
			ctx.fillStyle = col;
			ctx.fill();

			// Edge label pill (shown cleanly when zoomed in or focused)
			if (e.label && (zoom >= 0.65 || (hasFocus && focused) || isHovered)) {
				ctx.font = '500 10px ui-monospace, SFMono-Regular, monospace';
				const labelText = truncateText(ctx, e.label, 160);
				const tw = ctx.measureText(labelText).width;
				const pw = tw + 12;
				const ph = 18;
				roundRect(ctx, c.mx - pw / 2, c.my - ph / 2, pw, ph, 5);
				ctx.fillStyle = theme.bgPanel;
				ctx.fill();
				ctx.lineWidth = 1;
				ctx.strokeStyle = focused && hasFocus ? col : theme.border;
				ctx.stroke();
				ctx.fillStyle = focused && hasFocus ? theme.textPrimary : theme.textSecondary;
				ctx.textBaseline = 'middle';
				ctx.fillText(labelText, c.mx - tw / 2, c.my + 0.5);
				ctx.textBaseline = 'alphabetic';
			}
			ctx.restore();
		}

		// 3. Regular nodes on top
		for (const n of currentGraph.nodes) {
			if (n.isGroup || n.type === 'group') continue;
			const pos = abs.get(n.id);
			if (!pos) continue;
			const focused = !hasFocus || trace.nodeIds.has(n.id);
			const isSelected = activeNodeId === n.id;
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

			// Status dot
			ctx.beginPath();
			ctx.arc(pos.x + n.width - 13, pos.y + 16, 3.5, 0, Math.PI * 2);
			ctx.fillStyle = statusColor(n.status, theme);
			ctx.fill();

			// Title
			ctx.fillStyle = theme.textPrimary;
			ctx.font = '600 12px ui-sans-serif, system-ui, sans-serif';
			ctx.fillText(truncateText(ctx, n.title, n.width - 34), pos.x + 12, pos.y + 20);

			// Subtitle
			if (n.subtitle) {
				ctx.fillStyle = theme.textSecondary;
				ctx.font = '400 11px ui-sans-serif, system-ui, sans-serif';
				ctx.fillText(truncateText(ctx, n.subtitle, n.width - 24), pos.x + 12, pos.y + 38);
			}

			// Optional mono detail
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

	function syncAnimation() {
		const hasFocus = Boolean(selectedItem?.kind === 'node' || selectedEdgeId);
		if (hasFocus && rafId === null) {
			const tick = () => {
				dashOffset = (dashOffset + 0.6) % 24;
				draw();
				rafId = requestAnimationFrame(tick);
			};
			rafId = requestAnimationFrame(tick);
		} else if (!hasFocus && rafId !== null) {
			cancelAnimationFrame(rafId);
			rafId = null;
			draw();
		} else {
			draw();
		}
	}

	function emitZoom() {
		onzoomchange?.(Math.round(zoom * 100));
	}

	function clampZoom(z: number): number {
		return Math.min(2.2, Math.max(0.25, z));
	}

	export function zoomIn() {
		const next = clampZoom(zoom * 1.2);
		panX = width / 2 - ((width / 2 - panX) / zoom) * next;
		panY = height / 2 - ((height / 2 - panY) / zoom) * next;
		zoom = next;
		emitZoom();
		draw();
	}

	export function zoomOut() {
		const next = clampZoom(zoom / 1.2);
		panX = width / 2 - ((width / 2 - panX) / zoom) * next;
		panY = height / 2 - ((height / 2 - panY) / zoom) * next;
		zoom = next;
		emitZoom();
		draw();
	}

	export function resetZoom() {
		zoom = 1;
		panX = 40;
		panY = 40;
		emitZoom();
		draw();
	}

	export function fitView() {
		const b = graph.bounds;
		if (!b || b.width <= 0 || b.height <= 0) {
			resetZoom();
			return;
		}
		const pad = 48;
		const sx = (width - pad * 2) / b.width;
		const sy = (height - pad * 2) / b.height;
		zoom = clampZoom(Math.min(1.15, Math.min(sx, sy)));
		panX = (width - b.width * zoom) / 2 - b.minX * zoom;
		panY = (height - b.height * zoom) / 2 - b.minY * zoom;
		emitZoom();
		draw();
	}

	function screenToWorld(clientX: number, clientY: number): { x: number; y: number } {
		const rect = canvasEl!.getBoundingClientRect();
		return {
			x: (clientX - rect.left - panX) / zoom,
			y: (clientY - rect.top - panY) / zoom
		};
	}

	function hitTest(
		wx: number,
		wy: number
	): { node: TopologyNode | null; edge: TopologyEdge | null } {
		const nodeById = new Map(graph.nodes.map((n) => [n.id, n]));
		const abs = buildAbsPositions(graph.nodes);

		// 1. Check regular nodes first (reverse draw order)
		for (let i = graph.nodes.length - 1; i >= 0; i--) {
			const n = graph.nodes[i];
			if (n.isGroup || n.type === 'group') continue;
			const p = abs.get(n.id);
			if (!p) continue;
			if (wx >= p.x && wx <= p.x + n.width && wy >= p.y && wy <= p.y + n.height) {
				return { node: n, edge: null };
			}
		}

		// 2. Check cables (edges) via cubic Bezier distance <= 8 / zoom world units
		const threshold = 9 / zoom;
		let bestEdge: TopologyEdge | null = null;
		let bestDist = threshold;
		for (const e of graph.edges) {
			const c = getEdgeCurve(e, nodeById, abs);
			if (!c) continue;
			const d = distToCurve(wx, wy, c);
			if (d < bestDist) {
				bestDist = d;
				bestEdge = e;
			}
		}
		if (bestEdge) return { node: null, edge: bestEdge };

		// 3. Check group frames last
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

	function onPointerDown(ev: PointerEvent) {
		if (!canvasEl) return;
		dragging = true;
		dragMoved = false;
		dragStartX = ev.clientX;
		dragStartY = ev.clientY;
		dragPanStartX = panX;
		dragPanStartY = panY;
		canvasEl.setPointerCapture(ev.pointerId);
	}

	function onPointerMove(ev: PointerEvent) {
		if (!canvasEl) return;
		if (dragging) {
			const dx = ev.clientX - dragStartX;
			const dy = ev.clientY - dragStartY;
			if (Math.hypot(dx, dy) > 4) dragMoved = true;
			panX = dragPanStartX + dx;
			panY = dragPanStartY + dy;
			draw();
			return;
		}
		const { x, y } = screenToWorld(ev.clientX, ev.clientY);
		const hit = hitTest(x, y);
		const nextNode = hit.node?.id ?? null;
		const nextEdge = hit.edge?.id ?? null;
		if (nextNode !== hoveredNodeId || nextEdge !== hoveredEdgeId) {
			hoveredNodeId = nextNode;
			hoveredEdgeId = nextEdge;
			canvasEl.style.cursor = nextNode || nextEdge ? 'pointer' : 'grab';
			draw();
		}
	}

	function onPointerUp(ev: PointerEvent) {
		if (!canvasEl) return;
		if (canvasEl.hasPointerCapture(ev.pointerId)) {
			canvasEl.releasePointerCapture(ev.pointerId);
		}
		const wasMoved = dragMoved;
		dragging = false;
		if (wasMoved) return;

		const { x, y } = screenToWorld(ev.clientX, ev.clientY);
		const hit = hitTest(x, y);
		if (hit.node) {
			selectedEdgeId = null;
			onselect({ kind: 'node', item: hit.node });
		} else if (hit.edge) {
			selectedEdgeId = hit.edge.id === selectedEdgeId ? null : hit.edge.id;
			onselect(null);
		} else {
			selectedEdgeId = null;
			onselect(null);
		}
		syncAnimation();
	}

	function onWheel(ev: WheelEvent) {
		ev.preventDefault();
		if (!canvasEl) return;
		const rect = canvasEl.getBoundingClientRect();
		const mx = ev.clientX - rect.left;
		const my = ev.clientY - rect.top;
		const factor = ev.deltaY < 0 ? 1.12 : 1 / 1.12;
		const next = clampZoom(zoom * factor);
		panX = mx - ((mx - panX) / zoom) * next;
		panY = my - ((my - panY) / zoom) * next;
		zoom = next;
		emitZoom();
		draw();
	}

	function resize() {
		if (!containerEl || !canvasEl) return;
		const rect = containerEl.getBoundingClientRect();
		width = Math.max(300, rect.width);
		height = Math.max(400, rect.height);
		dpr = Math.min(2, window.devicePixelRatio || 1);
		canvasEl.width = Math.round(width * dpr);
		canvasEl.height = Math.round(height * dpr);
		draw();
	}

	onMount(() => {
		resize();
		fitView();
		const ro = new ResizeObserver(() => resize());
		if (containerEl) ro.observe(containerEl);
		return () => {
			ro.disconnect();
			if (rafId !== null) cancelAnimationFrame(rafId);
		};
	});

	$effect(() => {
		const g = graph;
		void selectedItem;
		void selectedEdgeId;
		untrack(() => {
			if (g !== lastGraphRef) {
				const prev = lastGraphRef;
				lastGraphRef = g;
				if (!prev || prev.viewKind !== g.viewKind) {
					fitView();
				}
			}
			syncAnimation();
		});
	});
</script>

<div
	bind:this={containerEl}
	class="relative h-full min-h-[680px] w-full flex-1 overflow-hidden rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-canvas)] transition-colors duration-200"
>
	<canvas
		bind:this={canvasEl}
		class="block h-full w-full touch-none select-none"
		style="cursor: grab;"
		onpointerdown={onPointerDown}
		onpointermove={onPointerMove}
		onpointerup={onPointerUp}
		onpointerleave={() => {
			hoveredNodeId = null;
			hoveredEdgeId = null;
			if (!dragging) draw();
		}}
		onwheel={onWheel}
		aria-label="Infrastructure topology canvas"
	></canvas>
</div>
