<script lang="ts">
	import {
		SvelteFlow,
		Background,
		BackgroundVariant,
		MiniMap,
		useSvelteFlow,
		MarkerType,
		Position,
		type Viewport,
		type Node as FlowNode,
		type Edge as FlowEdge
	} from '@xyflow/svelte';
	import { untrack } from 'svelte';
	import type { TopologyGraph, TopologyNode, SelectedItem } from './types';
	import { isNodeStopped } from './layout/matching';
	import { computeConnectedTrace } from './layout/trace';
	import TopologyFlowNode from './TopologyFlowNode.svelte';
	import TopologyGroupNode from './TopologyGroupNode.svelte';
	import TopologyFlowEdge from './TopologyFlowEdge.svelte';
	import { ui } from '$lib/stores/ui.svelte';

	interface Props {
		graph: TopologyGraph;
		selectedItem: SelectedItem;
		onselect: (item: SelectedItem) => void;
		onzoomchange?: (zoomPercent: number) => void;
	}

	let { graph, selectedItem, onselect, onzoomchange }: Props = $props();

	const {
		zoomIn: flowZoomIn,
		zoomOut: flowZoomOut,
		fitView: flowFitView,
		setZoom
	} = useSvelteFlow();

	let viewport = $state<Viewport>({ x: 0, y: 0, zoom: 1 });

	$effect(() => {
		onzoomchange?.(Math.round(viewport.zoom * 100));
	});

	export function zoomIn() {
		flowZoomIn({ duration: 250 });
	}

	export function zoomOut() {
		flowZoomOut({ duration: 250 });
	}

	export function fitView() {
		flowFitView({ padding: 0.16, maxZoom: 1.15, duration: 300 });
	}

	export function resetZoom() {
		setZoom(1, { duration: 250 });
	}

	const nodeTypes = {
		gopodNode: TopologyFlowNode,
		gopodGroup: TopologyGroupNode
	};

	const edgeTypes = {
		gopodEdge: TopologyFlowEdge
	};

	function edgeMarkerColor(kind: string | undefined, isStopped: boolean): string {
		if (isStopped) return 'var(--text-tertiary)';
		if (kind === 'direct-port' || kind === 'storage') return 'var(--status-amber)';
		if (kind === 'localhost-port' || kind === 'localhost') return 'var(--status-blue)';
		return 'var(--accent)';
	}

	// Flow State
	let flowNodes = $state<FlowNode[]>([]);
	let flowEdges = $state<FlowEdge[]>([]);
	let lastGraphRef: TopologyGraph | null = null;
	let lastViewKind: TopologyGraph['viewKind'] | null = null;

	$effect(() => {
		const currentGraph = graph;

		if (currentGraph !== lastGraphRef) {
			const prevViewKind = lastViewKind;
			const prevNodes = untrack(() => flowNodes);
			const prevPositions = new Map(prevNodes.map((n) => [n.id, n.position]));
			const sameViewRefresh =
				prevViewKind === currentGraph.viewKind &&
				prevPositions.size > 0 &&
				currentGraph.nodes.some((n) => prevPositions.has(n.id));

			lastGraphRef = currentGraph;
			lastViewKind = currentGraph.viewKind;

			const prevEdges = untrack(() => flowEdges);
			const prevNodeIds = new Set(prevNodes.map((n) => n.id));
			const prevEdgeIds = new Set(prevEdges.map((e) => e.id));
			const sameTopologyStructure =
				sameViewRefresh &&
				prevNodes.length === currentGraph.nodes.length &&
				prevEdges.length === currentGraph.edges.length &&
				currentGraph.nodes.every((n) => prevNodeIds.has(n.id)) &&
				currentGraph.edges.every((e) => prevEdgeIds.has(e.id));

			if (sameTopologyStructure) {
				// Update node/edge data in-place to prevent full SvelteFlow remount blink on telemetry ticks.
				const incomingNodeById = new Map(currentGraph.nodes.map((n) => [n.id, n]));
				for (const fn of prevNodes) {
					const next = incomingNodeById.get(fn.id);
					if (next) {
						fn.data = { node: next };
					}
				}
				for (const fe of prevEdges) {
					const targetNode = incomingNodeById.get(fe.target);
					const sourceNode = incomingNodeById.get(fe.source);
					const isStopped = isNodeStopped(targetNode?.status) || isNodeStopped(sourceNode?.status);
					const kind = (fe.data as { kind?: string } | undefined)?.kind;
					if ((fe.data as { isStopped?: boolean } | undefined)?.isStopped !== isStopped) {
						fe.data = { ...fe.data, dashed: isStopped, isStopped };
						if (fe.markerEnd && typeof fe.markerEnd === 'object') {
							fe.markerEnd = { ...fe.markerEnd, color: edgeMarkerColor(kind, isStopped) };
						}
					}
				}
				return;
			}

			// Parent groups MUST precede children in Svelte Flow's node list
			const sortedNodes = [...currentGraph.nodes].sort((a, b) => {
				if (a.isGroup && !b.isGroup) return -1;
				if (!a.isGroup && b.isGroup) return 1;
				return 0;
			});

			flowNodes = sortedNodes.map((n) => {
				const isGroup = n.isGroup || n.type === 'group';
				const preservedPos = sameViewRefresh ? prevPositions.get(n.id) : undefined;
				return {
					id: n.id,
					type: isGroup ? 'gopodGroup' : 'gopodNode',
					position: preservedPos ?? { x: n.x, y: n.y },
					data: { node: n },
					selected: selectedItem?.kind === 'node' && selectedItem.item.id === n.id,
					width: n.width,
					height: n.height,
					draggable: true,
					dragHandle: isGroup ? '.drag-handle' : undefined,
					zIndex: isGroup
						? selectedItem?.kind === 'node' && selectedItem.item.id === n.id
							? 3
							: 2
						: selectedItem?.kind === 'node' && selectedItem.item.id === n.id
							? 20
							: 10,
					...(n.parentId ? { parentId: n.parentId, extent: 'parent' as const } : {})
				};
			});

			const nodeById = new Map(currentGraph.nodes.map((n) => [n.id, n]));

			flowEdges = currentGraph.edges.map((e) => {
				const targetNode = nodeById.get(e.targetId);
				const sourceNode = nodeById.get(e.sourceId);
				const isStopped = isNodeStopped(targetNode?.status) || isNodeStopped(sourceNode?.status);

				const sourcePosition =
					e.kind === 'localhost'
						? Position.Top
						: e.sourceHandle === 'wan-bottom'
							? Position.Bottom
							: Position.Right;
				const targetPosition = e.kind === 'localhost' ? Position.Bottom : Position.Left;

				return {
					id: e.id,
					source: e.sourceId,
					target: e.targetId,
					sourceHandle: e.sourceHandle,
					targetHandle: e.targetHandle,
					type: 'gopodEdge',
					label: e.label,
					animated: false,
					zIndex: 0,
					sourcePosition,
					targetPosition,
					data: {
						kind: e.kind || 'workload',
						dashed: e.dashed || isStopped,
						isStopped
					},
					markerEnd: {
						type: MarkerType.ArrowClosed,
						width: 10,
						height: 10,
						color: edgeMarkerColor(e.kind, isStopped)
					}
				};
			});

			if (!sameViewRefresh) {
				setTimeout(() => {
					flowFitView({ padding: 0.16, maxZoom: 1.15, duration: 250 });
				}, 60);
			}
		}
	});

	// Sync selection + interactive focus-dim path trace cleanly without remounting SvelteFlow
	$effect(() => {
		const targetId = selectedItem?.kind === 'node' ? selectedItem.item.id : null;
		const currentEdges = graph.edges;
		const trace = computeConnectedTrace(targetId, currentEdges);

		untrack(() => {
			// If a group node is selected, keep its children sharp; if a child is selected,
			// keep its parent group sharp so SvelteFlow child opacity isn't accidentally dimmed.
			const activeGroupIds = new Set<string>();
			if (targetId) {
				for (const node of flowNodes) {
					const tn = node.data?.node as TopologyNode | undefined;
					if (!tn) continue;
					if (tn.parentId && trace.nodeIds.has(node.id)) {
						activeGroupIds.add(tn.parentId);
					}
					if (tn.parentId === targetId) {
						trace.nodeIds.add(node.id);
					}
				}
				for (const gid of activeGroupIds) {
					trace.nodeIds.add(gid);
				}
			}

			let nodesUpdated = false;
			for (const node of flowNodes) {
				const shouldBeSelected = node.id === targetId;
				const isDimmed = Boolean(targetId && !trace.nodeIds.has(node.id));
				const isHighlighted = Boolean(targetId && trace.nodeIds.has(node.id));
				const isGroup = node.type === 'gopodGroup';
				const nextZ = isGroup
					? shouldBeSelected
						? 3
						: 2
					: shouldBeSelected
						? 20
						: isHighlighted
							? 15
							: 10;

				const prevData = (node.data || {}) as Record<string, unknown>;
				if (
					node.selected !== shouldBeSelected ||
					node.zIndex !== nextZ ||
					prevData.dimmed !== isDimmed ||
					prevData.highlighted !== isHighlighted
				) {
					node.selected = shouldBeSelected;
					node.zIndex = nextZ;
					node.data = { ...prevData, dimmed: isDimmed, highlighted: isHighlighted };
					nodesUpdated = true;
				}
			}
			if (nodesUpdated) {
				flowNodes = [...flowNodes];
			}

			let edgesUpdated = false;
			for (const edge of flowEdges) {
				const isDimmed = Boolean(targetId && !trace.edgeIds.has(edge.id));
				const isHighlighted = Boolean(targetId && trace.edgeIds.has(edge.id));
				const prevData = (edge.data || {}) as Record<string, unknown>;
				if (prevData.dimmed !== isDimmed || prevData.highlighted !== isHighlighted) {
					edge.data = { ...prevData, dimmed: isDimmed, highlighted: isHighlighted };
					edgesUpdated = true;
				}
			}
			if (edgesUpdated) {
				flowEdges = [...flowEdges];
			}
		});
	});

	function handleNodeClick({ node }: { node: FlowNode }) {
		const topoNode = node.data?.node as TopologyNode | undefined;
		if (topoNode) {
			onselect({ kind: 'node', item: topoNode });
		}
	}

	function handlePaneClick() {
		onselect(null);
	}

	function getMiniMapNodeColor(node: FlowNode): string {
		const n = node.data?.node as TopologyNode | undefined;
		if (!n) return '#71717a';
		switch (n.type) {
			case 'domain':
			case 'internet':
				return '#7c5ce6';
			case 'proxy':
				return '#10b981';
			case 'service':
				return '#3b82f6';
			case 'container':
				return '#22c55e';
			case 'port':
			case 'volume':
				return '#f59e0b';
			case 'network':
				return '#a855f7';
			default:
				return '#71717a';
		}
	}
