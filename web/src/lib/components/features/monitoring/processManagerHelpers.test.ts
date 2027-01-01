import { describe, expect, it } from 'bun:test';
import type { Container, Project, Service } from '../../../types';
import {
	buildProjectTree,
	deriveContainerGroupStatus,
	isActive,
	isInfraContainer,
	isStopped,
	managedContainers
} from './processManagerHelpers';

function container(overrides: Partial<Container>): Container {
	return {
		id: 'c1',
		name: 'app',
		image: 'nginx:latest',
		status: 'running',
		...overrides
	} as Container;
}

describe('workload container counting', () => {
	it('classifies running/healthy as active and exited/paused/created as stopped', () => {
		expect(isActive(container({ status: 'running' }))).toBe(true);
		expect(isActive(container({ status: 'healthy' }))).toBe(true);
		expect(isStopped(container({ status: 'exited' as any }))).toBe(true);
		expect(isStopped(container({ status: 'paused' as any }))).toBe(true);
		expect(isStopped(container({ status: 'created' as any }))).toBe(true);
		expect(isActive(container({ status: 'exited' as any }))).toBe(false);
	});

	it('excludes Podman infra/pause containers from both active and stopped counts', () => {
		const infra = container({ name: 'gopod-infra', image: 'localhost/podman-pause:5.4' });
		expect(isInfraContainer(infra)).toBe(true);
		expect(isActive(infra)).toBe(false);
		expect(isStopped(infra)).toBe(false);
	});

	it('keeps summary active/stopped counts derived from the same managed workload list', () => {
		const list = [
			container({ id: '1', name: 'web', status: 'running' }),
			container({ id: '2', name: 'migrate', status: 'exited' as any }),
			container({
				id: '3',
				name: 'gopod-infra',
				image: 'localhost/podman-pause:5.4',
				status: 'running'
			})
		];
		const managed = managedContainers(list);
		expect(managed).toHaveLength(2);
		expect(managed.filter(isActive)).toHaveLength(1);
		expect(managed.filter(isStopped)).toHaveLength(1);
	});
});

describe('workload tree live status derivation', () => {
	const project = {
		id: 'p1',
		name: 'Demo',
		description: 'Demo project',
		status: 'running',
		services: [],
		domains: [],
		cpu: 0,
		memory: 0,
		memoryTotal: 0,
		createdAt: ''
	} as Project;

	const services: Service[] = [
		{
			id: 's-running',
			projectId: 'p1',
			name: 'web',
			type: 'image',
			status: 'stopped',
			source: 'local',
			port: 80,
			cpu: 0,
			memory: 0,
			restartPolicy: 'unless-stopped',
			health: 'healthy',
			replicas: 1,
			envVars: [],
			deployments: [],
			createdAt: ''
		} as Service,
		{
			id: 's-ghost',
			projectId: 'p1',
			name: 'old-agent',
			type: 'image',
			status: 'stopped',
			source: 'local',
			port: 80,
			cpu: 0,
			memory: 0,
			restartPolicy: 'unless-stopped',
			health: 'healthy',
			replicas: 1,
			envVars: [],
			deployments: [],
			createdAt: ''
		} as Service,
		{
			id: 's-mixed',
			projectId: 'p1',
			name: 'workers',
			type: 'compose',
			status: 'running',
			source: 'local',
			port: 0,
			cpu: 0,
			memory: 0,
			restartPolicy: 'unless-stopped',
			health: 'healthy',
			replicas: 2,
			envVars: [],
			deployments: [],
			createdAt: ''
		} as Service
	];

	const containers = [
		container({
			id: 'c-web',
			name: 'web',
			projectId: 'p1',
			serviceId: 's-running',
			status: 'running'
		}),
		container({
			id: 'c-w1',
			name: 'worker-1',
			projectId: 'p1',
			serviceId: 's-mixed',
			status: 'running'
		}),
		container({
			id: 'c-w2',
			name: 'worker-2',
			projectId: 'p1',
			serviceId: 's-mixed',
			status: 'exited' as any
		})
	];

	it('derives running, degraded and stopped from live containers', () => {
		expect(deriveContainerGroupStatus([])).toBe('stopped');
		expect(deriveContainerGroupStatus([container({ status: 'running' })])).toBe('running');
		expect(
			deriveContainerGroupStatus([
				container({ id: 'a', status: 'running' }),
				container({ id: 'b', status: 'exited' as any })
			])
		).toBe('degraded');
	});

	it('excludes ghost services without containers and derives project status live', () => {
		const tree = buildProjectTree([project], containers, () => services, '', false, 'cpu', true);
		expect(tree).toHaveLength(1);
		const node = tree[0];
		expect(node.status).toBe('degraded');
		expect(node.serviceNodes.map((s) => s.service.name)).toEqual(['web', 'workers']);
		expect(node.serviceNodes.find((s) => s.service.name === 'web')?.status).toBe('running');
		expect(node.serviceNodes.find((s) => s.service.name === 'workers')?.status).toBe('degraded');
	});
});
