// ──────────────────────────────────────────────
// GOPOD Topology — Type Definitions
// ──────────────────────────────────────────────

import type { Status } from '$lib/types';

export type NodeType =
	| 'internet'
	| 'proxy'
	| 'domain'
	| 'port'
	| 'group'
	| 'service'
	| 'container'
	| 'volume'
	| 'network';

export type GroupType = 'compose' | 'pod' | 'quadlet' | 'project' | 'service';

export type TierTone = 'accent' | 'green' | 'blue' | 'amber';

export interface TopologyTierGuide {
	id: string;
	step: string;
	label: string;
	x: number;
	width: number;
	tone: TierTone;
}

export interface TopologyNode {
	id: string;
	type: NodeType;
	title: string;
	subtitle: string;
	status?: Status | 'active' | 'healthy' | 'unhealthy' | string;
	x: number;
	y: number;
	width: number;
	height: number;
	badge?: string;
	monoDetail?: string;
	projectId?: string;
	serviceId?: string;
	podId?: string;
	parentId?: string;
	isGroup?: boolean;
	groupType?: GroupType;
	icon?: string;
	raw?: any;
}

export interface TopologyEdge {
	id: string;
	sourceId: string;
	targetId: string;
	sourceHandle?: string;
	targetHandle?: string;
	sourceX?: number;
	sourceY?: number;
	targetX?: number;
	targetY?: number;
	path?: string;
	label?: string;
	routeDomainIds?: string[];
	routeHostnames?: string[];
	dashed?: boolean;
	kind?:
		| 'ingress'
		| 'direct-port'
		| 'localhost-port'
		| 'localhost'
		| 'database'
		| 'storage'
		| 'workload';
}

export interface TopologyGraph {
	viewKind: 'global' | 'project';
	tiers: TopologyTierGuide[];
	nodes: TopologyNode[];
	edges: TopologyEdge[];
	bounds: { minX: number; minY: number; maxX: number; maxY: number; width: number; height: number };
}

export type SelectedItem = { kind: 'node'; item: TopologyNode } | null;

export type ViewMode = 'global' | string; // 'global' or projectId
