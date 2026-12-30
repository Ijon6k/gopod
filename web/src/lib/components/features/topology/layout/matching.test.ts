import { describe, expect, it } from 'bun:test';
import { isNodeStopped, resolveDomainTargetContainer } from './matching';

describe('isNodeStopped', () => {
	it('classifies stopped, exited, offline, failed, and unhealthy as stopped', () => {
		expect(isNodeStopped('stopped')).toBe(true);
		expect(isNodeStopped('exited')).toBe(true);
		expect(isNodeStopped('offline')).toBe(true);
		expect(isNodeStopped('failed')).toBe(true);
		expect(isNodeStopped('unhealthy')).toBe(true);
		expect(isNodeStopped('running')).toBe(false);
		expect(isNodeStopped('active')).toBe(false);
		expect(isNodeStopped(undefined)).toBe(false);
	});
});

describe('resolveDomainTargetContainer', () => {
	const containers: any[] = [
		{
			id: 'c-portal',
			name: 'codeva-stack-portal-1',
			serviceId: 'svc-stack',
			status: 'running',
			labels: { 'com.docker.compose.service': 'portal', 'io.gopod.service': 'svc-stack' }
		},
		{
			id: 'c-admin',
			name: 'codeva-stack-admin-1',
			serviceId: 'svc-stack',
			status: 'running',
			labels: { 'com.docker.compose.service': 'admin', 'io.gopod.service': 'svc-stack' }
		},
		{
			id: 'c-caddy',
			name: 'codeva-stack-caddy-1',
			serviceId: 'svc-stack',
			status: 'running',
			labels: { 'io.gopod.service': 'svc-stack' }
		}
	];

	const idMap = new Map<string, string>([
		['c-portal', 'container-c-portal'],
		['codeva-stack-portal-1', 'container-c-portal'],
		['c-admin', 'container-c-admin'],
		['codeva-stack-admin-1', 'container-c-admin'],
		['c-caddy', 'container-c-caddy'],
		['codeva-stack-caddy-1', 'container-c-caddy']
	]);
	const firstMap = new Map<string, string>([['svc-stack', 'container-c-portal']]);
	const groupMap = new Map<string, any>([['svc-stack', { id: 'group-svc-stack' }]]);

	it('routes portal and admin domains to their distinct target containers via compose label', () => {
		expect(
			resolveDomainTargetContainer(
				{ serviceId: 'svc-stack', targetContainer: 'admin' },
				containers,
				idMap,
				firstMap,
				groupMap
			)
		).toBe('container-c-admin');

		expect(
			resolveDomainTargetContainer(
				{ serviceId: 'svc-stack', targetContainer: 'portal' },
				containers,
				idMap,
				firstMap,
				groupMap
			)
		).toBe('container-c-portal');
	});

	it('matches runner-suffixed container name when compose service label is absent', () => {
		expect(
			resolveDomainTargetContainer(
				{ serviceId: 'svc-stack', targetContainer: 'caddy' },
				containers,
				idMap,
				firstMap,
				groupMap
			)
		).toBe('container-c-caddy');
	});

	it('falls back to first container when targetContainer is missing or deleted', () => {
		expect(
			resolveDomainTargetContainer(
				{ serviceId: 'svc-stack', targetContainer: 'deleted-svc' },
				containers,
				idMap,
				firstMap,
				groupMap
			)
		).toBe('container-c-portal');

		expect(
			resolveDomainTargetContainer(
				{ serviceId: 'svc-stack', targetContainer: undefined },
				containers,
				idMap,
				firstMap,
				groupMap
			)
		).toBe('container-c-portal');
	});
});
