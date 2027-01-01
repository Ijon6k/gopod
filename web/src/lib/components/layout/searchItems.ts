import { goto } from '$app/navigation';
import { ui } from '$lib/stores/ui.svelte';
import { dataStore } from '$lib/stores/data.svelte';
import {
	House,
	Folder,
	Rocket,
	Terminal,
	Cube,
	FileCode,
	Disc,
	HardDrive,
	ShareNetwork,
	Globe,
	ArrowsLeftRight,
	Broadcast,
	ChartLineUp,
	Graph,
	Key,
	ShieldCheck,
	GearSix,
	Plus,
	SunDim,
	ArrowClockwise,
	Cpu,
	Stack
} from 'phosphor-svelte';

export interface PaletteItem {
	id: string;
	title: string;
	description?: string;
	category: string;
	icon: any;
	action: () => void;
	keywords?: string[];
}

export const navigationItems: PaletteItem[] = [
	{
		id: 'nav-home',
		title: 'Overview',
		description: 'Platform overview, summary metrics & fleet health',
		category: 'Navigation',
		icon: House,
		action: () => goto('/'),
		keywords: ['home', 'dashboard', 'overview']
	},
	{
		id: 'nav-projects',
		title: 'Projects',
		description: 'Applications, services, and multi-container workloads',
		category: 'Navigation',
		icon: Folder,
		action: () => goto('/projects'),
		keywords: ['projects', 'apps', 'workloads']
	},
	{
		id: 'nav-templates',
		title: 'Templates',
		description: 'Curated Compose templates normalized for Podman',
		category: 'Navigation',
		icon: Stack,
		action: () => goto('/templates'),
		keywords: ['templates', 'catalog', 'compose', 'blueprints', 'store']
	},
	{
		id: 'nav-deployments',
		title: 'Deployments',
		description: 'Deployment history, streaming build logs, and rollbacks',
		category: 'Navigation',
		icon: Rocket,
		action: () => goto('/deployments'),
		keywords: ['deployments', 'builds', 'releases', 'history', 'logs']
	},
	{
		id: 'nav-runtime-containers',
		title: 'Containers',
		description: 'Podman rootless containers, logs, and exec terminal',
		category: 'Navigation',
		icon: Terminal,
		action: () => goto('/runtime/containers'),
		keywords: ['runtime', 'containers', 'docker', 'podman', 'terminal']
	},
	{
		id: 'nav-runtime-quadlets',
		title: 'Quadlets',
		description: 'Declarative systemd-managed container units (~/.config/containers/systemd)',
		category: 'Navigation',
		icon: FileCode,
		action: () => goto('/runtime/quadlets'),
		keywords: ['quadlets', 'systemd', 'units', 'services']
	},
	{
		id: 'nav-runtime-pods',
		title: 'Pods',
		description: 'Podman pods, shared namespaces, and co-located containers',
		category: 'Navigation',
		icon: Cube,
		action: () => goto('/runtime/pods'),
		keywords: ['pods', 'k8s', 'groups']
	},
	{
		id: 'nav-runtime-images',
		title: 'Images',
		description: 'Local container image storage, tags, and registry pulls',
		category: 'Navigation',
		icon: Disc,
		action: () => goto('/runtime/images'),
		keywords: ['images', 'registries', 'tags']
	},
	{
		id: 'nav-runtime-volumes',
		title: 'Volumes',
		description: 'Persistent volumes, host mounts, and storage cgroups',
		category: 'Navigation',
		icon: HardDrive,
		action: () => goto('/runtime/volumes'),
		keywords: ['volumes', 'storage', 'data', 'mounts']
	},
	{
		id: 'nav-runtime-networks',
		title: 'Networks',
		description: 'Software-defined bridge networks, subnets, and DNS',
		category: 'Navigation',
		icon: ShareNetwork,
		action: () => goto('/runtime/networks'),
		keywords: ['networks', 'bridge', 'subnets', 'dns']
	},
	{
		id: 'nav-networking-domains',
		title: 'Domains & SSL',
		description: "Caddy automatic Let's Encrypt HTTPS and custom hostnames",
		category: 'Navigation',
		icon: Globe,
		action: () => goto('/networking/domains'),
		keywords: ['domains', 'caddy', 'https', 'ssl', 'tls', 'proxy']
	},
	{
		id: 'nav-networking-traffic',
		title: 'Traffic & Proxy Logs',
		description: 'Real-time HTTP requests, response latency, and status codes',
		category: 'Navigation',
		icon: ArrowsLeftRight,
		action: () => goto('/networking/traffic'),
		keywords: ['traffic', 'proxy', 'requests', 'logs', 'http']
	},
	{
		id: 'nav-networking-ports',
		title: 'Ingress Ports',
		description: 'Host port bindings, TCP/UDP forwarders, and firewall ingress',
		category: 'Navigation',
		icon: Broadcast,
		action: () => goto('/networking/ports'),
		keywords: ['ports', 'forwarding', 'tcp', 'udp']
	},
	{
		id: 'nav-monitoring',
		title: 'Monitoring & Metrics',
		description: 'CPU, RAM, cgroups v2 resource usage, and host telemetry',
		category: 'Navigation',
		icon: ChartLineUp,
		action: () => goto('/monitoring'),
		keywords: ['monitoring', 'metrics', 'cpu', 'memory', 'ram', 'telemetry']
	},
	{
		id: 'nav-topology',
		title: 'Topology Map',
		description: 'Visual infrastructure network graph and container relationships',
		category: 'Navigation',
		icon: Graph,
		action: () => goto('/topology'),
		keywords: ['topology', 'graph', 'map', 'diagram']
	},
	{
		id: 'nav-credentials',
		title: 'Credentials & SSH Keys',
		description: 'Centralized registry tokens, Git deploy keys, and secrets',
		category: 'Navigation',
		icon: Key,
		action: () => goto('/credentials'),
		keywords: ['credentials', 'keys', 'ssh', 'tokens', 'secrets', 'git']
	},
	{
		id: 'nav-audit-log',
		title: 'Audit Log',
		description: 'Security events, operator activity, and infrastructure audit trail',
		category: 'Navigation',
		icon: ShieldCheck,
		action: () => goto('/audit-log'),
		keywords: ['audit', 'security', 'events', 'activity', 'operator']
	},
	{
		id: 'nav-settings',
		title: 'Settings',
		description: 'Platform preferences, users, updates, and maintenance',
		category: 'Navigation',
		icon: GearSix,
		action: () => goto('/settings'),
		keywords: ['settings', 'preferences', 'config']
	}
];

