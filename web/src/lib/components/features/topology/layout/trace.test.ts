import { describe, expect, it } from 'bun:test';
import { computeConnectedTrace, resolveDomainTrace } from './trace';

describe('computeConnectedTrace', () => {
	const edges = [
		{ id: 'e1', sourceId: 'dom-portal', targetId: 'caddy' },
		{ id: 'e2', sourceId: 'dom-admin', targetId: 'caddy' },
		{ id: 'e3', sourceId: 'caddy', targetId: 'c-portal' },
		{ id: 'e4', sourceId: 'caddy', targetId: 'c-admin' },
		{ id: 'e5', sourceId: 'c-portal', targetId: 'vol-portal' },
		{ id: 'e6', sourceId: 'c-other', targetId: 'vol-other' }
	];

	it('returns empty sets when nothing is selected', () => {
		const res = computeConnectedTrace(null, edges);
		expect(res.nodeIds.size).toBe(0);
		expect(res.edgeIds.size).toBe(0);
	});

	it('traces downstream and upstream strictly along connected components', () => {
		const res = computeConnectedTrace('dom-portal', edges);
		expect(res.nodeIds.has('dom-portal')).toBe(true);
		expect(res.nodeIds.has('caddy')).toBe(true);
		expect(res.nodeIds.has('c-portal')).toBe(true);
		expect(res.nodeIds.has('vol-portal')).toBe(true);
		expect(res.nodeIds.has('c-other')).toBe(false);
		expect(res.nodeIds.has('vol-other')).toBe(false);
		// Downstream walk from caddy does not walk back up into unrelated dom-admin
		expect(res.edgeIds.has('e2')).toBe(false);
		expect(res.edgeIds.has('e6')).toBe(false);
	});
});

describe('resolveDomainTrace', () => {
	it('resolves project, service, and specific target container metadata', () => {
		const projects: any[] = [{ id: 'p1', name: 'codeva' }];
		const services: any[] = [
			{ id: 's1', projectId: 'p1', name: 'codeva-stack', status: 'running' }
		];
		const containers: any[] = [
			{
				id: 'c1',
				name: 'codeva-s1-portal-1',
				serviceId: 's1',
				status: 'running',
				labels: { 'com.docker.compose.service': 'portal' }
			},
			{
				id: 'c2',
				name: 'codeva-s1-admin-1',
				serviceId: 's1',
				status: 'stopped',
				labels: { 'com.docker.compose.service': 'admin' }
			}
		];

		const trace = resolveDomainTrace(
			{ projectId: 'p1', serviceId: 's1', targetContainer: 'admin', containerPort: 3001 },
			projects,
			services,
			containers
		);

		expect(trace.project?.name).toBe('codeva');
		expect(trace.service?.name).toBe('codeva-stack');
		expect(trace.targetContainer?.name).toBe('codeva-s1-admin-1');
		expect(trace.containerPort).toBe(3001);
		expect(trace.liveStatus).toBe('stopped');
	});
});
