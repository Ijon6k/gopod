import type { Container, Deployment, Domain, Project, Service, TimeSeriesPoint } from '$lib/types';
import { parseContainerExitCode } from '../../../stores/container-meta';

export type IncidentType = 'deployment' | 'oom' | 'unhealthy' | 'restarting' | 'exited';

export interface HomeIncident {
	fingerprint: string;
	type: IncidentType;
	severity: 'critical' | 'warning';
	title: string;
	badgeLabel: string;
	detail: string;
	href: string;
	actionLabel: string;
	timestampMs: number;
}

export interface DetectIncidentsInput {
	containers: Container[];
	services: Service[];
	deployments: Deployment[];
	projects: Project[];
}

export interface RankedProject {
	project: Project;
	totalServices: number;
	runningServices: number;
	degradedServices: number;
	failedServices: number;
	domainCount: number;
	lastActivityMs: number;
	derivedStatus: 'failed' | 'degraded' | 'running' | 'stopped';
}

export interface SparklineGeometry {
	linePath: string;
	areaPath: string;
	hasSeries: boolean;
}

export const DISMISSED_STORAGE_KEY = 'gopod.home.dismissedIncidents.v1';
const MAX_DISMISSED = 100;
const DAY_MS = 24 * 60 * 60 * 1000;

function parseTs(value?: string): number {
	if (!value) return 0;
	const ms = Date.parse(value);
	return Number.isNaN(ms) ? 0 : ms;
}