export const actionItems: PaletteItem[] = [
	{
		id: 'act-new-project',
		title: 'Create new project',
		description: 'Initialize a new project workspace for microservices or apps',
		category: 'Quick Actions',
		icon: Plus,
		action: () => goto('/projects/new'),
		keywords: ['create', 'new', 'project', 'init']
	},
	{
		id: 'act-new-service',
		title: 'Deploy new service',
		description: 'Create a new container, quadlet, or compose service',
		category: 'Quick Actions',
		icon: Plus,
		action: () => goto('/projects/new-service'),
		keywords: ['deploy', 'new', 'service', 'create']
	},
	{
		id: 'act-add-credential',
		title: 'Add credential / SSH key',
		description: 'Register a Git deploy key, PAT, or container registry login',
		category: 'Quick Actions',
		icon: Key,
		action: () => goto('/credentials'),
		keywords: ['add', 'credential', 'ssh', 'key', 'token']
	},
	{
		id: 'act-toggle-theme',
		title: 'Toggle color theme',
		description: 'Switch between light and dark mode appearance',
		category: 'Quick Actions',
		icon: SunDim,
		action: () => ui.toggleTheme(),
		keywords: ['theme', 'dark', 'light', 'mode', 'color']
	},
	{
		id: 'act-reload-quadlets',
		title: 'Daemon reload (Quadlets)',
		description: 'Trigger systemctl --user daemon-reload for Quadlet generators',
		category: 'Quick Actions',
		icon: ArrowClockwise,
		action: async () => {
			await dataStore.reloadQuadlets();
		},
		keywords: ['reload', 'daemon', 'systemd', 'quadlets']
	}
];

export interface SearchSource {
	projects?: any[];
	services?: any[];
	containers?: any[];
	pods?: any[];
	quadlets?: any[];
}

export function buildDynamicSearchItems(store: SearchSource): PaletteItem[] {
	const items: PaletteItem[] = [];

	for (const p of store.projects || []) {
		items.push({
			id: `proj-${p.id}`,
			title: p.name,
			description: `Project • ${p.services?.length ?? 0} services`,
			category: 'Projects',
			icon: Folder,
			action: () => goto(`/projects/${p.id}`),
			keywords: [p.name, 'project', p.id]
		});
	}

	for (const s of store.services || []) {
		items.push({
			id: `srv-${s.id}`,
			title: s.name,
			description: `Service • ${s.type} (${s.status})`,
			category: 'Services',
			icon: Cpu,
			action: () => goto(`/projects/${s.projectId}/services/${s.id}`),
			keywords: [s.name, s.type, s.status, 'service', s.id]
		});
	}

	for (const c of store.containers || []) {
		items.push({
			id: `cnt-${c.id}`,
			title: c.name,
			description: `Container • ${c.image} (${c.status})`,
			category: 'Containers',
			icon: Terminal,
			action: () => goto('/runtime/containers'),
			keywords: [c.name, c.image, c.status, 'container']
		});
	}

	for (const p of store.pods || []) {
		items.push({
			id: `pod-${p.id}`,
			title: p.name,
			description: `Pod • ${p.status} • ${p.containers} containers`,
			category: 'Pods',
			icon: Cube,
			action: () => goto('/runtime/pods'),
			keywords: [p.name, p.status, 'pod']
		});
	}

	for (const q of store.quadlets || []) {
		items.push({
			id: `quad-${q.name}`,
			title: q.name,
			description: `Quadlet • ${q.type} (${q.status})`,
			category: 'Quadlets',
			icon: FileCode,
			action: () => goto('/runtime/quadlets'),
			keywords: [q.name, q.type, q.status, 'quadlet']
		});
	}

	return items;
}

export function filterSearchItems(items: PaletteItem[], query: string): PaletteItem[] {
	const q = query.toLowerCase().trim();
	if (!q) return items;
	return items.filter((item) => {
		if (item.title.toLowerCase().includes(q)) return true;
		if (item.description && item.description.toLowerCase().includes(q)) return true;
		if (item.category.toLowerCase().includes(q)) return true;
		if (item.keywords?.some((k) => k.toLowerCase().includes(q))) return true;
		return false;
	});
}
