import type { Container, Domain, Project, Service } from '$lib/types';
import type { TopologyEdge, TopologyNode } from '../types';

export interface ConnectedTrace {
	nodeIds: Set<string>;
	edgeIds: Set<string>;
}

type TraceEdge = Pick<
	TopologyEdge,
	'id' | 'sourceId' | 'targetId' | 'label' | 'kind' | 'routeDomainIds' | 'routeHostnames'
>;
type TraceNode = Pick<TopologyNode, 'id' | 'type' | 'title' | 'parentId' | 'isGroup'>;

function normalizeDomId(raw: string): string {
	return raw
		.trim()
		.replace(/^domain-/, '')
		.replace(/^dom-/, '')
		.toLowerCase();
}

function isProxyHub(id: string, nodeById: Map<string, TraceNode>): boolean {
	const node = nodeById.get(id);
	if (node) return node.type === 'proxy';
	const lower = id.toLowerCase();
	return lower === 'caddy' || lower.includes('proxy') || lower.includes('caddy');
}

function hasStructuredRoute(e: TraceEdge): boolean {
	return Boolean(
		(e.routeDomainIds && e.routeDomainIds.length > 0) ||
		(e.routeHostnames && e.routeHostnames.length > 0)
	);
}

function edgeMatchesDomainHint(
	e: TraceEdge,
	domainIds: Set<string>,
	hostnames: Set<string>
): boolean {
	if (hasStructuredRoute(e)) {
		if (e.routeDomainIds?.some((id) => domainIds.has(normalizeDomId(id)))) {
			return true;
		}
		if (e.routeHostnames?.some((h) => hostnames.has(h.trim().toLowerCase()))) {
			return true;
		}
		return false;
	}

	// Fallback for legacy / global edges without structured route metadata
	const edgeLabel = (e.label || '').trim().toLowerCase();
	if (edgeLabel && hostnames.has(edgeLabel)) {
		return true;
	}
	for (const rawDomId of domainIds) {
		if (rawDomId && e.id.toLowerCase().includes(`-${rawDomId}-`)) {
			return true;
		}
	}
	const srcNorm = normalizeDomId(e.sourceId);
	if (srcNorm && domainIds.has(srcNorm)) {
		return true;
	}
	return false;
}

function addEdgeRouteHints(e: TraceEdge, domainIds: Set<string>, hostnames: Set<string>): void {
	if (e.routeDomainIds) {
		for (const id of e.routeDomainIds) {
			const norm = normalizeDomId(id);
			if (norm) domainIds.add(norm);
		}
	}
	if (e.routeHostnames) {
		for (const h of e.routeHostnames) {
			const norm = h.trim().toLowerCase();
			if (norm) hostnames.add(norm);
		}
	}
	if (!hasStructuredRoute(e) && e.label) {
		const norm = e.label.trim().toLowerCase();
		if (norm) hostnames.add(norm);
	}
}

/**
 * Bidirectional route trace from a selected node across topology edges.
 * Unlike a naive BFS, traversing a shared proxy hub (Caddy Ingress) stays
 * scoped to the matching domain route(s) instead of fanning out to unrelated services.
 */
