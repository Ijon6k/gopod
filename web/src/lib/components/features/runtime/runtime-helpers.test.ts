import { describe, expect, it } from 'bun:test';
import {
	filterAndSortContainers,
	filterAndSortImages,
	filterAndSortNetworks,
	filterAndSortPods,
	filterAndSortQuadlets,
	filterAndSortVolumes,
	parseSizeBytes
} from './runtime-helpers';
import type { Container, Image, Network, Pod, QuadletUnit, Volume } from '$lib/types';

describe('runtime-helpers', () => {
	it('parses human byte sizes for image and volume sorting', () => {
		expect(parseSizeBytes('512 MB')).toBeGreaterThan(parseSizeBytes('120 KB'));
		expect(parseSizeBytes('1.5 GiB')).toBeGreaterThan(parseSizeBytes('900 MiB'));
		expect(parseSizeBytes('—')).toBe(0);
	});

	it('filters and sorts containers by query, managed state, and status', () => {
		const rows: Container[] = [
			{
				id: '1',
				name: 'zeta-app',
				projectId: 'p1',
				serviceId: 's1',
				serviceName: 'api',
				image: 'nginx:alpine',
				status: 'running',
				cpu: 1,
				memory: 10,
				ports: '',
				labels: { 'io.gopod.service': 's1' }
			},
			{
				id: '2',
				name: 'alpha-ext',
				projectId: '',
				serviceId: '',
				image: 'redis:7',
				status: 'stopped',
				cpu: 0,
				memory: 0,
				ports: ''
			}
		];
		expect(filterAndSortContainers(rows, 'redis', 'all', 'name', 'asc').map((r) => r.id)).toEqual([
			'2'
		]);
		expect(filterAndSortContainers(rows, '', 'managed', 'name', 'asc').map((r) => r.id)).toEqual([
			'1'
		]);
		expect(filterAndSortContainers(rows, '', 'external', 'name', 'asc').map((r) => r.id)).toEqual([
			'2'
		]);
		expect(filterAndSortContainers(rows, '', 'all', 'name', 'asc').map((r) => r.id)).toEqual([
			'2',
			'1'
		]);
		expect(filterAndSortContainers(rows, '', 'running', 'name', 'desc').map((r) => r.id)).toEqual([
			'1'
		]);
	});

	it('filters and sorts images, volumes, networks, pods, and quadlets', () => {
		const imgs: Image[] = [
			{ id: 'i1', name: 'nginx', tag: 'latest', size: '50 MB', usedBy: 'web' },
			{ id: 'i2', name: '<none>', tag: '<none>', size: '2 GB', usedBy: '' }
		];
		expect(filterAndSortImages(imgs, '', 'dangling', 'name', 'asc').map((r) => r.id)).toEqual([
			'i2'
		]);
		expect(filterAndSortImages(imgs, '', 'in_use', 'name', 'asc').map((r) => r.id)).toEqual(['i1']);
		expect(filterAndSortImages(imgs, '', 'all', 'size', 'desc').map((r) => r.id)).toEqual([
			'i2',
			'i1'
		]);

		const vols: Volume[] = [
			{
				id: 'v1',
				name: 'db-data',
				serviceId: 's1',
				size: '100 MB',
				status: 'mounted',
				inUse: true,
				labels: { 'io.gopod.project': 'p1' }
			},
			{
				id: 'v2',
				name: 'old-cache',
				serviceId: '',
				size: '10 MB',
				status: 'unmounted',
				inUse: false
			}
		];
		expect(filterAndSortVolumes(vols, '', 'unused', 'name', 'asc').map((r) => r.id)).toEqual([
			'v2'
		]);
		expect(filterAndSortVolumes(vols, '', 'managed', 'name', 'asc').map((r) => r.id)).toEqual([
			'v1'
		]);

		const nets: Network[] = [
			{
				id: 'n1',
				name: 'podman',
				driver: 'bridge',
				projects: [],
				subnet: '',
				gateway: '',
				containers: 1
			},
			{
				id: 'n2',
				name: 'gopod-net',
				driver: 'bridge',
				projects: [],
				subnet: '10.89.0.0/24',
				gateway: '10.89.0.1',
				containers: 5
			}
		];
		expect(filterAndSortNetworks(nets, '', 'builtin', 'name', 'asc').map((r) => r.id)).toEqual([
			'n1'
		]);
		expect(
			filterAndSortNetworks(nets, '', 'managed', 'containers', 'desc').map((r) => r.id)
		).toEqual(['n2']);

		const pods: Pod[] = [
			{ id: 'p1', name: 'web-pod', containers: ['a', 'b'], status: 'running' },
			{ id: 'p2', name: 'job-pod', containers: ['c'], status: 'degraded' }
		];
		expect(filterAndSortPods(pods, '', 'degraded', 'name', 'asc').map((r) => r.id)).toEqual(['p2']);
		expect(filterAndSortPods(pods, '', 'all', 'containers', 'desc').map((r) => r.id)).toEqual([
			'p1',
			'p2'
		]);

		const quadlets: QuadletUnit[] = [
			{
				name: 'api.container',
				unitName: 'api.service',
				type: 'container',
				path: '/x',
				status: 'active',
				content: ''
			},
			{
				name: 'db.container',
				unitName: 'db.service',
				type: 'container',
				path: '/y',
				status: 'failed',
				content: ''
			}
		];
		expect(
			filterAndSortQuadlets(quadlets, 'db', 'failed', 'name', 'asc').map((q) => q.name)
		).toEqual(['db.container']);
	});
});
