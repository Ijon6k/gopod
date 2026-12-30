<script lang="ts">
	import type { SelectedItem, TopologyNode } from './types';
	import { parseContainerPorts } from './layout/ports';
	import { ownerServiceId } from './layout/project/ownership';
	import { resolveDomainTrace } from './layout/trace';
	import { StatusBadge, CopyButton, Kbd } from '$lib/components/ui';
	import { projects, services, containers, domains, volumes, server } from '$lib/data';
	import {
		X,
		Globe,
		AppWindow,
		Cube,
		HardDrive,
		TreeStructure,
		Folder,
		Stack,
		Plugs
	} from 'phosphor-svelte';

	import ProjectInspector from './inspectors/ProjectInspector.svelte';
	import ServiceInspector from './inspectors/ServiceInspector.svelte';
	import ContainerInspector from './inspectors/ContainerInspector.svelte';
	import PortInspector from './inspectors/PortInspector.svelte';
	import DomainInspector from './inspectors/DomainInspector.svelte';
	import ProxyInspector from './inspectors/ProxyInspector.svelte';
	import InternetInspector from './inspectors/InternetInspector.svelte';

	interface Props {
		selected: SelectedItem;
		onclose: () => void;
		onFocusProject?: (projectId: string) => void;
	}

	let { selected, onclose, onFocusProject }: Props = $props();

	let node = $derived(selected?.kind === 'node' ? selected.item : null);
	let raw = $derived(node?.raw as any);

	let matchedProject = $derived.by(() => {
		if (node?.groupType === 'project') {
			const pid = node.projectId || node.id?.replace('group-project-', '');
			return projects.find((p) => p.id === pid) || null;
		}
		if (node?.projectId) {
			return projects.find((p) => p.id === node.projectId) || null;
		}
		return null;
	});

	let matchedService = $derived.by(() => {
		if (node?.type === 'service' || (node?.type === 'group' && node.groupType !== 'project')) {
			const sid = node.serviceId || node.id.replace(/^group-/, '').replace(/^svc-/, '');
			return services.find((s) => s.id === sid) || null;
		}
		if (node?.serviceId) {
			return services.find((s) => s.id === node.serviceId) || null;
		}
		return null;
	});

	let matchedContainer = $derived.by(() => {
		if (node?.type === 'container') {
			const cid = node.id.replace(/^container-/, '');
			return (
				containers.find((c) => c.id === cid || c.name === node.title || c.name === cid) ||
				(node.raw as any)
			);
		}
		return null;
	});

	let projectServicesList = $derived.by(() => {
		if (!matchedProject) return [];
		return services.filter((s) => s.projectId === matchedProject.id);
	});

	let projectContainersList = $derived.by(() => {
		if (!matchedProject) return [];
		const svcIds = new Set(projectServicesList.map((s) => s.id));
		return containers.filter(
			(c) =>
				c.projectId === matchedProject.id ||
				(c.labels &&
					(c.labels['io.gopod.project'] === matchedProject.id ||
						svcIds.has(c.labels['io.gopod.service']) ||
						svcIds.has(c.labels['com.docker.compose.project']) ||
						svcIds.has(c.labels['io.podman.compose.project'])))
		);
	});

	let projectDomainsList = $derived.by(() => {
		if (!matchedProject) return [];
		return domains.filter((d) => d.projectId === matchedProject.id);
	});

	let projectVolumesList = $derived.by(() => {
		if (!matchedProject) return [];
		return volumes.filter((v) => v.projectId === matchedProject.id);
	});

	let serviceContainersList = $derived.by(() => {
		if (!matchedService) return [];
		const projSvcs = matchedService.projectId
			? services.filter((s) => s.projectId === matchedService.projectId)
			: [matchedService];
		const svcIds = new Set(projSvcs.map((s) => s.id));

		const matched = containers.filter(
			(c) =>
				c.serviceId === matchedService.id ||
				ownerServiceId(c, projSvcs, svcIds) === matchedService.id
		);
		if (matched.length > 0) return matched;
		if (matchedService.workloads && matchedService.workloads.length > 0) {
			return matchedService.workloads.map((w: any) => ({
				id: w.name,
				name: w.name,
				image: w.image || 'container:latest',
				status: w.status || matchedService.status,
				cpu: w.cpu || 0,
				memory: w.memory || 0,
				ports: w.ports || ''
			}));
		}
		return [];
	});

	let serviceDomainsList = $derived.by(() => {
		if (!matchedService) return [];
		return domains.filter((d) => d.serviceId === matchedService.id);
	});

	let domainTrace = $derived.by(() => {
		if (node?.type !== 'domain') return null;
		return resolveDomainTrace(
			raw || { serviceId: node.serviceId, projectId: node.projectId },
			projects,
			services,
			containers
		);
	});

	let projectPublishedPorts = $derived.by(() => {
		if (!matchedProject) return [];
		const portsList: {
			hostPort: number;
			containerPort: number;
			ip: string;
			serviceName: string;
		}[] = [];
		const seen = new Set<string>();

		for (const c of projectContainersList) {
			for (const parsed of parseContainerPorts(c.ports)) {
				const key = `${parsed.hostIp}:${parsed.hostPort}/${parsed.protocol}`;
				if (seen.has(key)) continue;
				seen.add(key);
				portsList.push({
					hostPort: parsed.hostPort,
					containerPort: parsed.containerPort,
					ip: parsed.hostIp,
					serviceName: c.name
				});
			}
		}
		return portsList;
	});

	function getCategoryMeta(targetNode: TopologyNode) {
		const isCompose =
			targetNode.subtitle?.toLowerCase().includes('compose') ||
			matchedService?.type === 'compose' ||
			targetNode.raw?.type === 'compose';

		if (targetNode.type === 'internet') {
			return { label: 'Public Gateway', icon: Globe, color: 'text-[var(--status-blue)]' };
		}
		if (targetNode.type === 'proxy') {
			return { label: 'Caddy Reverse Proxy', icon: Globe, color: 'text-[var(--accent)]' };
		}
		if (targetNode.type === 'port') {
			return { label: 'Host Port Binding', icon: Plugs, color: 'text-[var(--status-amber)]' };
		}
		if (targetNode.type === 'domain') {
			return { label: 'Ingress Domain', icon: Globe, color: 'text-[var(--accent)]' };
		}
		if (targetNode.type === 'group' && targetNode.groupType === 'project') {
			return { label: 'Project Space', icon: Folder, color: 'text-[var(--accent)]' };
		}
		if (targetNode.type === 'group') {
			return { label: 'Workload Stack', icon: Stack, color: 'text-[var(--accent)]' };
		}
		if (isCompose) {
			return { label: 'Compose Service', icon: Stack, color: 'text-[var(--accent)]' };
		}
		if (targetNode.type === 'container') {
			return { label: 'Container Instance', icon: Cube, color: 'text-[var(--status-green)]' };
		}
		if (targetNode.type === 'volume') {
			return { label: 'Storage Volume', icon: HardDrive, color: 'text-[var(--status-amber)]' };
		}
		if (targetNode.type === 'network') {
			return { label: 'Bridge Network', icon: TreeStructure, color: 'text-[var(--status-blue)]' };
		}
		return { label: 'Service', icon: AppWindow, color: 'text-[var(--text-secondary)]' };
	}
