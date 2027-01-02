import { describe, expect, test } from 'bun:test';
import type { Container, Deployment, Project, Service } from '$lib/types';
import {
	buildSparkline,
	detectHomeIncidents,
	rankHomeProjects,
	recentDeploymentsList
} from './home-helpers';

const baseContainer = (overrides: Partial<Container> = {}): Container => ({
	id: 'ctr-1',
	name: 'app-worker-1',
	projectId: 'proj-1',
	serviceId: 'svc-1',
	serviceName: 'app',
	image: 'ghcr.io/example/app:latest',
	status: 'running',
	cpu: 1,
	memory: 64,
	ports: '—',
	...overrides
});

const baseDeployment = (overrides: Partial<Deployment> = {}): Deployment => ({
	id: 'dep-1',
	projectId: 'proj-1',
	serviceId: 'svc-1',
	serviceName: 'api',
	status: 'success',
	commitMessage: 'ok',
	duration: '12s',
	startedAt: '2027-01-02T04:00:00Z',
	...overrides
});

const baseProject = (overrides: Partial<Project> = {}): Project => ({
	id: 'proj-1',
	name: 'Alpha',
	description: '',
	status: 'running',
	services: [],
	domains: [],
	cpu: 0,
	memory: 0,
	memoryTotal: 0,
	createdAt: '2026-12-01T00:00:00Z',
	...overrides
});

const baseService = (overrides: Partial<Service> = {}): Service => ({
	id: 'svc-1',
	projectId: 'proj-1',
	name: 'api',
	type: 'compose',
	status: 'running',
	cpu: 0,
	memory: 0,
	replicas: 1,
	envVars: [],
	createdAt: '2026-12-01T00:00:00Z',
	...overrides
});

describe('detectHomeIncidents', () => {
	const now = Date.parse('2027-01-02T05:00:00Z');

	test('ignores exited containers with exitCode 0 regardless of name', () => {
		const res = detectHomeIncidents(
			{
				containers: [
					baseContainer({
						id: 'c1',
						name: 'schema-init-job',
						status: 'stopped',
						rawState: 'exited',
						exited: true,
						exitCode: 0,
						uptime: 'Exited (0) 3 minutes ago'
					})
				],
				services: [],
				deployments: [],
				projects: []
			},
			now
		);
		expect(res).toHaveLength(0);
	});

	test('ignores one-shot containers with restartPolicy no when no non-zero exit', () => {
		const res = detectHomeIncidents(
			{
				containers: [
					baseContainer({
						id: 'c2',
						name: 'seed-task',
						status: 'stopped',
						rawState: 'exited',
						exited: true,
						restartPolicy: 'no',
						uptime: 'Exited 5 minutes ago'
					})
				],
				services: [],
				deployments: [],
				projects: []
			},
			now
		);
		expect(res).toHaveLength(0);
	});

	test('flags unexpected non-zero exit, OOMKilled, unhealthy, and restarting', () => {
		const res = detectHomeIncidents(
			{
				containers: [
					baseContainer({
						id: 'c-exit',
						name: 'worker-crash',
						serviceId: 'svc-a',
						status: 'stopped',
						rawState: 'exited',
						exited: true,
						exitCode: 1,
						exitedAt: '2027-01-02T04:50:00Z'
					}),
					baseContainer({
						id: 'c-oom',
						name: 'cache-oom',
						serviceId: 'svc-b',
						status: 'stopped',
						rawState: 'exited',
						exited: true,
						oomKilled: true,
						exitCode: 137,
						exitedAt: '2027-01-02T04:55:00Z'
					}),
					baseContainer({
						id: 'c-unhealthy',
						name: 'web-bad',
						serviceId: 'svc-c',
						health: 'unhealthy'
					}),
					baseContainer({
						id: 'c-restarting',
						name: 'loop-svc',
						serviceId: 'svc-d',
						health: 'restarting',
						restarts: 4
					})
				],
				services: [],
				deployments: [],
				projects: []
			},
			now
		);

		expect(res.map((r) => r.type).sort()).toEqual(['exited', 'oom', 'restarting', 'unhealthy']);
		expect(res.find((r) => r.type === 'oom')?.fingerprint).toBe('oom:svc-b:2027-01-02T04:55:00Z');
		expect(res.find((r) => r.type === 'exited')?.fingerprint).toBe(
			'exited:svc-a:2027-01-02T04:50:00Z'
		);
		expect(res.find((r) => r.type === 'unhealthy')?.href).toBe(
			'/projects/proj-1/services/svc-c?tab=logs'
		);
		// Critical items must sort before warning items.
		expect(res[res.length - 1].type).toBe('restarting');
	});

	test('flags only latest failed deployment and changes fingerprint on new failure', () => {
		const res = detectHomeIncidents(
			{
				containers: [],
				services: [baseService({ id: 'svc-1', status: 'running' })],
				deployments: [
					baseDeployment({
						id: 'dep-old-fail',
						serviceId: 'svc-1',
						status: 'failed',
						startedAt: '2027-01-02T03:00:00Z'
					}),
					baseDeployment({
						id: 'dep-new-ok',
						serviceId: 'svc-1',
						status: 'success',
						startedAt: '2027-01-02T04:00:00Z'
					}),
					baseDeployment({
						id: 'dep-fail-1',
						serviceId: 'svc-2',
						status: 'failed',
						version: '#42',
						startedAt: '2027-01-02T04:10:00Z'
					})
				],
				projects: [baseProject()]
			},
			now
		);
		expect(res).toHaveLength(1);
		expect(res[0].fingerprint).toBe('deployment:svc-2:dep-fail-1');

		const resNext = detectHomeIncidents(
			{
				containers: [],
				services: [],
				deployments: [
					baseDeployment({
						id: 'dep-fail-2',
						serviceId: 'svc-2',
						status: 'failed',
						startedAt: '2027-01-02T04:30:00Z'
					})
				],
				projects: [baseProject()]
			},
			now
		);
		expect(resNext[0].fingerprint).not.toBe(res[0].fingerprint);
	});
});

