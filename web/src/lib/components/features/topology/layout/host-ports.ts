import type { Container, Domain, Service } from '$lib/types';
import { parseContainerPorts } from './ports';
import { ownerServiceId } from './project/ownership';

export interface HostPortBinding {
	hostIp: string;
	hostPort: number;
	containerPort: number;
	protocol: string;
}

export interface GroupedHostPort {
	id: string;
	hostIp: string;
	isPublic: boolean;
	isLoopback: boolean;
	targetContainerId: string;
	targetContainerName: string;
	serviceId: string;
	bindings: HostPortBinding[];
	title: string;
	monoDetail: string;
	edgeLabel: string;
}

/**
 * Discovers published container host ports (excluding loopback ports already fronted
 * by Caddy domains) and groups multiple ports targeting the same container & bind IP
 * into a single compact Host Port node so exposure stays scannable without cable clutter.
 */
export function discoverGroupedHostPorts(
	projContainers: Container[],
	projDomains: Domain[],
	containerIdMap: Map<string, string>,
	projServices: Service[],
	projServiceIds: Set<string>
): GroupedHostPort[] {
	const groups = new Map<string, GroupedHostPort>();
	const seenBinding = new Set<string>();

	for (const c of projContainers) {
		const targetNodeId = containerIdMap.get(c.id) || containerIdMap.get(c.name);
		if (!targetNodeId) continue;

		const containerOwnerId = ownerServiceId(c, projServices, projServiceIds) || c.serviceId || '';

		for (const parsed of parseContainerPorts(c.ports)) {
			if (parsed.hostPort <= 0) continue;

			const normalizedIp = parsed.hostIp?.trim() || '0.0.0.0';
			const isPublic = normalizedIp === '0.0.0.0' || normalizedIp === '::';
			const isLoopback = normalizedIp === '127.0.0.1' || normalizedIp === '::1';

			// Loopback port fronted by a Caddy domain does not need a duplicate direct-port node.
			const isDomainPort =
				isLoopback &&
				projDomains.some(
					(d) =>
						d.serviceId === containerOwnerId &&
						(d.containerPort === parsed.containerPort || d.containerPort === parsed.hostPort)
				);
			if (isDomainPort) continue;

			const bindingKey = `${normalizedIp}:${parsed.hostPort}/${parsed.protocol}`;
			if (seenBinding.has(bindingKey)) continue;
			seenBinding.add(bindingKey);

			const groupKey = `${targetNodeId}|${normalizedIp}`;
			let group = groups.get(groupKey);
			if (!group) {
				group = {
					id: `port-${targetNodeId}-${normalizedIp.replace(/[^a-zA-Z0-9]/g, '_')}`,
					hostIp: normalizedIp,
					isPublic,
					isLoopback,
					targetContainerId: targetNodeId,
					targetContainerName: c.name,
					serviceId: containerOwnerId,
					bindings: [],
					title: '',
					monoDetail: '',
					edgeLabel: ''
				};
				groups.set(groupKey, group);
			}

			group.bindings.push({
				hostIp: normalizedIp,
				hostPort: parsed.hostPort,
				containerPort: parsed.containerPort,
				protocol: parsed.protocol || 'tcp'
			});
		}
	}

	const result = Array.from(groups.values());
	for (const g of result) {
		g.bindings.sort((a, b) => a.hostPort - b.hostPort);
		if (g.bindings.length === 1) {
			const b = g.bindings[0];
			g.title = `${g.hostIp}:${b.hostPort}`;
			g.monoDetail = `→ :${b.containerPort}`;
			g.edgeLabel = `:${b.hostPort}→:${b.containerPort}`;
		} else {
			g.title = `${g.hostIp} · ${g.bindings.map((b) => `:${b.hostPort}`).join(', ')}`;
			g.monoDetail = `${g.bindings.length} ports`;
			g.edgeLabel = g.bindings.map((b) => `:${b.hostPort}→:${b.containerPort}`).join(' · ');
		}
	}

	return result;
}
