import type { Container, Image, Network, Pod, QuadletUnit, Volume } from '$lib/types';

/** Runtime (containers/pods/images/volumes/networks/quadlets) shared helpers. */

export type SortDir = 'asc' | 'desc';

// Rows carry gopod ownership labels or compose labels; a row with neither
// is foreign to this deployment and is flagged wherever a delete is offered.
export function isGopodManaged(labels?: Record<string, string> | null): boolean {
	if (!labels) return false;
	return Boolean(
		labels['io.gopod.name'] ||
		labels['io.gopod.service'] ||
		labels['io.gopod.project'] ||
		labels['com.docker.compose.project'] ||
		labels['io.podman.compose.project']
	);
}

/** Splits a Podman ports blob ("0.0.0.0:8080->80/tcp\n…") into cell lines. */
export function parsePorts(ports: string | undefined | null): string[] {
	if (!ports || ports === '—') return [];
	return ports
		.split(/[\n,]+/)
		.map((p) => p.trim().replaceAll('→', ':').replaceAll('->', ':'))
		.filter(Boolean);
}

/**
 * Shortens a volume mount path for table cells: the tail two segments of the
 * path stay visible (the identifying part), the rest collapses into an
 * ellipsis. The full path stays available via title/copy on the same cell.
 */
export function shortenMountPath(path: string | undefined | null): string {
	if (!path || path === '—') return '';
	const trimmed = path.replace(/\/+$/, '');
	if (trimmed.length <= 42) return trimmed;
	const segments = trimmed.split('/').filter(Boolean);
	if (segments.length > 2) {
		const tail = segments.slice(-2).join('/');
		return `…/${tail}`;
	}
	return `…${trimmed.slice(-(40 - 1))}`;
}

export function parseSizeBytes(raw: string | undefined | null): number {
	if (!raw) return 0;
	const m = raw.trim().match(/^([\d.]+)\s*(b|kb|kib|mb|mib|gb|gib|tb|tib)?$/i);
	if (!m) return 0;
	const val = Number.parseFloat(m[1]);
	if (!Number.isFinite(val)) return 0;
	const unit = (m[2] ?? 'b').toLowerCase();
	switch (unit) {
		case 'kb':
			return val * 1e3;
		case 'kib':
			return val * 1024;
		case 'mb':
			return val * 1e6;
		case 'mib':
			return val * 1024 ** 2;
		case 'gb':
			return val * 1e9;
		case 'gib':
			return val * 1024 ** 3;
		case 'tb':
			return val * 1e12;
		case 'tib':
			return val * 1024 ** 4;
		default:
			return val;
	}
}

function compareText(a: string | undefined, b: string | undefined, dir: SortDir): number {
	const cmp = (a ?? '').localeCompare(b ?? '', undefined, { sensitivity: 'base' });
	return dir === 'asc' ? cmp : -cmp;
}

function compareNum(a: number, b: number, dir: SortDir): number {
	return dir === 'asc' ? a - b : b - a;
}

function matchesQuery(fields: (string | undefined | null)[], query: string): boolean {
	const q = query.trim().toLowerCase();
	if (!q) return true;
	return fields.some((f) => (f ?? '').toLowerCase().includes(q));
}

function countNetworkContainers(n: Network): number {
	if (typeof n.containers === 'number') return n.containers;
	if (Array.isArray(n.containers)) return n.containers.length;
	return 0;
}

export function filterAndSortContainers(
	rows: Container[],
	search: string,
	filter: string,
	sortBy: string,
	sortDir: SortDir
): Container[] {
	const filtered = rows.filter((c) => {
		if (
			!matchesQuery(
				[c.name, c.image, c.id, c.serviceName, c.serviceId, c.projectName, c.projectId],
				search
			)
		) {
			return false;
		}
		if (filter === 'running') return c.status === 'running';
		if (filter === 'stopped') return c.status !== 'running';
		if (filter === 'managed') return isGopodManaged(c.labels);
		if (filter === 'external') return !isGopodManaged(c.labels);
		return true;
	});
	return [...filtered].sort((a, b) => {
		if (sortBy === 'status') return compareText(a.status, b.status, sortDir);
		if (sortBy === 'created') return compareText(a.startedAt, b.startedAt, sortDir);
		if (sortBy === 'service')
			return compareText(a.serviceName || a.serviceId, b.serviceName || b.serviceId, sortDir);
		return compareText(a.name, b.name, sortDir);
	});
}

