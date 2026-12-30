import { describe, expect, it } from 'bun:test';
import { cleanHostname, isLoopbackHost, getDomainUrl } from './domain';

describe('domain utils', () => {
	it('normalizes scheme, uppercase, path, and port', () => {
		expect(cleanHostname('  HTTPS://API.Example.COM:8443/v1/health  ')).toBe('api.example.com');
		expect(cleanHostname('http://app.localhost:8080')).toBe('app.localhost');
		expect(cleanHostname('example.com')).toBe('example.com');
	});

	it('detects loopback and .local hostnames', () => {
		expect(isLoopbackHost('localhost')).toBe(true);
		expect(isLoopbackHost('app.localhost')).toBe(true);
		expect(isLoopbackHost('nas.local')).toBe(true);
		expect(isLoopbackHost('127.0.0.1')).toBe(true);
		expect(isLoopbackHost('::1')).toBe(true);
		expect(isLoopbackHost('example.com')).toBe(false);
	});

	it('builds URLs with custom Caddy ports only for loopback hosts', () => {
		expect(
			getDomainUrl({ hostname: 'app.localhost', tls: false, pathPrefix: '/api' }, 8088, 8443, true)
		).toBe('http://app.localhost:8088/api');
		expect(
			getDomainUrl({ hostname: 'app.localhost', tls: true, pathPrefix: '/' }, 8088, 8443, true)
		).toBe('https://app.localhost:8443');
		expect(
			getDomainUrl({ hostname: 'portal.example.com', tls: true, pathPrefix: '/app' }, 8088, 8443)
		).toBe('https://portal.example.com');
		expect(
			getDomainUrl(
				{ hostname: 'portal.example.com', tls: true, pathPrefix: '/app' },
				8088,
				8443,
				true
			)
		).toBe('https://portal.example.com/app');
	});
});
