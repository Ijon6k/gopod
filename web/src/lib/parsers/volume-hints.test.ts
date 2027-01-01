import { describe, expect, test } from 'bun:test';
import {
	classifyVolumeSource,
	inspectComposeVolumeHints,
	inspectVolumeRowHints
} from './volume-hints';

describe('volume-hints', () => {
	test('classifies named volumes and relative workspace paths as safe/silent', () => {
		expect(classifyVolumeSource('postgres_data').kind).toBe('named');
		expect(classifyVolumeSource('./data/uploads').kind).toBe('workspace');
	});

	test('classifies common absolute host paths as host-bind', () => {
		for (const p of [
			'/mnt/media',
			'/media/usb',
			'/srv/app/data',
			'/opt/immich',
			'/data/pg',
			'/home/user/files'
		]) {
			expect(classifyVolumeSource(p).kind).toBe('host-bind');
		}
	});

	test('flags restricted host directories', () => {
		for (const p of ['/', '/etc/nginx', '/proc', '/sys', '/root/.ssh', '~/.ssh', '../escape']) {
			expect(classifyVolumeSource(p).kind).toBe('restricted');
		}
	});

	test('classifies runtime sockets as allowed with warning tip', () => {
		for (const p of [
			'/var/run/docker.sock',
			'/run/user/1000/podman/podman.sock',
			'/run/containerd/containerd.sock'
		]) {
			const result = classifyVolumeSource(p);
			expect(result.kind).toBe('socket');
			expect(result.reason).toContain('socket proxy');
		}
	});

	test('inspectComposeVolumeHints extracts both short and long volume syntax', () => {
		const yaml = `
services:
  app:
    image: nginx
    volumes:
      - pg_data:/var/lib/postgresql/data
      - ./uploads:/app/uploads
      - /mnt/media:/media:ro
      - type: bind
        source: /srv/photos
        target: /photos
      - /var/run/docker.sock:/var/run/docker.sock
`;
		const summary = inspectComposeVolumeHints(yaml);
		expect(summary.hostBindPaths).toEqual(['/mnt/media', '/srv/photos']);
		expect(summary.restrictedPaths).toEqual([]);
		expect(summary.socketPaths).toEqual(['/var/run/docker.sock']);
	});

	test('inspectVolumeRowHints summarizes row inputs cleanly', () => {
		const summary = inspectVolumeRowHints([
			{ source: 'app_data', target: '/data', options: 'Z' },
			{ source: '/opt/my-app/data', target: '/app/data', options: 'Z' }
		]);
		expect(summary.hostBindPaths).toEqual(['/opt/my-app/data']);
		expect(summary.restrictedPaths).toEqual([]);
		expect(summary.socketPaths).toEqual([]);
	});
});