export function computeConnectedTrace(
	selectedNodeId: string | null,
	edges: TraceEdge[],
	nodes: TraceNode[] = []
): ConnectedTrace {
	const nodeIds = new Set<string>();
	const edgeIds = new Set<string>();
	if (!selectedNodeId) return { nodeIds, edgeIds };

	const nodeById = new Map(nodes.map((n) => [n.id, n]));
	const upstream = new Map<string, TraceEdge[]>();
	const downstream = new Map<string, TraceEdge[]>();

	for (const e of edges) {
		const out = downstream.get(e.sourceId);
		if (out) out.push(e);
		else downstream.set(e.sourceId, [e]);

		const inc = upstream.get(e.targetId);
		if (inc) inc.push(e);
		else upstream.set(e.targetId, [e]);
	}

	const startNode = nodeById.get(selectedNodeId);
	const isDirectHubClick = isProxyHub(selectedNodeId, nodeById);

	nodeIds.add(selectedNodeId);
	if (startNode?.parentId) {
		nodeIds.add(startNode.parentId);
	}

	// Track domain route hints when walking from a domain node across a proxy hub.
	const seedDomainIds = new Set<string>();
	const seedHostnames = new Set<string>();
	if (startNode?.type === 'domain' || selectedNodeId.startsWith('dom')) {
		const norm = normalizeDomId(selectedNodeId);
		if (norm) seedDomainIds.add(norm);
		if (startNode?.title) seedHostnames.add(startNode.title.trim().toLowerCase());
	}

	// Walk downstream (Domain -> Caddy -> Target Container -> Volume)
	const downQueue: { id: string; domIds: Set<string>; hostnames: Set<string> }[] = [
		{ id: selectedNodeId, domIds: seedDomainIds, hostnames: seedHostnames }
	];
	const downVisited = new Set<string>([selectedNodeId]);
	while (downQueue.length > 0) {
		const cur = downQueue.shift()!;
		const hub = isProxyHub(cur.id, nodeById);
		for (const e of downstream.get(cur.id) || []) {
			if (hub && !isDirectHubClick && (cur.domIds.size > 0 || cur.hostnames.size > 0)) {
				if (!edgeMatchesDomainHint(e, cur.domIds, cur.hostnames)) {
					continue;
				}
			}
			edgeIds.add(e.id);
			if (!downVisited.has(e.targetId)) {
				downVisited.add(e.targetId);
				nodeIds.add(e.targetId);
				const tNode = nodeById.get(e.targetId);
				if (tNode?.parentId) nodeIds.add(tNode.parentId);
				const nextDomIds = new Set(cur.domIds);
				const nextHostnames = new Set(cur.hostnames);
				addEdgeRouteHints(e, nextDomIds, nextHostnames);
				downQueue.push({ id: e.targetId, domIds: nextDomIds, hostnames: nextHostnames });
			}
		}
	}

	// Walk upstream (Container -> Caddy -> Domain / Internet)
	const upQueue: {
		id: string;
		domIds: Set<string>;
		hostnames: Set<string>;
		viaEdgeId: string;
	}[] = [{ id: selectedNodeId, domIds: new Set(), hostnames: new Set(), viaEdgeId: '' }];
	const upVisited = new Set<string>([selectedNodeId]);
	while (upQueue.length > 0) {
		const cur = upQueue.shift()!;
		const hub = isProxyHub(cur.id, nodeById);
		for (const e of upstream.get(cur.id) || []) {
			if (
				hub &&
				!isDirectHubClick &&
				(cur.domIds.size > 0 || cur.hostnames.size > 0 || cur.viaEdgeId)
			) {
				const srcNode = nodeById.get(e.sourceId);
				const isInternet = srcNode?.type === 'internet' || e.sourceId.includes('internet');
				if (!isInternet) {
					const srcTitle = (srcNode?.title || '').trim().toLowerCase();
					const rawSrcId = normalizeDomId(e.sourceId);
					const matches =
						edgeMatchesDomainHint(e, cur.domIds, cur.hostnames) ||
						(srcTitle && cur.hostnames.has(srcTitle)) ||
						(rawSrcId && cur.viaEdgeId.toLowerCase().includes(`-${rawSrcId}-`));
					if (!matches) continue;
				}
			}
			edgeIds.add(e.id);
			if (!upVisited.has(e.sourceId)) {
				upVisited.add(e.sourceId);
				nodeIds.add(e.sourceId);
				const sNode = nodeById.get(e.sourceId);
				if (sNode?.parentId) nodeIds.add(sNode.parentId);
				const nextDomIds = new Set(cur.domIds);
				const nextHostnames = new Set(cur.hostnames);
				addEdgeRouteHints(e, nextDomIds, nextHostnames);
				upQueue.push({
					id: e.sourceId,
					domIds: nextDomIds,
					hostnames: nextHostnames,
					viaEdgeId: e.id || cur.viaEdgeId
				});
			}
		}
	}

	return { nodeIds, edgeIds };
}

/**
 * Traces the focused route for a directly clicked cable (edge), keeping only
 * that cable and its matching upstream/downstream path(s) highlighted.
 */
