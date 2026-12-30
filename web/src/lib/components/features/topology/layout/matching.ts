import type { Container, Domain } from '$lib/types';
import type { TopologyNode } from '../types';

const STOPPED_STATUSES = new Set(['stopped', 'exited', 'offline', 'failed', 'unhealthy']);

/**
 * Single source of truth for whether a topology node or edge endpoint
 * represents a stopped/inactive workload state.
 */
export function isNodeStopped(status?: string): boolean {
	if (!status) return false;
	return STOPPED_STATUSES.has(status.toLowerCase());
}

function normalizeTargetToken(raw: string): string {
	return raw.trim().toLowerCase();
}

function matchesContainerTarget(c: Container, target: string): boolean {
	const name = c.name.trim().toLowerCase();
	if (name === target) return true;

	const labels = c.labels || {};
	const composeSvc = (
		labels['com.docker.compose.service'] ||
		labels['io.podman.compose.service'] ||
		''
	)
		.trim()
		.toLowerCase();
	if (composeSvc && composeSvc === target) return true;

	const gopodTarget = (labels['io.gopod.container'] || '').trim().toLowerCase();
	if (gopodTarget && gopodTarget === target) return true;

	// Fallback for runner-suffixed names: `<project>-<svc>-1` or `<project>_<svc>_1`
	const dashSuffix = new RegExp(`-${escapeRegExp(target)}(?:-\\d+)?$`);
	const underSuffix = new RegExp(`_${escapeRegExp(target)}(?:_\\d+)?$`);
	return dashSuffix.test(name) || underSuffix.test(name);
}

function escapeRegExp(s: string): string {
	return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * Resolves the exact container node ID that a domain routes to.
 * Prioritizes `domain.targetContainer` (exact name, compose service label,
 * or runner-suffixed name) before falling back to the service's first container
 * or group node.
 */
export function resolveDomainTargetContainer(
	domain: Pick<Domain, 'serviceId' | 'targetContainer'>,
	projContainers: Container[],
	containerIdMap: Map<string, string>,
	serviceToFirstContainerMap: Map<string, string>,
	serviceGroupMap: Map<string, TopologyNode>
): string | null {
	const rawTarget = domain.targetContainer ? normalizeTargetToken(domain.targetContainer) : '';

	if (rawTarget) {
		// 1. Direct ID-map lookup (exact container name or ID)
		const exactFromMap =
			containerIdMap.get(domain.targetContainer!) || containerIdMap.get(rawTarget);
		if (exactFromMap) return exactFromMap;

		// 2. Match within containers belonging to this domain's service first
		const serviceContainers = projContainers.filter(
			(c) =>
				c.serviceId === domain.serviceId ||
				c.labels?.['io.gopod.service'] === domain.serviceId ||
				c.labels?.['com.docker.compose.project'] === domain.serviceId ||
				c.labels?.['io.podman.compose.project'] === domain.serviceId
		);
		const pool = serviceContainers.length > 0 ? serviceContainers : projContainers;

		// Prefer exact name/label match over suffix match; prefer running containers on ties
		const matches = pool.filter((c) => matchesContainerTarget(c, rawTarget));
		if (matches.length > 0) {
			matches.sort((a, b) => {
				const aExact = a.name.toLowerCase() === rawTarget ? 0 : 1;
				const bExact = b.name.toLowerCase() === rawTarget ? 0 : 1;
				if (aExact !== bExact) return aExact - bExact;
				const aRun = a.status === 'running' ? 0 : 1;
				const bRun = b.status === 'running' ? 0 : 1;
				return aRun - bRun;
			});
			const matchedId = containerIdMap.get(matches[0].id) || containerIdMap.get(matches[0].name);
			if (matchedId) return matchedId;
		}
	}

	return (
		serviceToFirstContainerMap.get(domain.serviceId) ||
		serviceGroupMap.get(domain.serviceId)?.id ||
		null
	);
}
