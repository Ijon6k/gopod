import type { Container, Project, Service } from '../../../types';
import { getCpuColor, getMemPercent, getMemColor } from '../../../utils/format';

export { getCpuColor, getMemPercent, getMemColor };

export interface ServiceNode {
	service: Service;
	containers: Container[];
	totalCpu: number;
	totalMem: number;
	totalPids: number;
	status: Service['status'];
	matchesQuery?: boolean;
}

export interface ProjectNode {
	project: Project;
	serviceNodes: ServiceNode[];
	totalCpu: number;
	totalMem: number;
	totalContainers: number;
	status: Service['status'];
	matchesQuery?: boolean;
}

// Podman's pause/infra container is runtime plumbing, not a workload. Keeping
// it out of every count makes the summary card, flat list, tree and stopped
// badge agree on the same population.
export function isInfraContainer(c: Container): boolean {
	const name = (c.name || '').toLowerCase();
	const image = (c.image || '').toLowerCase();
	return (
		name === 'gopod-infra' ||
		name.endsWith('-infra') ||
		image.includes('podman-pause') ||
		image.includes('pause:')
	);
}

export function managedContainers(containers: Container[]): Container[] {
	return containers.filter((c) => !isInfraContainer(c));
}

export function isActive(c: Container): boolean {
	return !isInfraContainer(c) && (c.status === 'running' || c.status === 'healthy');
}

export function isStopped(c: Container): boolean {
	return !isInfraContainer(c) && !isActive(c);
}

// Derive a live status from the containers that actually exist instead of
// trusting persisted service/project records, which can outlive removed
// duplicate stacks or stale deployments.
export function deriveContainerGroupStatus(containers: Container[]): Service['status'] {
	if (containers.length === 0) return 'stopped';
	const activeCount = containers.filter(isActive).length;
	if (activeCount === containers.length) return 'running';
	if (activeCount > 0) return 'degraded';
	return 'stopped';
}

export function buildProjectTree(
	allProjects: Project[],
	allContainers: Container[],
	getProjectServices: (projectId: string) => Service[],
	searchQuery: string,
	filterStoppedOnly: boolean,
	sortBy: 'cpu' | 'memory' | 'name' | 'pids',
	sortDesc: boolean
): ProjectNode[] {
	const projects = [...allProjects];
	const query = searchQuery.toLowerCase().trim();

	const registeredProjectIds = new Set(projects.map((p) => p.id));
	const unassignedContainers = allContainers.filter(
		(c) => !c.projectId || c.projectId === 'system' || !registeredProjectIds.has(c.projectId)
	);

	if (unassignedContainers.length > 0) {
		const hostProject: Project = {
			id: 'system',
			name: 'System Host & Standalone',
			description: 'Host infrastructure, daemons, and standalone containers',
			status: 'running',
			services: [],
			domains: [],
			cpu: 0,
			memory: 0,
			memoryTotal: 0,
			createdAt: 'Host'
		};
		projects.unshift(hostProject);
	}

	const result = projects
		.map((project) => {
			let services: Service[];
			if (project.id === 'system') {
				const serviceGroups = new Map<string, Container[]>();
				for (const c of unassignedContainers) {
					const groupKey = c.serviceName || c.name;
					if (!serviceGroups.has(groupKey)) {
						serviceGroups.set(groupKey, []);
					}
					serviceGroups.get(groupKey)!.push(c);
				}

				services = Array.from(serviceGroups.entries()).map(([name, conts]) => ({
					id: `sys-${name}`,
					projectId: 'system',
					name: name,
					type: (conts.length > 1 ? 'compose' : 'image') as import('$lib/types').ServiceType,
					status: conts.some((c) => c.status === 'running') ? 'running' : 'stopped',
					source: 'local',
					port: 0,
					cpu: 0,
					memory: 0,
					restartPolicy: 'unless-stopped',
					health: 'healthy',
					replicas: conts.length,
					envVars: [],
					deployments: [],
					createdAt: 'Host'
				}));
			} else {
				services = getProjectServices(project.id);
			}

			const serviceNodes: ServiceNode[] = services
				.map((service) => {
					let containers =
						project.id === 'system'
							? unassignedContainers.filter((c) => (c.serviceName || c.name) === service.name)
							: allContainers.filter(
									(c) =>
										c.serviceId === service.id ||
										(c.projectId === project.id &&
											(c.serviceName === service.name || c.name.startsWith(service.id)))
								);

					if (filterStoppedOnly) {
						containers = containers.filter(isStopped);
					}

					containers = containers.map((c) =>
						isStopped(c)
							? {
									...c,
									cpu: 0,
									memory: 0,
									pids: 0
								}
							: c
					);

					containers.sort((a, b) => {
						const valA: any = a[sortBy] ?? 0;
						const valB: any = b[sortBy] ?? 0;
						if (typeof valA === 'string') {
							return sortDesc ? valB.localeCompare(valA) : valA.localeCompare(valB);
						}
						return sortDesc ? valB - valA : valA - valB;
					});

					const totalCpu = containers.reduce(
						(acc, c) => acc + (isStopped(c) ? 0 : Math.max(0, c.cpu || 0)),
						0
					);
					const totalMem = containers.reduce(
						(acc, c) => acc + (isStopped(c) ? 0 : Math.max(0, c.memory || 0)),
						0
					);
					const totalPids = containers.reduce(
						(acc, c) => acc + (isStopped(c) ? 0 : Math.max(0, c.pids || 0)),
						0
					);

					const matchesQuery =
						!query ||
						(service.name || '').toLowerCase().includes(query) ||
						containers.some(
							(c) =>
								(c.name || '').toLowerCase().includes(query) ||
								(c.image || '').toLowerCase().includes(query)
						);

					return {
						service,
						containers,
						totalCpu,
						totalMem,
						totalPids,
						status: deriveContainerGroupStatus(containers),
						matchesQuery
					};
				})
				// A service with no live container is a stale record, not a workload.
				.filter((sNode) => sNode.containers.length > 0 && sNode.matchesQuery);

			const totalCpu = serviceNodes.reduce((acc, s) => acc + s.totalCpu, 0);
			const totalMem = serviceNodes.reduce((acc, s) => acc + s.totalMem, 0);
			const totalContainers = serviceNodes.reduce((acc, s) => acc + s.containers.length, 0);
			const projectContainers = serviceNodes.flatMap((s) => s.containers);

			const projectMatchesQuery =
				!query || (project.name || '').toLowerCase().includes(query) || serviceNodes.length > 0;

			return {
				project,
				serviceNodes,
				totalCpu,
				totalMem,
				totalContainers,
				status: deriveContainerGroupStatus(projectContainers),
				matchesQuery: projectMatchesQuery
			};
		})
		.filter((pNode) => pNode.serviceNodes.length > 0 && pNode.matchesQuery);

	result.sort((a, b) => {
		const valA: any =
			sortBy === 'cpu' ? a.totalCpu : sortBy === 'memory' ? a.totalMem : a.project.name || '';
		const valB: any =
			sortBy === 'cpu' ? b.totalCpu : sortBy === 'memory' ? b.totalMem : b.project.name || '';
		if (typeof valA === 'string') {
			return sortDesc ? valB.localeCompare(valA) : valA.localeCompare(valB);
		}
		return sortDesc ? valB - valA : valA - valB;
	});

	return result;
}