export function filterAndSortImages(
	rows: Image[],
	search: string,
	filter: string,
	sortBy: string,
	sortDir: SortDir
): Image[] {
	const filtered = rows.filter((img) => {
		if (!matchesQuery([img.name, img.repository, img.tag, img.id, img.usedBy], search)) {
			return false;
		}
		const inUse = Boolean(img.usedBy && img.usedBy !== '—' && img.usedBy.trim() !== '0');
		const dangling = !img.tag || img.tag === '<none>' || img.name === '<none>';
		if (filter === 'in_use') return inUse;
		if (filter === 'unused') return !inUse;
		if (filter === 'dangling') return dangling;
		return true;
	});
	return [...filtered].sort((a, b) => {
		if (sortBy === 'size')
			return compareNum(parseSizeBytes(a.size), parseSizeBytes(b.size), sortDir);
		if (sortBy === 'created') return compareText(a.createdAt, b.createdAt, sortDir);
		return compareText(a.name || a.repository || a.id, b.name || b.repository || b.id, sortDir);
	});
}

export function filterAndSortVolumes(
	rows: Volume[],
	search: string,
	filter: string,
	sortBy: string,
	sortDir: SortDir
): Volume[] {
	const filtered = rows.filter((v) => {
		if (
			!matchesQuery([v.name, v.driver, v.mountpoint, v.mount, v.serviceName, v.projectName], search)
		) {
			return false;
		}
		const managed = isGopodManaged(v.labels);
		const unused = v.inUse === false || v.status === 'unmounted';
		if (filter === 'managed') return managed;
		if (filter === 'external') return !managed;
		if (filter === 'unused') return unused;
		return true;
	});
	return [...filtered].sort((a, b) => {
		if (sortBy === 'created') return compareText(a.created, b.created, sortDir);
		if (sortBy === 'size')
			return compareNum(parseSizeBytes(a.size), parseSizeBytes(b.size), sortDir);
		return compareText(a.name, b.name, sortDir);
	});
}

export function filterAndSortNetworks(
	rows: Network[],
	search: string,
	filter: string,
	sortBy: string,
	sortDir: SortDir
): Network[] {
	const builtinNames = new Set(['podman', 'host', 'none', 'bridge']);
	const filtered = rows.filter((n) => {
		if (!matchesQuery([n.name, n.subnet, n.driver, n.gateway], search)) return false;
		const isBuiltin = builtinNames.has(n.name.toLowerCase());
		if (filter === 'managed') return !isBuiltin;
		if (filter === 'builtin') return isBuiltin;
		return true;
	});
	return [...filtered].sort((a, b) => {
		if (sortBy === 'containers') {
			return compareNum(countNetworkContainers(a), countNetworkContainers(b), sortDir);
		}
		return compareText(a.name, b.name, sortDir);
	});
}

export function filterAndSortPods(
	rows: Pod[],
	search: string,
	filter: string,
	sortBy: string,
	sortDir: SortDir
): Pod[] {
	const filtered = rows.filter((p) => {
		if (!matchesQuery([p.name, p.id, p.projectName, p.network], search)) return false;
		if (filter === 'running') return p.status === 'running';
		if (filter === 'degraded') return p.status === 'degraded';
		if (filter === 'stopped') return p.status === 'stopped';
		if (filter === 'managed') return isGopodManaged(p.labels);
		return true;
	});
	return [...filtered].sort((a, b) => {
		if (sortBy === 'status') return compareText(a.status, b.status, sortDir);
		if (sortBy === 'containers') {
			return compareNum(a.containers.length, b.containers.length, sortDir);
		}
		return compareText(a.name, b.name, sortDir);
	});
}

export function filterAndSortQuadlets(
	rows: QuadletUnit[],
	search: string,
	filter: string,
	sortBy: string,
	sortDir: SortDir
): QuadletUnit[] {
	const filtered = rows.filter((q) => {
		if (!matchesQuery([q.name, q.unitName, q.path, q.type], search)) return false;
		if (filter === 'active') return q.status === 'active';
		if (filter === 'inactive') return q.status === 'inactive' || q.status === 'unmanaged';
		if (filter === 'failed') return q.status === 'failed';
		return true;
	});
	return [...filtered].sort((a, b) => {
		if (sortBy === 'status') return compareText(a.status, b.status, sortDir);
		return compareText(a.name, b.name, sortDir);
	});
}
