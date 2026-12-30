import type { Project, Service, Domain, Server } from '$lib/types';
import type { TopologyNode, TopologyEdge, TopologyGraph, TopologyTierGuide } from '../types';
import { COMPACT_NODE_HEIGHT, GATEWAY_WIDTH, GATEWAY_HEIGHT, GROUP_WIDTH } from './constants';
import { computeBounds } from './path';

function serviceSubtitle(svc: Service): string {
	switch (svc.type) {
		case 'quadlet':
			return 'Quadlet Service';
		case 'compose':
			return 'Compose Stack';
		case 'kubernetes':
			return 'Kubernetes Pod';
		case 'pod':
			return 'Podman Pod';
		case 'database':
			return 'Database Engine';
		case 'image': {
			const sname = svc.name.toLowerCase();
			return sname.includes('redis') ||
				sname.includes('postgres') ||
				sname.includes('mysql') ||
				sname.includes('mongo') ||
				sname.includes('db')
				? 'Database'
				: 'Container Image';
		}
		default:
			return 'Application';
	}
}

// ──────────────────────────────────────────────
// GLOBAL INFRASTRUCTURE TOPOLOGY
// Public Internet → Caddy Proxy → Projects & Services
// ──────────────────────────────────────────────
export function computeGlobalLayout({
	projects,
	services,
	domains,
	server
}: {
	projects: Project[];
	services: Service[];
	domains: Domain[];
	server: Server;
}): TopologyGraph {
	const nodes: TopologyNode[] = [];
	const edges: TopologyEdge[] = [];

	const colInternetX = 60;
	const colProxyX = 400;
	const colProjectsX = 760;

	const gatewayWidth = GATEWAY_WIDTH;
	const gatewayHeight = GATEWAY_HEIGHT;
	const groupWidth = GROUP_WIDTH;
	const groupPaddingTop = 52;
	const groupPaddingBottom = 16;
	const itemSpacing = 10;
	const regionGap = 32;
	const startY = 88;

	const tiers: TopologyTierGuide[] = [
		{
			id: 'tier-wan',
			step: '1',
			label: 'Public network',
			x: colInternetX,
			width: gatewayWidth,
			tone: 'accent'
		},
		{
			id: 'tier-proxy',
			step: '2',
			label: 'Reverse proxy',
			x: colProxyX,
			width: gatewayWidth,
			tone: 'green'
		},
		{
			id: 'tier-projects',
			step: '3',
			label: 'Projects & services',
			x: colProjectsX,
			width: groupWidth,
			tone: 'blue'
		}
	];

	// Pre-compute each project's height so gateway cards center cleanly against total span
	let calculatedTotalHeight = 0;
	projects.forEach((proj, idx) => {
		const projServices = services.filter((s) => s.projectId === proj.id);
		const svcCount = Math.max(1, projServices.length);
		const rHeight = Math.max(
			124,
			groupPaddingTop +
				svcCount * (COMPACT_NODE_HEIGHT + itemSpacing) -
				itemSpacing +
				groupPaddingBottom
		);
		calculatedTotalHeight += rHeight + (idx < projects.length - 1 ? regionGap : 0);
	});

	const spanCenterY =
		calculatedTotalHeight > 0
			? Math.max(startY + 40, Math.round(startY + (calculatedTotalHeight - gatewayHeight) / 2))
			: startY + 60;

	// Place Caddy slightly above midpoint when projects have direct host ports so
	// WAN direct-port cables bypass cleanly underneath Caddy instead of crossing behind it.
	const hasAnyDirectPort = services.some(
		(s) => s.hostPort && s.hostPort > 0 && !domains.some((d) => d.serviceId === s.id)
	);
	const caddyY = hasAnyDirectPort ? Math.max(startY + 24, spanCenterY - 46) : spanCenterY;
	const internetY = caddyY;

	const internetNode: TopologyNode = {
		id: 'ingress-internet',
		type: 'internet',
		title: 'Public Internet',
		subtitle: 'WAN · IPv4 / IPv6',
		status: 'active',
		x: colInternetX,
		y: internetY,
		width: gatewayWidth,
		height: gatewayHeight,
		monoDetail: '0.0.0.0/0',
		badge: 'WAN',
		raw: { ip: server.ip, os: server.os }
	};
	nodes.push(internetNode);

	const caddyNode: TopologyNode = {
		id: 'proxy-caddy',
		type: 'proxy',
		title: 'Caddy Proxy',
		subtitle: 'TLS & Reverse Proxy',
		status: server.status === 'online' ? 'running' : 'degraded',
		x: colProxyX,
		y: caddyY,
		width: gatewayWidth,
		height: gatewayHeight,
		monoDetail: '80, 443',
		badge: 'Caddy',
		raw: { server, domainsCount: domains.length }
	};
	nodes.push(caddyNode);

	edges.push({
		id: 'edge-internet-caddy',
		sourceId: internetNode.id,
		targetId: caddyNode.id,
		label: 'HTTPS',
		kind: 'ingress'
	});

	let currentY = startY;

	projects.forEach((proj) => {
		const rawServices = services.filter((s) => s.projectId === proj.id);
		const projDomains = domains.filter((d) => d.projectId === proj.id);

		// Sort exposed domain-routed workloads first, active internal next, direct-port at bottom
		// so ingress cables run parallel with minimal crossings.
		const projServices = [...rawServices].sort((a, b) => {
			const aDomain = projDomains.some((d) => d.serviceId === a.id) ? 0 : 1;
			const bDomain = projDomains.some((d) => d.serviceId === b.id) ? 0 : 1;
			if (aDomain !== bDomain) return aDomain - bDomain;
			const aDirect = a.hostPort && a.hostPort > 0 ? 2 : 1;
			const bDirect = b.hostPort && b.hostPort > 0 ? 2 : 1;
			if (aDirect !== bDirect) return aDirect - bDirect;
			const aRunning = a.status === 'running' ? 0 : 1;
			const bRunning = b.status === 'running' ? 0 : 1;
			if (aRunning !== bRunning) return aRunning - bRunning;
			return a.name.localeCompare(b.name);
		});

		const svcCount = Math.max(1, projServices.length);
		const regionHeight = Math.max(
			124,
			groupPaddingTop +
				svcCount * (COMPACT_NODE_HEIGHT + itemSpacing) -
				itemSpacing +
				groupPaddingBottom
		);

		const projectGroupNode: TopologyNode = {
			id: `group-project-${proj.id}`,
			type: 'group',
			isGroup: true,
			groupType: 'project',
			title: proj.name,
			subtitle: `${projServices.length} service${projServices.length === 1 ? '' : 's'} · ${proj.cpu.toFixed(1)}% CPU`,
			status: proj.status,
			x: colProjectsX,
			y: currentY,
			width: groupWidth,
			height: regionHeight,
			badge: 'Project',
			projectId: proj.id,
			raw: proj
		};
		nodes.push(projectGroupNode);

		projServices.forEach((svc, idx) => {
			const childRelativeX = 16;
			const childRelativeY = groupPaddingTop + idx * (COMPACT_NODE_HEIGHT + itemSpacing);
			const childWidth = groupWidth - 32;

			const svcNode: TopologyNode = {
				id: `svc-${svc.id}`,
				type: 'service',
				parentId: projectGroupNode.id,
				title: svc.name,
				subtitle: serviceSubtitle(svc),
				status: svc.status,
				x: childRelativeX,
				y: childRelativeY,
				width: childWidth,
				height: COMPACT_NODE_HEIGHT,
				monoDetail: svc.port ? `:${svc.port}` : '',
				badge: svc.type,
				projectId: proj.id,
				serviceId: svc.id,
				raw: svc
			};
			nodes.push(svcNode);

			const matchingDomains = projDomains.filter((d) => d.serviceId === svc.id);
			if (matchingDomains.length > 0) {
				const uniqueHostnames = [
					...new Set(matchingDomains.map((d) => d.hostname).filter(Boolean))
				];
				const label =
					uniqueHostnames.length > 2
						? `${uniqueHostnames.slice(0, 2).join(' + ')} +${uniqueHostnames.length - 2}`
						: uniqueHostnames.join(' + ') || (svc.port ? `:${svc.port}` : undefined);

				edges.push({
					id: `edge-caddy-svc-${svc.id}`,
					sourceId: caddyNode.id,
					targetId: svcNode.id,
					label,
					kind: 'ingress'
				});
			}
			const hostIp = svc.hostIp?.trim() || '0.0.0.0';
			const isLoopback = hostIp === '127.0.0.1' || hostIp === '::1';
			if (svc.hostPort && svc.hostPort > 0 && (matchingDomains.length === 0 || !isLoopback)) {
				// Exit bottom of Public Internet so the direct WAN cable routes below Caddy cleanly
				edges.push({
					id: `edge-wan-svc-${svc.id}`,
					sourceId: internetNode.id,
					targetId: svcNode.id,
					sourceHandle: 'wan-bottom',
					label: `:${svc.hostPort}`,
					kind: 'direct-port'
				});
			}
		});

		currentY += regionHeight + regionGap;
	});

	return {
		viewKind: 'global',
		tiers,
		nodes,
		edges,
		bounds: computeBounds(nodes)
	};
}
