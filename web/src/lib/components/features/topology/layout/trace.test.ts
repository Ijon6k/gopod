import { describe, expect, it } from 'bun:test';
import { computeConnectedTrace, computeEdgeTrace, resolveDomainTrace } from './trace';

describe('computeConnectedTrace', () => {
	const nodes = [
		{ id: 'dom-p1', type: 'domain' as const, title: 'portal.example.com' },
		{ id: 'dom-p2', type: 'domain' as const, title: 'admin.example.com' },
		{ id: 'caddy', type: 'proxy' as const, title: 'Caddy Ingress' },
		{ id: 'c-portal', type: 'container' as const, title: 'portal' },
		{ id: 'c-admin', type: 'container' as const, title: 'admin' },
		{ id: 'vol-portal', type: 'volume' as const, title: 'portal_data' },
		{ id: 'c-other', type: 'container' as const, title: 'other' },
		{ id: 'vol-other', type: 'volume' as const, title: 'other_data' }
	];
	const edges = [
		{ id: 'edge-dom-p1-caddy', sourceId: 'dom-p1', targetId: 'caddy', kind: 'ingress' as const },
		{ id: 'edge-dom-p2-caddy', sourceId: 'dom-p2', targetId: 'caddy', kind: 'ingress' as const },
		{
			id: 'edge-caddy-target-p1-c-portal',
			sourceId: 'caddy',
			targetId: 'c-portal',
			label: 'portal.example.com',
			kind: 'ingress' as const
		},
		{
			id: 'edge-caddy-target-p2-c-admin',
			sourceId: 'caddy',
			targetId: 'c-admin',
			label: 'admin.example.com',
			kind: 'ingress' as const
		},
		{ id: 'e5', sourceId: 'c-portal', targetId: 'vol-portal', kind: 'storage' as const },
		{ id: 'e6', sourceId: 'c-other', targetId: 'vol-other', kind: 'storage' as const }
	];

	it('returns empty sets when nothing is selected', () => {
		const res = computeConnectedTrace(null, edges, nodes);
		expect(res.nodeIds.size).toBe(0);
		expect(res.edgeIds.size).toBe(0);
	});

	it('scopes trace through proxy hub strictly to the selected domain route', () => {
		const res = computeConnectedTrace('dom-p1', edges, nodes);
		expect(res.nodeIds.has('dom-p1')).toBe(true);
		expect(res.nodeIds.has('caddy')).toBe(true);
		expect(res.nodeIds.has('c-portal')).toBe(true);
		expect(res.nodeIds.has('vol-portal')).toBe(true);
		// Must NOT fan out through Caddy to unrelated admin/other routes
		expect(res.nodeIds.has('dom-p2')).toBe(false);
		expect(res.nodeIds.has('c-admin')).toBe(false);
		expect(res.edgeIds.has('edge-caddy-target-p2-c-admin')).toBe(false);
		expect(res.nodeIds.has('c-other')).toBe(false);
		expect(res.edgeIds.has('e6')).toBe(false);
	});

	it('traces a directly clicked cable end-to-end without fanning out', () => {
		const res = computeEdgeTrace('edge-caddy-target-p1-c-portal', edges, nodes);
		expect(res.nodeIds.has('dom-p1')).toBe(true);
		expect(res.nodeIds.has('caddy')).toBe(true);
		expect(res.nodeIds.has('c-portal')).toBe(true);
		expect(res.nodeIds.has('vol-portal')).toBe(true);
		expect(res.nodeIds.has('dom-p2')).toBe(false);
		expect(res.nodeIds.has('c-admin')).toBe(false);
		expect(res.edgeIds.has('edge-dom-p1-caddy')).toBe(true);
		expect(res.edgeIds.has('edge-dom-p2-caddy')).toBe(false);
	});

	it('traces merged multi-domain caddy->container cables accurately in both directions', () => {
		const mergedNodes = [
			{ id: 'dom-dom-2aeaa16d', type: 'domain' as const, title: 's3console.seise.my.id' },
			{ id: 'dom-dom-97f7c5d9', type: 'domain' as const, title: 's3.seise.my.id' },
			{ id: 'dom-other', type: 'domain' as const, title: 'other.seise.my.id' },
			{ id: 'caddy-gateway', type: 'proxy' as const, title: 'Caddy Ingress' },
			{ id: 'c-rustfs', type: 'container' as const, title: 'rustfs-1' },
			{ id: 'vol-rustfs', type: 'volume' as const, title: 'rustfs_data' },
			{ id: 'c-other', type: 'container' as const, title: 'other-1' }
		];
		const mergedEdges = [
			{
				id: 'edge-dom-dom-2aeaa16d-caddy',
				sourceId: 'dom-dom-2aeaa16d',
				targetId: 'caddy-gateway',
				routeDomainIds: ['dom-2aeaa16d'],
				routeHostnames: ['s3console.seise.my.id'],
				kind: 'ingress' as const
			},
			{
				id: 'edge-dom-dom-97f7c5d9-caddy',
				sourceId: 'dom-dom-97f7c5d9',
				targetId: 'caddy-gateway',
				routeDomainIds: ['dom-97f7c5d9'],
				routeHostnames: ['s3.seise.my.id'],
				kind: 'ingress' as const
			},
			{
				id: 'edge-dom-other-caddy',
				sourceId: 'dom-other',
				targetId: 'caddy-gateway',
				routeDomainIds: ['other'],
				routeHostnames: ['other.seise.my.id'],
				kind: 'ingress' as const
			},
			{
				id: 'edge-caddy-target-dom-2aeaa16d-c-rustfs',
				sourceId: 'caddy-gateway',
				targetId: 'c-rustfs',
				label: 's3console.seise.my.id + s3.seise.my.id',
				routeDomainIds: ['dom-2aeaa16d', 'dom-97f7c5d9'],
				routeHostnames: ['s3console.seise.my.id', 's3.seise.my.id'],
				kind: 'ingress' as const
			},
			{
				id: 'edge-caddy-target-other-c-other',
				sourceId: 'caddy-gateway',
				targetId: 'c-other',
				label: 'other.seise.my.id',
				routeDomainIds: ['other'],
				routeHostnames: ['other.seise.my.id'],
				kind: 'ingress' as const
			},
			{
				id: 'edge-c-rustfs-vol',
				sourceId: 'c-rustfs',
				targetId: 'vol-rustfs',
				kind: 'storage' as const
			}
		];

		// Second domain must still traverse merged cable without highlighting unrelated routes
		const secondDom = computeConnectedTrace('dom-dom-97f7c5d9', mergedEdges, mergedNodes);
		expect(secondDom.nodeIds.has('c-rustfs')).toBe(true);
		expect(secondDom.nodeIds.has('vol-rustfs')).toBe(true);
		expect(secondDom.edgeIds.has('edge-caddy-target-dom-2aeaa16d-c-rustfs')).toBe(true);
		expect(secondDom.nodeIds.has('dom-dom-2aeaa16d')).toBe(false);
		expect(secondDom.nodeIds.has('c-other')).toBe(false);

		// Clicking container traces back upstream to BOTH domains sharing the merged cable
		const fromContainer = computeConnectedTrace('c-rustfs', mergedEdges, mergedNodes);
		expect(fromContainer.nodeIds.has('dom-dom-2aeaa16d')).toBe(true);
		expect(fromContainer.nodeIds.has('dom-dom-97f7c5d9')).toBe(true);
		expect(fromContainer.nodeIds.has('dom-other')).toBe(false);

		// Clicking merged cable highlights BOTH domains, container, and volume
		const fromCable = computeEdgeTrace(
			'edge-caddy-target-dom-2aeaa16d-c-rustfs',
			mergedEdges,
			mergedNodes
		);
		expect(fromCable.nodeIds.has('dom-dom-2aeaa16d')).toBe(true);
		expect(fromCable.nodeIds.has('dom-dom-97f7c5d9')).toBe(true);
		expect(fromCable.nodeIds.has('c-rustfs')).toBe(true);
		expect(fromCable.nodeIds.has('vol-rustfs')).toBe(true);
		expect(fromCable.nodeIds.has('dom-other')).toBe(false);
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