</script>

{#if node}
	{@const meta = getCategoryMeta(node)}
	{@const CategoryIcon = meta.icon}

	<aside
		class="z-20 flex h-full w-full flex-col overflow-hidden border-l border-[var(--border)] bg-[var(--bg-shell)] select-text"
	>
		<!-- 1. Drawer Header -->
		<div
			class="flex shrink-0 items-center justify-between border-b border-[var(--border)] bg-[var(--bg-panel)] px-4 py-3"
		>
			<div class="flex min-w-0 items-center gap-2">
				<div
					class="flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] {meta.color}"
				>
					<CategoryIcon size={15} weight="bold" />
				</div>
				<div class="min-w-0">
					<span class="block truncate text-xs font-semibold text-[var(--text-tertiary)]">
						{meta.label}
					</span>
				</div>
			</div>

			<div class="flex shrink-0 items-center gap-1.5">
				<Kbd class="hidden sm:inline-block">Esc</Kbd>
				<button
					type="button"
					onclick={(e) => {
						e.stopPropagation();
						onclose();
					}}
					class="flex h-7 w-7 cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
					aria-label="Close drawer"
				>
					<X size={14} />
				</button>
			</div>
		</div>

		<!-- 2. Scrollable Body Content -->
		<div class="flex flex-1 flex-col gap-4 overflow-y-auto p-4 text-left">
			<div class="flex flex-col gap-1.5 border-b border-[var(--border-subtle)] pb-3">
				<div class="flex items-start justify-between gap-2">
					<h3 class="text-base leading-snug font-semibold break-words text-[var(--text-primary)]">
						{node.title}
					</h3>
					{#if node.status}
						<div class="shrink-0 pt-0.5">
							<StatusBadge status={node.status} size="sm" />
						</div>
					{/if}
				</div>

				{#if node.subtitle}
					<p class="text-xs leading-relaxed text-[var(--text-secondary)]">
						{node.subtitle}
					</p>
				{/if}
			</div>

			{#if node.groupType === 'project'}
				<ProjectInspector
					proj={matchedProject || raw}
					services={projectServicesList}
					containers={projectContainersList}
					domains={projectDomainsList}
					volumes={projectVolumesList}
					publishedPorts={projectPublishedPorts}
					{onFocusProject}
				/>
			{:else if node.type === 'service' || node.type === 'group'}
				<ServiceInspector
					service={matchedService || raw}
					containers={serviceContainersList}
					domains={serviceDomainsList}
					{raw}
				/>
			{:else if node.type === 'container'}
				<ContainerInspector {node} cnt={matchedContainer} {raw} />
			{:else if node.type === 'port'}
				<PortInspector {node} />
			{:else if node.type === 'domain'}
				<DomainInspector {node} {raw} trace={domainTrace} />
			{:else if node.type === 'proxy'}
				<ProxyInspector {server} {domains} />
			{:else if node.type === 'internet'}
				<InternetInspector {server} />
			{/if}

			{#if node.id}
				<div
					class="flex items-center justify-between border-t border-[var(--border-subtle)] pt-2 text-[10.5px] text-[var(--text-tertiary)]"
				>
					<span>ID: <code class="font-mono text-[var(--text-secondary)]">{node.id}</code></span>
					<CopyButton text={node.id} size={11} label="Copy ID" variant="inline" />
				</div>
			{/if}
		</div>
	</aside>
{/if}