export function computeEdgeTrace(
	selectedEdgeId: string | null,
	edges: TraceEdge[],
	nodes: TraceNode[] = []
): ConnectedTrace {
	const nodeIds = new Set<string>();
	const edgeIds = new Set<string>();
	if (!selectedEdgeId) return { nodeIds, edgeIds };

	const edge = edges.find((e) => e.id === selectedEdgeId);
	if (!edge) return { nodeIds, edgeIds };

	const nodeById = new Map(nodes.map((n) => [n.id, n]));
	edgeIds.add(edge.id);
	nodeIds.add(edge.sourceId);
	nodeIds.add(edge.targetId);

	const srcNode = nodeById.get(edge.sourceId);
	const tgtNode = nodeById.get(edge.targetId);
	if (srcNode?.parentId) nodeIds.add(srcNode.parentId);
	if (tgtNode?.parentId) nodeIds.add(tgtNode.parentId);

	// Anchor route scoping using structured edge metadata (handles merged multi-domain cables cleanly).
	const anchorDomIds = new Set<string>();
	const anchorHostnames = new Set<string>();
	addEdgeRouteHints(edge, anchorDomIds, anchorHostnames);
	if (srcNode?.type === 'domain' || edge.sourceId.startsWith('dom')) {
		const norm = normalizeDomId(edge.sourceId);
		if (norm) anchorDomIds.add(norm);
		if (srcNode?.title) anchorHostnames.add(srcNode.title.trim().toLowerCase());
	}

	const downstream = new Map<string, TraceEdge[]>();
	const upstream = new Map<string, TraceEdge[]>();
	for (const e of edges) {
		const out = downstream.get(e.sourceId);
		if (out) out.push(e);
		else downstream.set(e.sourceId, [e]);
		const inc = upstream.get(e.targetId);
		if (inc) inc.push(e);
		else upstream.set(e.targetId, [e]);
	}

	// Continue downstream from target
	const downQ = [edge.targetId];
	const downSeen = new Set<string>([edge.sourceId, edge.targetId]);
	while (downQ.length > 0) {
		const cur = downQ.shift()!;
		const hub = isProxyHub(cur, nodeById);
		for (const e of downstream.get(cur) || []) {
			if (hub && (anchorDomIds.size > 0 || anchorHostnames.size > 0)) {
				if (!edgeMatchesDomainHint(e, anchorDomIds, anchorHostnames)) continue;
			}
			edgeIds.add(e.id);
			if (!downSeen.has(e.targetId)) {
				downSeen.add(e.targetId);
				nodeIds.add(e.targetId);
				const t = nodeById.get(e.targetId);
				if (t?.parentId) nodeIds.add(t.parentId);
				downQ.push(e.targetId);
			}
		}
	}

	// Continue upstream from source
	const upQ = [edge.sourceId];
	const upSeen = new Set<string>([edge.sourceId, edge.targetId]);
	while (upQ.length > 0) {
		const cur = upQ.shift()!;
		const hub = isProxyHub(cur, nodeById);
		for (const e of upstream.get(cur) || []) {
			if (hub && (anchorDomIds.size > 0 || anchorHostnames.size > 0 || edge.id)) {
				const s = nodeById.get(e.sourceId);
				const isInternet = s?.type === 'internet' || e.sourceId.includes('internet');
				if (!isInternet) {
					const rawSrcId = normalizeDomId(e.sourceId);
					const matches =
						edgeMatchesDomainHint(e, anchorDomIds, anchorHostnames) ||
						(s?.title && anchorHostnames.has(s.title.trim().toLowerCase())) ||
						(rawSrcId && edge.id.toLowerCase().includes(`-${rawSrcId}-`));
					if (!matches) continue;
				}
			}
			edgeIds.add(e.id);
			if (!upSeen.has(e.sourceId)) {
				upSeen.add(e.sourceId);
				nodeIds.add(e.sourceId);
				const s = nodeById.get(e.sourceId);
				if (s?.parentId) nodeIds.add(s.parentId);
				upQ.push(e.sourceId);
			}
		}
	}

	return { nodeIds, edgeIds };
}

export interface DomainRouteTrace {
	project: Project | null;
	service: Service | null;
	targetContainer: Container | null;
	targetLabel: string;
	containerPort: number;
	liveStatus: string;
}

/**
 * Resolves the full Project -> Service -> Target Container :Port chain for a domain
 * so the inspector sidebar can render a traceable navigation path.
 */
export function resolveDomainTrace(
	domain: Partial<Domain> | null | undefined,
	projects: Project[],
	services: Service[],
	containers: Container[]
): DomainRouteTrace {
	const service = domain?.serviceId
		? services.find((s) => s.id === domain.serviceId) || null
		: null;
	const projectId = domain?.projectId || service?.projectId;
	const project = projectId ? projects.find((p) => p.id === projectId) || null : null;

	let targetContainer: Container | null = null;
	const wanted = (domain?.targetContainer || '').trim().toLowerCase();

	if (wanted) {
		const pool = service
			? containers.filter(
					(c) =>
						c.serviceId === service.id ||
						c.labels?.['io.gopod.service'] === service.id ||
						c.labels?.['com.docker.compose.project'] === service.id ||
						c.labels?.['io.podman.compose.project'] === service.id
				)
			: containers;
		targetContainer =
			pool.find((c) => c.name.toLowerCase() === wanted) ||
			pool.find(
				(c) =>
					(c.labels?.['com.docker.compose.service'] || '').toLowerCase() === wanted ||
					(c.labels?.['io.podman.compose.service'] || '').toLowerCase() === wanted
			) ||
			pool.find((c) => {
				const n = c.name.toLowerCase();
				return n.endsWith(`-${wanted}-1`) || n.endsWith(`_${wanted}_1`) || n.endsWith(`-${wanted}`);
			}) ||
			null;
	}

	if (!targetContainer && service) {
		targetContainer =
			containers.find(
				(c) =>
					c.serviceId === service.id ||
					c.labels?.['io.gopod.service'] === service.id ||
					c.labels?.['com.docker.compose.project'] === service.id
			) || null;
	}

	const targetLabel =
		targetContainer?.name || domain?.targetContainer || service?.name || 'Unknown upstream';
	const containerPort = domain?.containerPort || domain?.proxyPort || service?.port || 80;
	const liveStatus = targetContainer?.status || service?.status || 'unknown';

	return {
		project,
		service,
		targetContainer,
		targetLabel,
		containerPort,
		liveStatus
	};
}
