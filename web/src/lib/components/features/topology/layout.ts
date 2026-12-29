// ──────────────────────────────────────────────
// GOPOD Topology — Deterministic Layout Engine Facade
// ──────────────────────────────────────────────

import type { Project, Service, Container, Pod, Domain, Volume, Network, Server } from '$lib/types';
import type { TopologyGraph } from './types';
import { computeGlobalLayout } from './layout/global';
import { computeProjectFocusLayout } from './layout/project';

export { NODE_WIDTH, NODE_HEIGHT, COMPACT_NODE_HEIGHT } from './layout/constants';
export { computeBounds } from './layout/path';
export { parseContainerPorts } from './layout/ports';
export { computeGlobalLayout } from './layout/global';
export { computeProjectFocusLayout } from './layout/project';

export interface LayoutInput {
	projects: Project[];
	services: Service[];
	containers: Container[];
	pods: Pod[];
	domains: Domain[];
	volumes: Volume[];
	networks: Network[];
	server: Server;
	viewMode: string; // 'global' or projectId
}

/**
 * Produces a structural fingerprint so telemetry ticks (CPU/RAM) don't rebuild the
 * graph while genuine infrastructure changes (status, ports, domains, TLS, volumes) do.
 */
export function computeTopologyStructureKey({
	projects,
	services,
	containers,
	pods,
	domains,
	volumes,
	server,
	viewMode
}: Omit<LayoutInput, 'networks'>): string {
	const s1 = projects.map((p) => `${p.id}:${p.name}:${p.status}`).join(';');
	const s2 = services
		.map(
			(s) =>
				`${s.id}:${s.type}:${s.status}:${s.name}:${s.port || ''}:${s.hostPort || ''}:${s.hostIp || ''}:${s.runtimeTarget || ''}:${s.podId || ''}:${s.inPod ? 1 : 0}:${s.quadletConfig ? 1 : 0}`
		)
		.join(';');
	const s3 = containers
		.map(
			(c) =>
				`${c.id}:${c.status}:${c.name}:${Array.isArray(c.ports) ? c.ports.join(',') : c.ports || ''}`
		)
		.join(';');
	const s4 = pods.map((p) => `${p.id}:${p.status}:${(p.containers || []).join(',')}`).join(';');
	const s5 = domains
		.map(
			(d) =>
				`${d.id}:${d.hostname || ''}:${d.pathPrefix || '/'}:${d.containerPort || d.proxyPort || ''}:${d.targetContainer || ''}:${d.serviceId}:${d.tls ? 1 : 0}:${d.status}`
		)
		.join(';');
	const s6 = volumes.map((v) => `${v.id}:${v.name}:${v.serviceId || ''}`).join(';');
	return `${viewMode}|${server.status}|${s1}|${s2}|${s3}|${s4}|${s5}|${s6}`;
}

export function computeTopologyGraph({
	projects,
	services,
	containers,
	pods,
	domains,
	volumes,
	networks,
	server,
	viewMode
}: LayoutInput): TopologyGraph {
	if (viewMode === 'global') {
		return computeGlobalLayout({ projects, services, domains, server });
	}
	return computeProjectFocusLayout({
		projectId: viewMode,
		projects,
		services,
		containers,
		pods,
		domains,
		volumes,
		networks,
		server
	});
}
