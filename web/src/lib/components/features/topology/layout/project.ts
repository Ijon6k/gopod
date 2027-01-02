import type { Project, Service, Container, Pod, Domain, Volume, Network, Server } from '$lib/types';
import type { TopologyNode, TopologyEdge, TopologyGraph, TopologyTierGuide } from '../types';
import { computeBounds } from './path';
import {
	DOMAIN_WIDTH,
	DOMAIN_HEIGHT,
	GATEWAY_WIDTH,
	GATEWAY_HEIGHT,
	HOST_PORT_WIDTH,
	HOST_PORT_HEIGHT,
	GROUP_WIDTH,
	CHILD_HEIGHT,
	CHILD_GAP,
	VOLUME_WIDTH,
	VOLUME_HEIGHT
} from './constants';
import { resolveDomainTargetContainer } from './matching';
import { discoverGroupedHostPorts, type GroupedHostPort } from './host-ports';
import { validPort } from './ports';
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
	const colGatewayX = 416;
	const colWorkloadsX = 776;
	const colStorageX = 1280;

	const gatewayColWidth = GATEWAY_WIDTH;
	const groupWidth = GROUP_WIDTH;
	const startY = 48;

	const tiers: TopologyTierGuide[] = [
		{
			id: 'tier-domains',
			step: '1',
			label: 'Public domains',
			x: colIngressX,
			width: DOMAIN_WIDTH,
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
			width: VOLUME_WIDTH,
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
		childHeight: CHILD_HEIGHT,
		childGap: CHILD_GAP,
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

	// ── 2. Discover Grouped Direct Host Ports (Non-Caddy / Standalone Ports) ──
	const groupedDirectPorts: GroupedHostPort[] = discoverGroupedHostPorts(
		projContainers,
		projDomains,
		containerIdMap,
		projServices,
		projServiceIds
	);

	// Service-level hostPort fallback only when runtime reported no ports for that service
	const coveredServiceIds = new Set(groupedDirectPorts.map((p) => p.serviceId));
	const seenFallbackPorts = new Set<string>();
	projServices.forEach((svc) => {
		if (svc.hostPort && svc.hostPort > 0 && validPort(svc.hostPort)) {
			if (coveredServiceIds.has(svc.id)) return;
			const hostIp = svc.hostIp?.trim() || '0.0.0.0';
			const key = `${hostIp}:${svc.hostPort}`;
			const isLoopback = hostIp === '127.0.0.1' || hostIp === '::1';
			const isDomainPort = isLoopback && projDomains.some((d) => d.serviceId === svc.id);
			if (!seenFallbackPorts.has(key) && !isDomainPort) {
				seenFallbackPorts.add(key);
				const targetId =
					serviceToFirstContainerMap.get(svc.id) || ctx.serviceGroupMap.get(svc.id)?.id;
				if (targetId) {
					const containerPort = svc.port || svc.hostPort;
					groupedDirectPorts.push({
						id: `port-${hostIp.replace(/[^a-zA-Z0-9]/g, '_')}-${svc.hostPort}`,
						hostIp,
						isPublic: hostIp === '0.0.0.0' || hostIp === '::',
						isLoopback,
						targetContainerId: targetId,
						targetContainerName: svc.name,
						serviceId: svc.id,
						bindings: [
							{
								hostIp,
								hostPort: svc.hostPort,
								containerPort,
								protocol: 'tcp'
							}
						],
						title: `${hostIp}:${svc.hostPort}`,
						monoDetail: `→ :${containerPort}`,
						edgeLabel: `:${svc.hostPort}→:${containerPort}`
					});
				}
			}
		}
	});

	// ── 3. Render Ingress Architecture — Caddy Centered as Reverse Proxy ──
	const totalWorkloadsSpan = Math.max(220, currentWorkloadY - startY);
	const caddyCenterY = Math.max(
		startY + 12,
		Math.round(startY + (totalWorkloadsSpan - GATEWAY_HEIGHT) / 2)
	);

	const caddyNode: TopologyNode = {
		id: 'caddy-gateway',
		type: 'proxy',
		title: 'Caddy Ingress',
		subtitle:
			projDomains.length > 0
				? `${projDomains.length} route${projDomains.length === 1 ? '' : 's'} · Reverse Proxy`
				: 'Awaiting Domain Route',
		status: server?.status === 'offline' ? 'degraded' : 'active',
		x: colGatewayX,
		y: caddyCenterY,
		width: GATEWAY_WIDTH,
		height: GATEWAY_HEIGHT,
		monoDetail: '80, 443',
		badge: 'Reverse Proxy',
		raw: { server, domainsCount: projDomains.length }
	};
	nodes.push(caddyNode);

	// 3A. Public Domains (accurate per-targetContainer routing, clean edges without redundant TLS/HTTP labels)
	if (projDomains.length > 0) {
		const domGap = 14;
		const totalDomSpan = projDomains.length * DOMAIN_HEIGHT + (projDomains.length - 1) * domGap;
		let curDomY = Math.max(
			startY,
			Math.round(caddyCenterY + GATEWAY_HEIGHT / 2 - totalDomSpan / 2)
		);

		projDomains.forEach((dom) => {
			const resolvedTargetId = resolveDomainTargetContainer(
				dom,
				projContainers,
				containerIdMap,
				serviceToFirstContainerMap,
				ctx.serviceGroupMap
			);
			const targetExists = Boolean(resolvedTargetId);
			const domNode: TopologyNode = {
				id: `dom-${dom.id}`,
				type: 'domain',
				title: dom.hostname,
				subtitle: dom.tls ? 'Let’s Encrypt TLS' : 'HTTP Only',
				status: dom.status === 'active' && targetExists ? 'running' : 'degraded',
				x: colIngressX,
				y: curDomY,
				width: DOMAIN_WIDTH,
				height: DOMAIN_HEIGHT,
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
				routeDomainIds: [dom.id],
				routeHostnames: [dom.hostname],
				kind: 'ingress'
			});

			if (resolvedTargetId) {
				edges.push({
					id: `edge-caddy-target-${dom.id}-${resolvedTargetId}`,
					sourceId: caddyNode.id,
					targetId: resolvedTargetId,
					label: dom.hostname,
					routeDomainIds: [dom.id],
					routeHostnames: [dom.hostname],
					kind: 'ingress'
				});
			}

			curDomY += DOMAIN_HEIGHT + domGap;
		});
	}

	// 3B. Compact Grouped Host Ports aligned beside their target container with collision avoidance
	const occupiedYRanges: { start: number; end: number }[] = [
		{ start: caddyNode.y - 18, end: caddyNode.y + caddyNode.height + 18 }
	];

	function placePortY(preferredY: number): number {
		let candidateY = Math.max(startY, preferredY);
		const step = HOST_PORT_HEIGHT + 12;
		for (let attempt = 0; attempt < 24; attempt++) {
			const hasCollision = occupiedYRanges.some(
				(range) => candidateY < range.end && candidateY + HOST_PORT_HEIGHT > range.start
			);
			if (!hasCollision) break;
			if (candidateY < caddyNode.y + 30 && candidateY - step >= startY) {
				candidateY -= step;
			} else {
				candidateY += step;
			}
		}
		occupiedYRanges.push({ start: candidateY, end: candidateY + HOST_PORT_HEIGHT });
		return candidateY;
	}

	function pushPortNodeAndEdge(dp: GroupedHostPort, portY: number) {
		const portNode: TopologyNode = {
			id: dp.id,
			type: 'port',
			title: dp.title,
			subtitle: dp.isPublic
				? 'Public Host Port'
				: dp.isLoopback
					? 'Localhost Loopback'
					: 'Interface Bind',
			status: 'active',
			x: colGatewayX + (GATEWAY_WIDTH - HOST_PORT_WIDTH) / 2,
			y: portY,
			width: HOST_PORT_WIDTH,
			height: HOST_PORT_HEIGHT,
			monoDetail: dp.monoDetail,
			badge: dp.isPublic ? 'Public WAN' : dp.isLoopback ? 'Host Only' : 'Host Bind',
			projectId: project.id,
			serviceId: dp.serviceId,
			raw: dp
		};
		nodes.push(portNode);

		edges.push({
			id: `edge-${dp.id}-${dp.targetContainerId}`,
			sourceId: dp.id,
			targetId: dp.targetContainerId,
			label: dp.edgeLabel,
			kind: dp.isPublic ? 'direct-port' : 'localhost-port',
			dashed: !dp.isPublic
		});
	}

	const nodeYById = new Map(nodes.map((n) => [n.id, n]));
	projServices.forEach((svc) => {
		const svcMetrics = serviceYMap.get(svc.id) || { y: startY, height: 110, centerY: startY + 45 };
		const svcDirectPorts = groupedDirectPorts.filter((p) => p.serviceId === svc.id);
		svcDirectPorts.forEach((dp) => {
			const targetNode = nodeYById.get(dp.targetContainerId);
			const parentNode = targetNode?.parentId ? nodeYById.get(targetNode.parentId) : undefined;
			const targetCenterY = targetNode
				? (parentNode ? parentNode.y : 0) + targetNode.y + targetNode.height / 2
				: svcMetrics.centerY;
			pushPortNodeAndEdge(dp, placePortY(targetCenterY - HOST_PORT_HEIGHT / 2));
		});
	});

	const unassignedPorts = groupedDirectPorts.filter(
		(p) => !p.serviceId || !serviceYMap.has(p.serviceId)
	);
	let orphanY = Math.max(startY, currentWorkloadY);
	unassignedPorts.forEach((dp) => {
		const y = placePortY(orphanY);
		pushPortNodeAndEdge(dp, y);
		orphanY = y + HOST_PORT_HEIGHT + 12;
	});

	// ── 4. Tier 4: Storage & Volumes (with collision avoidance) ──
	if (projVolumes.length > 0) {
		const volHeight = VOLUME_HEIGHT;
		const volGap = 14;
		const occupiedVolRanges: { start: number; end: number }[] = [];
		let fallbackVolY = startY;

		projVolumes.forEach((v) => {
			const matchedServiceMetrics = v.serviceId ? serviceYMap.get(v.serviceId) : undefined;
			let targetVolY = matchedServiceMetrics
				? matchedServiceMetrics.centerY - volHeight / 2
				: fallbackVolY;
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
				width: VOLUME_WIDTH,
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
		first.routeDomainIds = [...new Set(g.flatMap((e) => e.routeDomainIds || []))];
		first.routeHostnames = [...new Set(g.flatMap((e) => e.routeHostnames || []))];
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
