import { describe, it, expect } from 'bun:test';
import {
	computeGlobalLayout,
	computeProjectFocusLayout,
	computeTopologyStructureKey,
	parseContainerPorts
} from '../layout';

const baseServer: any = {
	id: 'srv-1',
	ip: '127.0.0.1',
	os: 'Fedora Linux',
	status: 'online'
};

describe('parseContainerPorts', () => {
	it('parses comma-separated bindings, loopback IPs, IPv6, and deduplicates', () => {
		const parsed = parseContainerPorts(
			'18401:80/tcp, 127.0.0.1:8080->8080/tcp, 18401:80/tcp, [::1]:5432:5432/udp, invalid:99999:80'
		);
		expect(parsed).toEqual([
			{ hostIp: '0.0.0.0', hostPort: 18401, containerPort: 80, protocol: 'tcp' },
			{ hostIp: '127.0.0.1', hostPort: 8080, containerPort: 8080, protocol: 'tcp' },
			{ hostIp: '::1', hostPort: 5432, containerPort: 5432, protocol: 'udp' }
		]);
	});
});

describe('computeGlobalLayout', () => {
	it('emits global tier metadata above project groups, multi-domain labels, and wan-bottom direct ports', () => {
		const projects: any[] = [
			{ id: 'p1', name: 'my-app', status: 'running', cpu: 1.5, memory: 256 }
		];
		const services: any[] = [
			{
				id: 's-internal',
				projectId: 'p1',
				name: 'worker',
				type: 'application',
				status: 'stopped',
				port: 0
			},
			{
				id: 's-direct',
				projectId: 'p1',
				name: 'tes-aje',
				type: 'quadlet',
				status: 'stopped',
				port: 80,
				hostPort: 8080
			},
			{
				id: 's-web',
				projectId: 'p1',
				name: 'taskure',
				type: 'compose',
				status: 'running',
				port: 3000
			}
		];
		const domains: any[] = [
			{
				id: 'd1',
				projectId: 'p1',
				serviceId: 's-web',
				hostname: 'a.localhost',
				tls: true,
				status: 'active'
			},
			{
				id: 'd2',
				projectId: 'p1',
				serviceId: 's-web',
				hostname: 'b.localhost',
				tls: false,
				status: 'active'
			}
		];

		const graph = computeGlobalLayout({ projects, services, domains, server: baseServer });
		expect(graph.viewKind).toBe('global');
		expect(graph.tiers.map((t) => t.label)).toEqual([
			'Public network',
			'Reverse proxy',
			'Projects & services'
		]);

		const groupNode = graph.nodes.find((n) => n.id === 'group-project-p1')!;
		expect(groupNode.y).toBeGreaterThanOrEqual(88);

		// Domain-routed service ordered before internal & direct-port inside group
		const children = graph.nodes
			.filter((n) => n.parentId === groupNode.id)
			.sort((a, b) => a.y - b.y);
		expect(children.map((c) => c.serviceId)).toEqual(['s-web', 's-internal', 's-direct']);

		const ingressEdge = graph.edges.find((e) => e.id === 'edge-caddy-svc-s-web')!;
		expect(ingressEdge.label).toBe('a.localhost + b.localhost');

		const directEdge = graph.edges.find((e) => e.id === 'edge-wan-svc-s-direct')!;
		expect(directEdge.sourceHandle).toBe('wan-bottom');
		expect(directEdge.kind).toBe('direct-port');
	});
});

describe('computeProjectFocusLayout', () => {
	it('returns empty valid graph when no matching project exists', () => {
		const graph = computeProjectFocusLayout({
			projectId: 'missing',
			projects: [],
			services: [],
			containers: [],
			pods: [],
			domains: [],
			volumes: [],
			networks: [],
			server: baseServer
		});
		expect(graph.viewKind).toBe('project');
		expect(graph.nodes).toHaveLength(0);
	});

	it('avoids stacking multiple volumes attached to the same service and links stopped service fallback', () => {
		const projects: any[] = [{ id: 'p1', name: 'my-app', status: 'running', cpu: 0, memory: 0 }];
		const services: any[] = [
			{
				id: 's-db',
				projectId: 'p1',
				name: 'postgres',
				type: 'database',
				status: 'stopped',
				port: 5432
			}
		];
		const volumes: any[] = [
			{ id: 'v1', projectId: 'p1', serviceId: 's-db', name: 'pg-data', driver: 'local' },
			{ id: 'v2', projectId: 'p1', serviceId: 's-db', name: 'pg-wal', driver: 'local' }
		];

		const graph = computeProjectFocusLayout({
			projectId: 'p1',
			projects,
			services,
			containers: [],
			pods: [],
			domains: [],
			volumes,
			networks: [],
			server: baseServer
		});

		expect(graph.viewKind).toBe('project');
		const volNodes = graph.nodes.filter((n) => n.type === 'volume').sort((a, b) => a.y - b.y);
		expect(volNodes).toHaveLength(2);
		expect(volNodes[1].y).toBeGreaterThanOrEqual(volNodes[0].y + volNodes[0].height);

		const storageEdges = graph.edges.filter((e) => e.kind === 'storage');
		expect(storageEdges).toHaveLength(2);
	});
});

describe('computeTopologyStructureKey', () => {
	it('changes when domain TLS, service ports, or volumes change', () => {
		const base: any = {
			projects: [{ id: 'p1', name: 'app', status: 'running', servicesCount: 1, cpu: 0, memory: 0 }],
			services: [
				{ id: 's1', projectId: 'p1', name: 'web', type: 'application', status: 'running', port: 80 }
			],
			containers: [],
			pods: [],
			domains: [
				{
					id: 'd1',
					projectId: 'p1',
					serviceId: 's1',
					hostname: 'a.localhost',
					tls: false,
					status: 'active',
					proxyPort: 80,
					containerPort: 80
				}
			],
			volumes: [],
			server: baseServer,
			viewMode: 'global'
		};
		const k1 = computeTopologyStructureKey(base);
		const k2 = computeTopologyStructureKey({
			...base,
			domains: [{ ...base.domains[0], tls: true }]
		});
		const k3 = computeTopologyStructureKey({
			...base,
			services: [{ ...base.services[0], hostPort: 8080 }]
		});
		expect(k1).not.toBe(k2);
		expect(k1).not.toBe(k3);
	});
});