</script>

<div class="relative h-full w-full flex-1 overflow-hidden select-none">
	<SvelteFlow
		bind:nodes={flowNodes}
		bind:edges={flowEdges}
		bind:viewport
		{nodeTypes}
		{edgeTypes}
		forceColorMode={ui.theme}
		fitView
		fitViewOptions={{ padding: 0.16, maxZoom: 1.15 }}
		minZoom={0.2}
		maxZoom={2.5}
		zIndexMode="manual"
		elevateEdgesOnSelect={false}
		elevateNodesOnSelect={false}
		oninit={() => {
			setTimeout(() => flowFitView({ padding: 0.16, maxZoom: 1.15 }), 60);
		}}
		onnodeclick={handleNodeClick}
		onpaneclick={handlePaneClick}
		proOptions={{ hideAttribution: true }}
		class="h-full w-full bg-[var(--bg-canvas)]"
	>
		<Background
			variant={BackgroundVariant.Dots}
			gap={24}
			size={1.2}
			bgColor="var(--bg-canvas)"
			patternColor="var(--bg-canvas-dot)"
		/>

		<MiniMap
			position="bottom-right"
			nodeColor={getMiniMapNodeColor}
			nodeStrokeColor="transparent"
			maskColor="rgba(0, 0, 0, 0.55)"
			class="!rounded-[var(--radius-card)] !border !border-[var(--border)] !bg-[var(--bg-panel)] !shadow-xl"
		/>
	</SvelteFlow>
</div>
