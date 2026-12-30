import { describe, expect, it } from 'bun:test';
import { discoverGroupedHostPorts } from './host-ports';

describe('discoverGroupedHostPorts', () => {
	it('groups multiple public ports targeting the same container into one compact node', () => {
		const services: any[] = [{ id: 'svc-1', name: 'codeva', type: 'compose' }];
		const containers: any[] = [
			{
				id: 'c-caddy',
				name: 'codeva-caddy-1',
				serviceId: 'svc-1',
				ports: '0.0.0.0:5080:80/tcp, 0.0.0.0:5443:443/tcp'
			}
		];
		const idMap = new Map<string, string>([['c-caddy', 'container-c-caddy']]);

		const result = discoverGroupedHostPorts(containers, [], idMap, services, new Set(['svc-1']));
		expect(result).toHaveLength(1);
		expect(result[0].title).toBe('0.0.0.0 · :5080, :5443');
		expect(result[0].monoDetail).toBe('2 ports');
		expect(result[0].isPublic).toBe(true);
		expect(result[0].bindings).toHaveLength(2);
	});

	it('excludes loopback ports already fronted by a domain on the same service', () => {
		const services: any[] = [{ id: 'svc-web', name: 'web', type: 'image' }];
		const containers: any[] = [
			{
				id: 'c-web',
				name: 'web-1',
				serviceId: 'svc-web',
				ports: '127.0.0.1:3000:3000/tcp, 0.0.0.0:9005:9000/tcp'
			}
		];
		const domains: any[] = [{ serviceId: 'svc-web', containerPort: 3000 }];
		const idMap = new Map<string, string>([['c-web', 'container-c-web']]);

		const result = discoverGroupedHostPorts(
			containers,
			domains,
			idMap,
			services,
			new Set(['svc-web'])
		);
		expect(result).toHaveLength(1);
		expect(result[0].title).toBe('0.0.0.0:9005');
		expect(result[0].bindings[0].containerPort).toBe(9000);
	});
});
