import type { Container, Domain, Project, Service } from '$lib/types';
import type { TopologyEdge } from '../types';

export interface ConnectedTrace {
	nodeIds: Set<string>;
	edgeIds: Set<string>;
}

/**
 * Bidirectional BFS from a selected node across topology edges so the canvas
 * can keep the entire upstream/downstream path sharp and dim unrelated nodes.
 */
export function computeConnectedTrace(
	selectedNodeId: string | null,
	edges: Pick<TopologyEdge, 'id' | 'sourceId' | 'targetId'>[]
): ConnectedTrace {
	const nodeIds = new Set<string>();
	const edgeIds = new Set<string>();
	if (!selectedNodeId) return { nodeIds, edgeIds };

	const upstream = new Map<string, Pick<TopologyEdge, 'id' | 'sourceId' | 'targetId'>[]>();
	const downstream = new Map<string, Pick<TopologyEdge, 'id' | 'sourceId' | 'targetId'>[]>();

	for (const e of edges) {
		const out = downstream.get(e.sourceId);
		if (out) out.push(e);
		else downstream.set(e.sourceId, [e]);

		const inc = upstream.get(e.targetId);
		if (inc) inc.push(e);
		else upstream.set(e.targetId, [e]);
	}

	nodeIds.add(selectedNodeId);

	// Walk upstream (e.g. Container -> Caddy -> Domain)
	const upQueue = [selectedNodeId];
	const upVisited = new Set<string>([selectedNodeId]);
	while (upQueue.length > 0) {
		const cur = upQueue.shift()!;
		for (const e of upstream.get(cur) || []) {
			edgeIds.add(e.id);
			if (!upVisited.has(e.sourceId)) {
				upVisited.add(e.sourceId);
				nodeIds.add(e.sourceId);
				upQueue.push(e.sourceId);
			}
		}
	}

	// Walk downstream (e.g. Domain -> Caddy -> Target Container -> Volume)
	const downQueue = [selectedNodeId];
	const downVisited = new Set<string>([selectedNodeId]);
	while (downQueue.length > 0) {
		const cur = downQueue.shift()!;
		for (const e of downstream.get(cur) || []) {
			edgeIds.add(e.id);
			if (!downVisited.has(e.targetId)) {
				downVisited.add(e.targetId);
				nodeIds.add(e.targetId);
				downQueue.push(e.targetId);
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