describe('rankHomeProjects', () => {
	test('sorts failed first, then degraded, then most recently active and caps at 6', () => {
		const projects = Array.from({ length: 8 }, (_, i) =>
			baseProject({
				id: `p-${i}`,
				name: `Project ${i}`,
				createdAt: `2026-12-0${i + 1}T00:00:00Z`
			})
		);
		const services = [
			baseService({ id: 's-deg', projectId: 'p-1', status: 'degraded' }),
			baseService({ id: 's-fail', projectId: 'p-2', status: 'failed' }),
			baseService({
				id: 's-recent',
				projectId: 'p-0',
				status: 'running',
				updatedAt: '2027-01-02T04:59:00Z'
			})
		];
		const { visible, total } = rankHomeProjects(projects, services, [], [], 6);
		expect(total).toBe(8);
		expect(visible).toHaveLength(6);
		expect(visible[0].project.id).toBe('p-2');
		expect(visible[1].project.id).toBe('p-1');
		expect(visible[2].project.id).toBe('p-0');
	});
});

describe('recentDeploymentsList & buildSparkline', () => {
	test('orders deployments newest first and limits count', () => {
		const deps = [
			baseDeployment({ id: 'd1', startedAt: '2027-01-01T00:00:00Z' }),
			baseDeployment({ id: 'd3', startedAt: '2027-01-02T03:00:00Z' }),
			baseDeployment({ id: 'd2', startedAt: '2027-01-02T01:00:00Z' })
		];
		expect(recentDeploymentsList(deps, 2).map((d) => d.id)).toEqual(['d3', 'd2']);
	});

	test('builds valid SVG paths for empty, single, flat, and multi-point series', () => {
		expect(buildSparkline([]).hasSeries).toBe(false);
		expect(buildSparkline([{ value: 5 }]).hasSeries).toBe(false);
		const flat = buildSparkline([{ value: 10 }, { value: 10 }]);
		expect(flat.hasSeries).toBe(true);
		expect(flat.linePath.includes('NaN')).toBe(false);
		const multi = buildSparkline([{ value: 10 }, { value: 40 }, { value: 25 }]);
		expect(multi.hasSeries).toBe(true);
		expect(multi.areaPath.startsWith('M ')).toBe(true);
		expect(multi.linePath.includes('NaN')).toBe(false);
	});
});