export function detectHomeIncidents(
	input: DetectIncidentsInput,
	nowMs = Date.now()
): HomeIncident[] {
	const { containers, services, deployments, projects } = input;
	const incidents: HomeIncident[] = [];
	const serviceById = new Map<string, Service>();
	for (const s of services) {
		serviceById.set(s.id, s);
	}
	const projectById = new Map<string, Project>();
	for (const p of projects) {
		projectById.set(p.id, p);
	}

	// 1. Latest deployment failure per service.
	const latestByService = new Map<string, Deployment>();
	for (const d of deployments) {
		const key = d.serviceId || `${d.projectId}-${d.serviceName || ''}`;
		const prev = latestByService.get(key);
		if (!prev || parseTs(d.startedAt) > parseTs(prev.startedAt)) {
			latestByService.set(key, d);
		}
	}
	for (const d of latestByService.values()) {
		if (d.status !== 'failed') continue;
		const svc = d.serviceId ? serviceById.get(d.serviceId) : undefined;
		const ts = parseTs(d.finishedAt || d.startedAt);
		if (svc?.status === 'running' && nowMs - ts > DAY_MS) continue;
		const svcName = d.serviceName || svc?.name || d.serviceId || 'Unknown service';
		const projName = d.projectName || (d.projectId ? projectById.get(d.projectId)?.name : '') || '';
		const verLabel = d.version || (d.number ? `#${d.number}` : d.commitHash?.slice(0, 7) || '');
		incidents.push({
			fingerprint: `deployment:${d.serviceId || svcName}:${d.id}`,
			type: 'deployment',
			severity: 'critical',
			title: projName ? `${svcName} (${projName})` : svcName,
			badgeLabel: verLabel ? `Deploy ${verLabel} failed` : 'Deploy failed',
			detail: d.commitMessage
				? d.commitMessage.slice(0, 120)
				: 'Latest deployment did not succeed.',
			href:
				d.projectId && d.serviceId
					? `/projects/${d.projectId}/services/${d.serviceId}?tab=deployments`
					: '/deployments',
			actionLabel: 'View deployment',
			timestampMs: ts
		});
	}

	// 2. Runtime container failures — purely signal-based, no hardcoded container names.
	for (const c of containers) {
		const svc = c.serviceId ? serviceById.get(c.serviceId) : undefined;
		const restartPolicy = (
			c.restartPolicy ||
			svc?.restartPolicy ||
			svc?.advanced?.lifecycle?.restartPolicy ||
			''
		)
			.trim()
			.toLowerCase();
		const rawExit =
			typeof c.exitCode === 'number' ? c.exitCode : parseContainerExitCode(c.uptime || '');
		const rawState = (c.rawState || '').toLowerCase();
		const isExited = Boolean(c.exited) || rawState === 'exited' || rawState === 'dead';
		const title =
			c.serviceName && c.serviceName !== c.name ? `${c.name} (${c.serviceName})` : c.name;
		const href =
			c.projectId && c.projectId !== 'system' && c.serviceId
				? `/projects/${c.projectId}/services/${c.serviceId}?tab=logs`
				: '/runtime/containers';
		const ts = parseTs(c.exitedAt || c.startedAt);

		if (c.oomKilled) {
			incidents.push({
				fingerprint: `oom:${c.serviceId || c.id}:${c.exitedAt || c.startedAt || c.id}`,
				type: 'oom',
				severity: 'critical',
				title,
				badgeLabel: 'OOMKilled',
				detail: `Container terminated by OOM killer (exit ${rawExit ?? 137}).`,
				href,
				actionLabel: 'View logs',
				timestampMs: ts
			});
			continue;
		}

		if (c.health === 'unhealthy') {
			incidents.push({
				fingerprint: `unhealthy:${c.serviceId || c.id}:${c.startedAt || c.id}`,
				type: 'unhealthy',
				severity: 'critical',
				title,
				badgeLabel: 'Unhealthy',
				detail: 'Container health check is failing.',
				href,
				actionLabel: 'View logs',
				timestampMs: ts
			});
			continue;
		}

		if (c.health === 'restarting' || rawState === 'restarting') {
			incidents.push({
				fingerprint: `restarting:${c.serviceId || c.id}:${c.startedAt || c.id}`,
				type: 'restarting',
				severity: 'warning',
				title,
				badgeLabel: 'Restarting',
				detail:
					c.restarts && c.restarts > 0
						? `Container is restarting repeatedly (${c.restarts} restarts).`
						: 'Container is restarting repeatedly.',
				href,
				actionLabel: 'View logs',
				timestampMs: ts
			});
			continue;
		}

		if (isExited) {
			// Clean exit (0) never triggers an incident regardless of container name.
			if (rawExit === 0) continue;
			// One-shot containers (restartPolicy "no") without a non-zero exit code are intentional.
			if (restartPolicy === 'no' && rawExit === undefined) continue;
			if ((typeof rawExit === 'number' && rawExit !== 0) || rawState === 'dead') {
				incidents.push({
					fingerprint: `exited:${c.serviceId || c.id}:${c.exitedAt || rawExit || c.id}`,
					type: 'exited',
					severity: 'critical',
					title,
					badgeLabel: typeof rawExit === 'number' ? `Exit ${rawExit}` : 'Dead',
					detail:
						typeof rawExit === 'number'
							? `Unexpected container exit (code ${rawExit}).`
							: 'Container stopped unexpectedly in dead state.',
					href,
					actionLabel: 'View logs',
					timestampMs: ts
				});
			}
		}
	}

	return incidents.sort((a, b) => {
		if (a.severity !== b.severity) return a.severity === 'critical' ? -1 : 1;
		return b.timestampMs - a.timestampMs;
	});
}

export function loadDismissedIncidents(): Set<string> {
	if (typeof localStorage === 'undefined') return new Set();
	try {
		const raw = localStorage.getItem(DISMISSED_STORAGE_KEY);
		if (!raw) return new Set();
		const parsed = JSON.parse(raw);
		if (!Array.isArray(parsed)) return new Set();
		return new Set(parsed.filter((v): v is string => typeof v === 'string' && v.length > 0));
	} catch {
		return new Set();
	}
}

export function saveDismissedIncidents(set: Set<string>): void {
	if (typeof localStorage === 'undefined') return;
	try {
		const items = Array.from(set).slice(-MAX_DISMISSED);
		localStorage.setItem(DISMISSED_STORAGE_KEY, JSON.stringify(items));
	} catch {
		// Ignore storage quota or privacy-mode errors.
	}
}

