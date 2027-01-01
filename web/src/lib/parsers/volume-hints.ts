import { load } from 'js-yaml';
import type { VolumeRow } from './advanced-validation';

export type VolumeSourceKind = 'named' | 'workspace' | 'host-bind' | 'socket' | 'restricted';

export interface VolumeSourceClassification {
	source: string;
	kind: VolumeSourceKind;
	reason?: string;
}

export interface VolumeHintsSummary {
	hostBindPaths: string[];
	restrictedPaths: string[];
	socketPaths: string[];
}

const RESTRICTED_PREFIXES = ['/proc', '/sys', '/dev', '/boot', '/run', '/var/run', '/etc', '/root'];
const RESTRICTED_SOCKETS = [
	'podman.sock',
	'docker.sock',
	'containerd.sock',
	'containerd-containerd.sock'
];

export function classifyVolumeSource(rawSource: string): VolumeSourceClassification {
	const src = (rawSource || '').trim();
	if (!src) return { source: src, kind: 'named' };

	if (src.startsWith('~')) {
		return {
			source: src,
			kind: 'restricted',
			reason: 'Home directory (~) paths are not supported; use an absolute path or named volume.'
		};
	}

	// Named volumes contain no path separators and are managed safely by Podman.
	if (!src.includes('/') && !src.includes('\\') && src !== '.' && src !== '..') {
		return { source: src, kind: 'named' };
	}

	// Relative workspace paths (./...) are safely auto-created inside the service workspace.
	if (src.startsWith('./')) {
		return { source: src, kind: 'workspace' };
	}

	const normalized = src.replace(/\/+$/, '') || '/';
	if (normalized === '/') {
		return {
			source: src,
			kind: 'restricted',
			reason: 'Mounting the host root directory (/) is blocked.'
		};
	}

	const base = normalized.split('/').pop()?.toLowerCase() || '';
	for (const sock of RESTRICTED_SOCKETS) {
		if (base === sock || base.endsWith(`.${sock}`)) {
			return {
				source: src,
				kind: 'socket',
				reason:
					'Runtime socket mount grants access to the host container engine; prefer a read-only filtered socket proxy for untrusted workloads.'
			};
		}
	}

	for (const prefix of RESTRICTED_PREFIXES) {
		if (normalized === prefix || normalized.startsWith(`${prefix}/`)) {
			return {
				source: src,
				kind: 'restricted',
				reason: `System path (${prefix}) is allowed for trusted workloads; review before deploying.`
			};
		}
	}

	if (normalized.startsWith('/')) {
		return { source: src, kind: 'host-bind' };
	}

	// Relative path without "./" (e.g. "../escape")
	if (normalized.startsWith('..')) {
		return {
			source: src,
			kind: 'restricted',
			reason: 'Parent traversal (..) outside the service workspace is not allowed.'
		};
	}

	return { source: src, kind: 'workspace' };
}

function extractComposeVolumeSources(yamlStr: string): string[] {
	const trimmed = (yamlStr || '').trim();
	if (!trimmed) return [];
	let doc: unknown;
	try {
		doc = load(trimmed);
	} catch {
		return [];
	}
	if (!doc || typeof doc !== 'object') return [];
	const services = (doc as Record<string, unknown>).services;
	if (!services || typeof services !== 'object') return [];

	const sources: string[] = [];
	for (const svc of Object.values(services as Record<string, unknown>)) {
		if (!svc || typeof svc !== 'object') continue;
		const volumes = (svc as Record<string, unknown>).volumes;
		if (!Array.isArray(volumes)) continue;
		for (const raw of volumes) {
			if (typeof raw === 'string') {
				const parts = raw.trim().split(':');
				if (parts.length >= 2 && parts[0].trim()) {
					sources.push(parts[0].trim());
				}
			} else if (raw && typeof raw === 'object') {
				const src = (raw as Record<string, unknown>).source;
				if (typeof src === 'string' && src.trim()) {
					sources.push(src.trim());
				}
			}
		}
	}
	return sources;
}

function summarizeSources(sources: string[]): VolumeHintsSummary {
	const hostBindPaths: string[] = [];
	const restrictedPaths: string[] = [];
	const socketPaths: string[] = [];
	const seenHost = new Set<string>();
	const seenRestricted = new Set<string>();
	const seenSocket = new Set<string>();

	for (const s of sources) {
		const c = classifyVolumeSource(s);
		if (c.kind === 'host-bind' && !seenHost.has(c.source)) {
			seenHost.add(c.source);
			hostBindPaths.push(c.source);
		} else if (c.kind === 'restricted' && !seenRestricted.has(c.source)) {
			seenRestricted.add(c.source);
			restrictedPaths.push(c.source);
		} else if (c.kind === 'socket' && !seenSocket.has(c.source)) {
			seenSocket.add(c.source);
			socketPaths.push(c.source);
		}
	}
	return { hostBindPaths, restrictedPaths, socketPaths };
}

export function inspectComposeVolumeHints(yamlStr: string): VolumeHintsSummary {
	return summarizeSources(extractComposeVolumeSources(yamlStr));
}

export function inspectVolumeRowHints(rows: VolumeRow[]): VolumeHintsSummary {
	return summarizeSources(rows.map((r) => r.source).filter(Boolean));
}
