import type { Project, Service, Container, Pod, Domain, Volume, Network, Server } from '$lib/types';
import type { TopologyNode, TopologyEdge, TopologyGraph, TopologyTierGuide } from '../types';
import { computeBounds } from './path';
import { parseContainerPorts, validPort } from './ports';
import {
	buildContainerPodMap,
	isPodLikeService,
	runtimePodService,
	ownerServiceId,
	type PodAssignment
} from './project/ownership';
import {
	buildPodGroups,
	buildOrphanPodGroups,
	buildServiceGroups,
	buildUnmanagedGroup,
	type GroupBuilderContext
} from './project/groups';

// ──────────────────────────────────────────────
// REALISTIC TOPOLOGY ENGINE — HIERARCHICAL SERVICE INGRESS & DRAGGABLE GROUPS
// Tier 1: Ingress Domains
// Tier 2: Caddy Ingress Gateway & Direct Host Ports
// Tier 3: Workload Groups (Compose Stacks, Podman Pods, Quadlet Units)
// Tier 4: Storage & Volumes
// ──────────────────────────────────────────────
export function computeProjectFocusLayout({
	projectId,
	projects,
	services,
	containers,
	pods,
	domains,
	volumes,
	networks,
	server
}: {
	projectId: string;
	projects: Project[];
	services: Service[];
	containers: Container[];
	pods: Pod[];
	domains: Domain[];
	volumes: Volume[];
	networks: Network[];
	server?: Server;
}): TopologyGraph {
	const project = projects.find((p) => p.id === projectId) || projects[0];
	if (!project) {
		return {
			viewKind: 'project',
			tiers: [],
			nodes: [],
			edges: [],
			bounds: computeBounds([])
		};
	}

	const projServices = services.filter((s) => s.projectId === project.id);
	const projServiceIds = new Set(projServices.map((s) => s.id));
	const allPods = pods;
	const containerPodMap = buildContainerPodMap(allPods);
	const isOwnedByProject = (c: Container) =>
		c.projectId === project.id ||
		(c.labels &&
			(c.labels['io.gopod.project'] === project.id ||
				projServiceIds.has(c.labels['io.gopod.service']) ||
				projServiceIds.has(c.labels['com.docker.compose.project']) ||
				projServiceIds.has(c.labels['io.podman.compose.project'])));
	// Retain pod -infra pause containers belonging to this project's pods even when
	// Podman omits project labels on the infra container itself.
	const projectPodNames = new Set<string>();
	for (const p of allPods) {
		if (runtimePodService(p.name, projServices) || p.labels?.['io.gopod.project'] === project.id) {
			projectPodNames.add(p.name);
		}
	}
	for (const c of containers) {
		if (isOwnedByProject(c)) {
			const podName = containerPodMap.get(c.name);
			if (podName) projectPodNames.add(podName);
		}
	}
	const projContainers = containers.filter((c) => {
		if (isOwnedByProject(c)) return true;
		const podName = containerPodMap.get(c.name);
		return Boolean(podName && projectPodNames.has(podName));
	});
	const projDomains = domains.filter((d) => d.projectId === project.id);
	const projVolumes = volumes.filter((v) => v.projectId === project.id);

	const nodes: TopologyNode[] = [];
	const edges: TopologyEdge[] = [];

	const colIngressX = 60;
	const colGatewayX = 340;
	const colWorkloadsX = 640;
	const colStorageX = 1080;

	const gatewayColWidth = 220;
	const groupWidth = 376;
	const startY = 88;

	const tiers: TopologyTierGuide[] = [
		{
			id: 'tier-domains',
			step: '1',
			label: 'Public domains',
			x: colIngressX,
			width: gatewayColWidth,
			tone: 'accent'
		},
		{
			id: 'tier-gateway',
			step: '2',
			label: 'Gateway & direct ports',
			x: colGatewayX,
			width: gatewayColWidth,
			tone: 'green'
		},
		{
			id: 'tier-workloads',
			step: '3',
			label: 'Services & stacks',
			x: colWorkloadsX,
			width: groupWidth,
			tone: 'blue'
		}
	];
	if (projVolumes.length > 0) {
		tiers.push({
			id: 'tier-storage',
			step: '4',
			label: 'Storage & volumes',
			x: colStorageX,
			width: 210,
			tone: 'amber'
		});
	}

	// ── 1. Assign every container to exactly one owner (no double rendering) ──
	const containerAssignment = new Map<string, PodAssignment>();
	for (const c of projContainers) {
		const podName = containerPodMap.get(c.name);
		if (podName) {
			const owner = runtimePodService(podName, projServices);
			containerAssignment.set(c.id, {
				kind: 'pod',
				podName,
				podServiceId: owner ? owner.id : null
			});
		}
	}

	const ctx: GroupBuilderContext = {
		projectId: project.id,
		nodes,
		containerIdMap: new Map<string, string>(),
		serviceToFirstContainerMap: new Map<string, string>(),
		serviceGroupMap: new Map<string, TopologyNode>(),
		serviceYMap: new Map<string, { y: number; height: number; centerY: number }>(),
		currentWorkloadY: startY,
		groupWidth,
		childWidth: groupWidth - 32,
		childHeight: 62,
		childGap: 10,
		groupPaddingTop: 52,
		groupPaddingBottom: 16,
		colWorkloadsX
	};
	const assignedContainerIds = new Set<string>();

	const podServices = projServices.filter((s) => isPodLikeService(s));
	const renderedPodNames = buildPodGroups(ctx, {
		podServices,
		allPods,
		projContainers,
		projServices,
		projServiceIds,
		containerAssignment,
		assignedContainerIds
	});
	buildOrphanPodGroups(ctx, {
		allPods,
		projContainers,
		projServices,
		projServiceIds,
		projectId: project.id,
		containerAssignment,
		assignedContainerIds,
		renderedPodNames
	});
	buildServiceGroups(ctx, {
		projServices,
		projContainers,
		projServiceIds,
		assignedContainerIds
	});
	buildUnmanagedGroup(ctx, projContainers, assignedContainerIds);

	const { containerIdMap, serviceToFirstContainerMap, serviceYMap } = ctx;
	const currentWorkloadY = ctx.currentWorkloadY;

	// ── 1C. Localhost edges: pod members <-> infra (in-namespace traffic) ──
	const podInfraNodeId = new Map<string, string>();
	for (const n of nodes) {
		if (n.type === 'container' && n.badge === 'Pod Infra' && n.parentId) {
			if (!podInfraNodeId.has(n.parentId)) podInfraNodeId.set(n.parentId, n.id);
		}
	}
	for (const n of nodes) {
		if (n.type === 'container' && n.badge === 'Pod Member' && n.parentId) {
			const infraId = podInfraNodeId.get(n.parentId);
			if (!infraId) continue;
			edges.push({
				id: `edge-localhost-${n.id}`,
				sourceId: n.id,
				targetId: infraId,
				sourceHandle: 'top',
				targetHandle: 'bottom',
				label: 'localhost',
				kind: 'localhost',
				dashed: true
			});
		}
	}

	// ── 2. Discover Direct Host Ports (Non-Caddy / Standalone Ports) ──
	type DiscoveredPort = {
		id: string;
		hostPort: number;
		containerPort: number;
		hostIp: string;
		targetContainerId: string;
		serviceId: string;
	};

	const directPorts: DiscoveredPort[] = [];
	const seenPortKeys = new Set<string>();

	projContainers.forEach((c) => {
		const targetNodeId = containerIdMap.get(c.id) || containerIdMap.get(c.name);
		if (!targetNodeId) return;

		const containerOwnerId = ownerServiceId(c, projServices, projServiceIds) || c.serviceId || '';

		for (const parsed of parseContainerPorts(c.ports)) {
			const key = `${parsed.hostIp}:${parsed.hostPort}`;
			const isLoopback = parsed.hostIp === '127.0.0.1' || parsed.hostIp === '::1';
			const isDomainPort =
				isLoopback &&
				projDomains.some(
					(d) =>
						d.serviceId === containerOwnerId &&
						(d.containerPort === parsed.containerPort || d.containerPort === parsed.hostPort)
				);

			if (!seenPortKeys.has(key) && !isDomainPort && parsed.hostPort > 0) {
				seenPortKeys.add(key);
				directPorts.push({
					id: `port-${parsed.hostIp.replace(/[^a-zA-Z0-9]/g, '_')}-${parsed.hostPort}`,
					hostPort: parsed.hostPort,
					containerPort: parsed.containerPort,
					hostIp: parsed.hostIp,
					targetContainerId: targetNodeId,
					serviceId: containerOwnerId
				});
			}
		}
	});

	// Service-level hostPort fallback only when runtime reported no ports for that service
	projServices.forEach((svc) => {
		if (svc.hostPort && svc.hostPort > 0 && validPort(svc.hostPort)) {
			if (directPorts.some((p) => p.serviceId === svc.id)) return;
			const hostIp = svc.hostIp?.trim() || '0.0.0.0';
			const key = `${hostIp}:${svc.hostPort}`;
			const isLoopback = hostIp === '127.0.0.1' || hostIp === '::1';
			const isDomainPort = isLoopback && projDomains.some((d) => d.serviceId === svc.id);
			if (!seenPortKeys.has(key) && !isDomainPort) {
				seenPortKeys.add(key);
				const targetId = serviceToFirstContainerMap.get(svc.id);
				if (targetId) {
					directPorts.push({
						id: `port-${hostIp.replace(/[^a-zA-Z0-9]/g, '_')}-${svc.hostPort}`,
						hostPort: svc.hostPort,
						containerPort: svc.port || svc.hostPort,
						hostIp,
						targetContainerId: targetId,
						serviceId: svc.id
					});
				}
			}
		}
	});

	// ── 3. Render Ingress Architecture — Caddy Centered as Reverse Proxy ──
	const totalWorkloadsSpan = Math.max(220, currentWorkloadY - startY);
	const caddyCenterY = Math.max(startY + 12, Math.round(startY + (totalWorkloadsSpan - 62) / 2));

	const caddyNode: TopologyNode = {
		id: 'caddy-gateway',
		type: 'proxy',
		title: 'Caddy Ingress',
		subtitle: projDomains.length > 0 ? 'TLS & Reverse Proxy' : 'Awaiting Domain Route',
		status: server?.status === 'offline' ? 'degraded' : 'active',
		x: colGatewayX,
		y: caddyCenterY,
		width: gatewayColWidth,
		height: 62,
		monoDetail: '80, 443',
		badge: 'Caddy',
		raw: { server, domainsCount: projDomains.length }
	};
	nodes.push(caddyNode);

	// 3A. Tier 1: Public Domains
	if (projDomains.length > 0) {
		const domItemH = 58;
		const domGap = 12;
		const totalDomSpan = projDomains.length * domItemH + (projDomains.length - 1) * domGap;
		let curDomY = Math.max(startY, Math.round(caddyCenterY + 31 - totalDomSpan / 2));

		projDomains.forEach((dom) => {
			const targetContainerId = serviceToFirstContainerMap.get(dom.serviceId);
			const targetExists = !!targetContainerId || serviceYMap.has(dom.serviceId);
			const domNode: TopologyNode = {
				id: `dom-${dom.id}`,
				type: 'domain',
				title: dom.hostname,
				subtitle: dom.tls ? 'Let’s Encrypt TLS' : 'HTTP Only',
				status: dom.status === 'active' && targetExists ? 'running' : 'degraded',
				x: colIngressX,
				y: curDomY,
				width: gatewayColWidth,
				height: domItemH,
				monoDetail: `:${dom.containerPort || dom.proxyPort || 80}`,
				badge: 'Domain',
				projectId: project.id,
				serviceId: dom.serviceId,
				raw: dom
			};
			nodes.push(domNode);

			edges.push({
				id: `edge-${domNode.id}-caddy`,
				sourceId: domNode.id,
				targetId: caddyNode.id,
				label: dom.tls ? 'TLS' : 'HTTP',
				kind: 'ingress'
			});

			let caddyTargetId = targetContainerId;
			if (!caddyTargetId) {
				const fallbackGroup = ctx.serviceGroupMap.get(dom.serviceId);
				if (fallbackGroup) caddyTargetId = fallbackGroup.id;
			}

			if (caddyTargetId) {
				edges.push({
					id: `edge-caddy-target-${dom.id}-${caddyTargetId}`,
					sourceId: caddyNode.id,
					targetId: caddyTargetId,
					label: dom.hostname,
					kind: 'ingress'
				});
			}

			curDomY += domItemH + domGap;
		});
	}

	// 3B. Standalone Host Ports in Column 2 with collision avoidance against Caddy
	const occupiedYRanges: { start: number; end: number }[] = [
		{ start: caddyNode.y - 14, end: caddyNode.y + caddyNode.height + 14 }
	];

	function placePortY(preferredY: number): number {
		let candidateY = Math.max(startY, preferredY);
		for (let attempt = 0; attempt < 24; attempt++) {
			const hasCollision = occupiedYRanges.some(
				(range) => candidateY < range.end && candidateY + 58 > range.start
			);
			if (!hasCollision) break;
			if (candidateY < caddyNode.y + 30 && candidateY - 68 >= startY) {
				candidateY -= 68;
			} else {
				candidateY += 68;
			}
		}
		occupiedYRanges.push({ start: candidateY, end: candidateY + 58 });
		return candidateY;
	}

	function pushPortNodeAndEdge(dp: DiscoveredPort, portY: number) {
		const normalizedIp = dp.hostIp?.trim() || '0.0.0.0';
		const isPublic = normalizedIp === '0.0.0.0' || normalizedIp === '::';
		const isLoopback = normalizedIp === '127.0.0.1' || normalizedIp === '::1';
		const portNode: TopologyNode = {
			id: dp.id,
			type: 'port',
			title: `${normalizedIp}:${dp.hostPort}`,
			subtitle: isPublic
				? 'Public Host Port'
				: isLoopback
					? 'Localhost Loopback'
					: 'Interface Bind',
			status: 'active',
			x: colGatewayX,
			y: portY,
			width: gatewayColWidth,
			height: 58,
			monoDetail: `→ :${dp.containerPort}`,
			badge: isPublic ? 'Public WAN' : isLoopback ? 'Host Only' : 'Host Bind',
			projectId: project.id,
			serviceId: dp.serviceId,
			raw: dp
		};
		nodes.push(portNode);

		edges.push({
			id: `edge-${dp.id}-${dp.targetContainerId}`,
			sourceId: dp.id,
			targetId: dp.targetContainerId,
			label: `:${dp.hostPort}→:${dp.containerPort}`,
			kind: isPublic ? 'direct-port' : 'localhost-port',
			dashed: !isPublic
		});
	}

	projServices.forEach((svc) => {
		const svcMetrics = serviceYMap.get(svc.id) || { y: startY, height: 110, centerY: startY + 45 };
		const svcDirectPorts = directPorts.filter((p) => p.serviceId === svc.id);
		svcDirectPorts.forEach((dp) => {
			pushPortNodeAndEdge(dp, placePortY(svcMetrics.centerY - 29));
		});
	});

	const unassignedPorts = directPorts.filter((p) => !p.serviceId || !serviceYMap.has(p.serviceId));
	let orphanY = Math.max(startY, currentWorkloadY);
	unassignedPorts.forEach((dp) => {
		const y = placePortY(orphanY);
		pushPortNodeAndEdge(dp, y);
		orphanY = y + 68;
	});

	// ── 4. Tier 4: Storage & Volumes (with collision avoidance) ──
	if (projVolumes.length > 0) {
		const volHeight = 56;
		const volGap = 12;
		const occupiedVolRanges: { start: number; end: number }[] = [];
		let fallbackVolY = startY;

		projVolumes.forEach((v) => {
			const matchedServiceMetrics = v.serviceId ? serviceYMap.get(v.serviceId) : undefined;
			let targetVolY = matchedServiceMetrics ? matchedServiceMetrics.centerY - 28 : fallbackVolY;
			targetVolY = Math.max(startY, targetVolY);

			for (let attempt = 0; attempt < 32; attempt++) {
				const collides = occupiedVolRanges.some(
					(range) => targetVolY < range.end && targetVolY + volHeight > range.start
				);
				if (!collides) break;
				targetVolY += volHeight + volGap;
			}
			occupiedVolRanges.push({ start: targetVolY, end: targetVolY + volHeight });
			fallbackVolY = Math.max(fallbackVolY, targetVolY + volHeight + volGap);

			const volNode: TopologyNode = {
				id: `vol-${v.id}`,
				type: 'volume',
				title: v.name,
				subtitle: v.driver || 'local volume',
				status: 'active',
				x: colStorageX,
				y: targetVolY,
				width: 210,
				height: volHeight,
				monoDetail: v.size || '',
				badge: 'Volume',
				projectId: project.id,
				raw: v
			};
			nodes.push(volNode);

			let linkedAnyContainer = false;
			projContainers.forEach((c) => {
				const ownerId = ownerServiceId(c, projServices, projServiceIds);
				const hasVol =
					(v.serviceId && ownerId === v.serviceId) ||
					(c as any).mounts?.some((m: any) => m?.name === v.name || m?.source?.includes(v.name));
				const contNodeId = containerIdMap.get(c.id);
				if (hasVol && contNodeId) {
					linkedAnyContainer = true;
					edges.push({
						id: `edge-${contNodeId}-${volNode.id}`,
						sourceId: contNodeId,
						targetId: volNode.id,
						kind: 'storage',
						dashed: true
					});
				}
			});

			// Fallback for stopped services with no live container yet
			if (!linkedAnyContainer && v.serviceId) {
				const fallbackSourceId =
					serviceToFirstContainerMap.get(v.serviceId) || ctx.serviceGroupMap.get(v.serviceId)?.id;
				if (fallbackSourceId) {
					edges.push({
						id: `edge-${fallbackSourceId}-${volNode.id}`,
						sourceId: fallbackSourceId,
						targetId: volNode.id,
						kind: 'storage',
						dashed: true
					});
				}
			}
		});
	}

	// Merge ingress cables sharing identical endpoints
	const ingressGroups = new Map<string, TopologyEdge[]>();
	for (const e of edges) {
		if (e.kind !== 'ingress') continue;
		const k = `${e.sourceId}->${e.targetId}`;
		const g = ingressGroups.get(k);
		if (g) g.push(e);
		else ingressGroups.set(k, [e]);
	}
	for (const g of ingressGroups.values()) {
		if (g.length < 2) continue;
		const [first, ...rest] = g;
		const labels = [first.label, ...rest.map((e) => e.label)].filter(Boolean);
		const uniqueLabels = [...new Set(labels)];
		first.label = uniqueLabels.join(' + ');
		for (const e of rest) {
			const idx = edges.indexOf(e);
			if (idx >= 0) edges.splice(idx, 1);
		}
	}

	return {
		viewKind: 'project',
		tiers,
		nodes,
		edges,
		bounds: computeBounds(nodes)
	};
}
