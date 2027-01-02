<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import type { TopologyGraph, SelectedItem } from './types';
	import {
		buildAbsPositions,
		clampZoom,
		computeFitView,
		computePinchViewport,
		hitTestCanvas,
		readCanvasTheme,
		renderTopologyCanvas,
		screenToWorld,
		type Point,
		type Viewport
	} from './canvas';

	interface Props {
		graph: TopologyGraph;
		selectedItem: SelectedItem;
		onselect: (item: SelectedItem) => void;
		onzoomchange?: (zoomPercent: number) => void;
	}

	let { graph, selectedItem, onselect, onzoomchange }: Props = $props();

	let containerEl = $state<HTMLDivElement | null>(null);
	let canvasEl = $state<HTMLCanvasElement | null>(null);

	let viewport: Viewport = { panX: 40, panY: 40, zoom: 1 };
	let width = 800;
	let height = 680;
	let dpr = 1;

	// Per-node drag delta overrides (preserved across telemetry ticks, cleared on view change / resetZoom)
	const positionOverrides = new Map<string, Point>();

	// Selection / hover / drag / pinch state
	let selectedEdgeId = $state<string | null>(null);
	let hoveredNodeId: string | null = null;
	let hoveredEdgeId: string | null = null;
	const activePointers = new Map<number, Point>();
	let dragMode: 'none' | 'pan' | 'node' | 'pinch' = 'none';
	let dragPointerId: number | null = null;
	let dragNodeId: string | null = null;
	let dragMoved = false;
	let dragStartClient: Point = { x: 0, y: 0 };
	let dragStartPan: Point = { x: 0, y: 0 };
	let dragStartWorld: Point = { x: 0, y: 0 };
	let dragStartOverride: Point = { x: 0, y: 0 };
	let pinchStartViewport: Viewport = { panX: 40, panY: 40, zoom: 1 };
	let pinchStartMid: Point = { x: 0, y: 0 };
	let pinchStartDist = 0;

	// Animation loop (active ONLY while a node or cable is focused)
	let rafId: number | null = null;
	let dashOffset = 0;
	let lastGraphRef: TopologyGraph | null = null;
	let lastViewKind: TopologyGraph['viewKind'] | null = null;

	$effect(() => {
		if (selectedItem?.kind === 'node') {
			selectedEdgeId = null;
		}
	});

	function draw() {
		if (!canvasEl) return;
		const ctx = canvasEl.getContext('2d');
		if (!ctx) return;

		const abs = buildAbsPositions(graph.nodes, positionOverrides);
		renderTopologyCanvas(ctx, {
			graph,
			abs,
			viewport,
			width,
			height,
			dpr,
			theme: readCanvasTheme(canvasEl),
			selectedItem,
			selectedEdgeId,
			hoveredNodeId,
			hoveredEdgeId,
			draggingNodeId: dragMode === 'node' ? dragNodeId : null,
			dashOffset
		});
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
		onzoomchange?.(Math.round(viewport.zoom * 100));
	}

	export function zoomIn() {
		const next = clampZoom(viewport.zoom * 1.2);
		viewport = {
			zoom: next,
			panX: width / 2 - ((width / 2 - viewport.panX) / viewport.zoom) * next,
			panY: height / 2 - ((height / 2 - viewport.panY) / viewport.zoom) * next
		};
		emitZoom();
		draw();
	}

	export function zoomOut() {
		const next = clampZoom(viewport.zoom / 1.2);
		viewport = {
			zoom: next,
			panX: width / 2 - ((width / 2 - viewport.panX) / viewport.zoom) * next,
			panY: height / 2 - ((height / 2 - viewport.panY) / viewport.zoom) * next
		};
		emitZoom();
		draw();
	}

	export function resetZoom() {
		positionOverrides.clear();
		viewport = { panX: 40, panY: 40, zoom: 1 };
		emitZoom();
		draw();
	}

	export function fitView() {
		viewport = computeFitView(graph.bounds, width, height);
		emitZoom();
		draw();
	}

	function getPinchMetrics(rect: DOMRect): { mid: Point; dist: number } | null {
		if (activePointers.size < 2) return null;
		const iter = activePointers.values();
		const p1 = iter.next().value as Point;
		const p2 = iter.next().value as Point;
		return {
			mid: {
				x: (p1.x + p2.x) / 2 - rect.left,
				y: (p1.y + p2.y) / 2 - rect.top
			},
			dist: Math.hypot(p2.x - p1.x, p2.y - p1.y)
		};
	}

	function startPinch(rect: DOMRect) {
		const metrics = getPinchMetrics(rect);
		if (!metrics) return;
		dragMode = 'pinch';
		dragPointerId = null;
		dragNodeId = null;
		dragMoved = true;
		pinchStartViewport = { ...viewport };
		pinchStartMid = metrics.mid;
		pinchStartDist = metrics.dist;
	}

	function onPointerDown(ev: PointerEvent) {
		if (!canvasEl) return;
		const rect = canvasEl.getBoundingClientRect();
		activePointers.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });

		try {
			canvasEl.setPointerCapture(ev.pointerId);
		} catch {
			// Ignore capture failures for synthetic or transient touch pointers
		}

		if (activePointers.size === 2) {
			startPinch(rect);
			return;
		}
		if (activePointers.size > 2) {
			return;
		}

		const world = screenToWorld(ev.clientX, ev.clientY, rect, viewport);
		const abs = buildAbsPositions(graph.nodes, positionOverrides);
		const hit = hitTestCanvas(world.x, world.y, graph, abs, viewport.zoom);

		dragMoved = false;
		dragPointerId = ev.pointerId;
		dragStartClient = { x: ev.clientX, y: ev.clientY };

		if (hit.node) {
			dragMode = 'node';
			dragNodeId = hit.node.id;
			dragStartWorld = world;
			const cur = positionOverrides.get(hit.node.id);
			dragStartOverride = cur ? { ...cur } : { x: 0, y: 0 };
			canvasEl.style.cursor = 'grabbing';
		} else {
			dragMode = 'pan';
			dragNodeId = null;
			dragStartPan = { x: viewport.panX, y: viewport.panY };
			canvasEl.style.cursor = 'grabbing';
		}
	}

	function onPointerMove(ev: PointerEvent) {
		if (!canvasEl) return;
		if (activePointers.has(ev.pointerId)) {
			activePointers.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
		}
		const rect = canvasEl.getBoundingClientRect();

		if (dragMode === 'pinch') {
			const metrics = getPinchMetrics(rect);
			if (!metrics) return;
			viewport = computePinchViewport(
				pinchStartViewport,
				pinchStartMid,
				pinchStartDist,
				metrics.mid,
				metrics.dist
			);
			emitZoom();
			draw();
			return;
		}

		if (dragMode === 'node' && dragNodeId && ev.pointerId === dragPointerId) {
			const dxPx = ev.clientX - dragStartClient.x;
			const dyPx = ev.clientY - dragStartClient.y;
			if (Math.hypot(dxPx, dyPx) > 3) dragMoved = true;
			const world = screenToWorld(ev.clientX, ev.clientY, rect, viewport);
			positionOverrides.set(dragNodeId, {
				x: dragStartOverride.x + (world.x - dragStartWorld.x),
				y: dragStartOverride.y + (world.y - dragStartWorld.y)
			});
			draw();
			return;
		}

		if (dragMode === 'pan' && ev.pointerId === dragPointerId) {
			const dx = ev.clientX - dragStartClient.x;
			const dy = ev.clientY - dragStartClient.y;
			if (Math.hypot(dx, dy) > 4) dragMoved = true;
			viewport = {
				...viewport,
				panX: dragStartPan.x + dx,
				panY: dragStartPan.y + dy
			};
			draw();
			return;
		}

		if (ev.pointerType !== 'mouse' || dragMode !== 'none') return;

		const world = screenToWorld(ev.clientX, ev.clientY, rect, viewport);
		const abs = buildAbsPositions(graph.nodes, positionOverrides);
		const hit = hitTestCanvas(world.x, world.y, graph, abs, viewport.zoom);
		const nextNode = hit.node?.id ?? null;
		const nextEdge = hit.edge?.id ?? null;
		if (nextNode !== hoveredNodeId || nextEdge !== hoveredEdgeId) {
			hoveredNodeId = nextNode;
			hoveredEdgeId = nextEdge;
			canvasEl.style.cursor = nextNode ? 'grab' : nextEdge ? 'pointer' : 'grab';
			draw();
		}
	}

	function releasePointer(ev: PointerEvent, cancelled: boolean) {
		if (!canvasEl) return;
		activePointers.delete(ev.pointerId);
		if (canvasEl.hasPointerCapture(ev.pointerId)) {
			canvasEl.releasePointerCapture(ev.pointerId);
		}

		if (dragMode === 'pinch') {
			if (activePointers.size === 1) {
				const [remainingId, remainingPt] = activePointers.entries().next().value as [number, Point];
				dragMode = 'pan';
				dragPointerId = remainingId;
				dragNodeId = null;
				dragMoved = true;
				dragStartClient = { ...remainingPt };
				dragStartPan = { x: viewport.panX, y: viewport.panY };
			} else if (activePointers.size === 0) {
				dragMode = 'none';
				dragPointerId = null;
				dragNodeId = null;
				canvasEl.style.cursor = 'grab';
			}
			return;
		}

		if (ev.pointerId !== dragPointerId) {
			if (activePointers.size === 0) {
				dragMode = 'none';
				dragPointerId = null;
				dragNodeId = null;
				canvasEl.style.cursor = 'grab';
			}
			return;
		}

		const wasMoved = dragMoved;
		dragMode = 'none';
		dragPointerId = null;
		dragNodeId = null;
		canvasEl.style.cursor = hoveredNodeId || hoveredEdgeId ? 'pointer' : 'grab';

		if (cancelled || wasMoved) {
			draw();
			return;
		}

		const rect = canvasEl.getBoundingClientRect();
		const world = screenToWorld(ev.clientX, ev.clientY, rect, viewport);
		const abs = buildAbsPositions(graph.nodes, positionOverrides);
		const hit = hitTestCanvas(world.x, world.y, graph, abs, viewport.zoom);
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

	function onPointerUp(ev: PointerEvent) {
		releasePointer(ev, false);
	}

	function onPointerCancel(ev: PointerEvent) {
		releasePointer(ev, true);
	}

	function onWheel(ev: WheelEvent) {
		ev.preventDefault();
		if (!canvasEl) return;
		const rect = canvasEl.getBoundingClientRect();
		const mx = ev.clientX - rect.left;
		const my = ev.clientY - rect.top;
		const factor = ev.deltaY < 0 ? 1.12 : 1 / 1.12;
		const next = clampZoom(viewport.zoom * factor);
		viewport = {
			zoom: next,
			panX: mx - ((mx - viewport.panX) / viewport.zoom) * next,
			panY: my - ((my - viewport.panY) / viewport.zoom) * next
		};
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
				const viewChanged = lastViewKind !== null && lastViewKind !== g.viewKind;
				lastGraphRef = g;
				lastViewKind = g.viewKind;
				if (viewChanged) {
					positionOverrides.clear();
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
		onpointercancel={onPointerCancel}
		onpointerleave={() => {
			if (dragMode === 'none') {
				hoveredNodeId = null;
				hoveredEdgeId = null;
				draw();
			}
		}}
		onwheel={onWheel}
		aria-label="Infrastructure canvas"
	></canvas>
</div>