export function rankHomeProjects(
	projects: Project[],
	services: Service[],
	deployments: Deployment[],
	domains: Domain[],
	maxCount = 6
): { visible: RankedProject[]; total: number } {
	const servicesByProj = new Map<string, Service[]>();
	for (const s of services) {
		const arr = servicesByProj.get(s.projectId) ?? [];
		arr.push(s);
		servicesByProj.set(s.projectId, arr);
	}
	const domainCountByProj = new Map<string, number>();
	for (const d of domains) {
		domainCountByProj.set(d.projectId, (domainCountByProj.get(d.projectId) ?? 0) + 1);
	}
	const lastDeployByProj = new Map<string, number>();
	for (const d of deployments) {
		const ts = parseTs(d.finishedAt || d.startedAt);
		const prev = lastDeployByProj.get(d.projectId) ?? 0;
		if (ts > prev) lastDeployByProj.set(d.projectId, ts);
	}

	const ranked: RankedProject[] = projects.map((project) => {
		const projServices = servicesByProj.get(project.id) ?? project.services ?? [];
		const totalServices = projServices.length || project.serviceCount || 0;
		let runningServices = 0;
		let degradedServices = 0;
		let failedServices = 0;
		let lastActivityMs = Math.max(
			parseTs(project.createdAt),
			lastDeployByProj.get(project.id) ?? 0
		);

		for (const s of projServices) {
			const sTs = Math.max(parseTs(s.updatedAt), parseTs(s.createdAt));
			if (sTs > lastActivityMs) lastActivityMs = sTs;
			if (s.status === 'running' || s.status === 'healthy') runningServices++;
			else if (s.status === 'failed' || s.status === 'unhealthy') failedServices++;
			else if (s.status === 'degraded') degradedServices++;
		}

		let derivedStatus: RankedProject['derivedStatus'] = 'stopped';
		if (failedServices > 0 || project.status === 'failed') derivedStatus = 'failed';
		else if (degradedServices > 0 || project.status === 'degraded') derivedStatus = 'degraded';
		else if (runningServices > 0 || project.status === 'running') derivedStatus = 'running';

		return {
			project,
			totalServices,
			runningServices,
			degradedServices,
			failedServices,
			domainCount:
				domainCountByProj.get(project.id) ?? project.domainCount ?? project.domains?.length ?? 0,
			lastActivityMs,
			derivedStatus
		};
	});

	const priority = (r: RankedProject) => {
		if (r.derivedStatus === 'failed') return 0;
		if (r.derivedStatus === 'degraded') return 1;
		return 2;
	};

	ranked.sort((a, b) => {
		const pa = priority(a);
		const pb = priority(b);
		if (pa !== pb) return pa - pb;
		if (b.lastActivityMs !== a.lastActivityMs) return b.lastActivityMs - a.lastActivityMs;
		return a.project.name.localeCompare(b.project.name);
	});

	return { visible: ranked.slice(0, maxCount), total: projects.length };
}

export function recentDeploymentsList(deployments: Deployment[], limit = 5): Deployment[] {
	return [...deployments]
		.sort((a, b) => parseTs(b.startedAt) - parseTs(a.startedAt))
		.slice(0, limit);
}

export function buildSparkline(
	points: TimeSeriesPoint[],
	width = 96,
	height = 24,
	maxSamples = 24
): SparklineGeometry {
	const vals = points
		.slice(-maxSamples)
		.map((p) =>
			typeof p.value === 'number' && Number.isFinite(p.value) ? Math.max(0, p.value) : 0
		);

	if (vals.length < 2) {
		const y = (height / 2).toFixed(1);
		return {
			linePath: `M 0 ${y} L ${width} ${y}`,
			areaPath: '',
			hasSeries: false
		};
	}

	const min = Math.min(...vals);
	const max = Math.max(...vals);
	const padY = 2;
	const usableH = Math.max(1, height - padY * 2);
	const span = max - min;

	const coords = vals.map((v, i) => {
		const x = (i / (vals.length - 1)) * width;
		const norm = span > 0 ? (v - min) / span : 0.5;
		const y = padY + (1 - norm) * usableH;
		return `${x.toFixed(1)} ${y.toFixed(1)}`;
	});

	const linePath = `M ${coords.join(' L ')}`;
	const areaPath = `${linePath} L ${width.toFixed(1)} ${height.toFixed(1)} L 0 ${height.toFixed(1)} Z`;
	return { linePath, areaPath, hasSeries: true };
}
