import { describe, expect, it } from 'bun:test';
import type { Container } from '../../../types';
import { isActive, isInfraContainer, isStopped, managedContainers } from './processManagerHelpers';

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
