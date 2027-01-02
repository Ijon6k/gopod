<script lang="ts">
	import { goto } from '$app/navigation';
	import { StatusBadge } from '$lib/components/ui';
	import { Button, LayerCard, Badge } from '$lib/components/ui';
	import { containers, pods, volumes, networks, server, projects } from '$lib/data';
	import { untrack } from 'svelte';
	import type { WorkloadChoice } from '$lib/components/features/services/create/WorkloadTypeSelector.svelte';
	import {
		TopologyCanvas,
		TopologyInspector,
		computeTopologyGraph,
		computeTopologyStructureKey,
		type SelectedItem
	} from '$lib/components/features/topology';
	import {
		Plus,
		ArrowRight,
		ArrowUpRight,
		SquaresFour,
		List,
		FileText,
		Stack,
		Database,
		GitBranch,
		ShareNetwork,
		CornersOut
	} from 'phosphor-svelte';
	import type { Service, Project, Domain } from '$lib/types';

	interface Props {
		project: Project;
		services: Service[];
		projectDomains: Domain[];
		searchQuery?: string;
		selectedCategory?: 'all' | 'application' | 'quadlet' | 'compose' | 'database';
		viewMode?: 'cards' | 'table' | 'topology';
		oncreateService: (type: WorkloadChoice) => void;
	}

	let {
		project,
		services,
		projectDomains,
		searchQuery = '',
		selectedCategory = 'all',
		viewMode = 'cards',
		oncreateService
	}: Props = $props();

	let topoSelectedItem: SelectedItem = $state(null);

	// Memoize project topology graph so telemetry ticks don't re-create nodes
	let projectStructureKey = $derived(
		computeTopologyStructureKey({
			projects,
			services,
			containers,
			pods,
			domains: projectDomains,
			volumes,
			server,
			viewMode: project.id
		})
	);

	let projectTopologyGraph = $derived.by(() => {
		void projectStructureKey;
		return untrack(() =>
			computeTopologyGraph({
				projects,
				services,
				containers,
				pods,
				domains: projectDomains,
				volumes,
				networks,
				server,
				viewMode: project.id
			})
		);
	});

	// ── Service Category & Search Filtering ──
	let appServices = $derived(services.filter((s) => s.type === 'application'));
	let quadletServices = $derived(services.filter((s) => s.type === 'quadlet'));
	let composeServices = $derived(
		services.filter((s) => s.type === 'compose' || s.type === 'kubernetes' || s.type === 'pod')
	);
	let databaseServices = $derived(
		services.filter(
			(s) =>
				s.type === 'database' ||
				(s.type === 'image' &&
					(s.name.includes('redis') ||
						s.name.includes('postgres') ||
						s.name.includes('mysql') ||
						s.name.includes('mongo') ||
						s.name.includes('db')))
		)
	);

	let filteredServices = $derived.by(() => {
		let list: Service[];
		switch (selectedCategory) {
			case 'application':
				list = appServices;
				break;
			case 'quadlet':
				list = quadletServices;
				break;
			case 'compose':
				list = composeServices;
				break;
			case 'database':
				list = databaseServices;
				break;
			default:
				list = services;
		}
		const q = searchQuery.trim().toLowerCase();
		if (!q) return list;
		return list.filter(
			(s) =>
				s.name.toLowerCase().includes(q) ||
				(s.image && s.image.toLowerCase().includes(q)) ||
				(s.source && s.source.toLowerCase().includes(q)) ||
				s.type.toLowerCase().includes(q)
		);
	});

	function getCategoryLabel(s: Service): string {
		switch (s.type) {
			case 'application':
				return 'Application';
			case 'compose':
				return s.workloads && s.workloads.length > 1
					? `Compose · ${s.workloads.length}`
					: 'Compose';
			case 'pod':
				return s.workloads && s.workloads.length > 1 ? `Pod · ${s.workloads.length}` : 'Pod';
			case 'kubernetes':
				return 'Kubernetes';
			case 'quadlet':
				return 'Quadlet (Systemd)';
			case 'image':
				return 'Container';
			default:
				return 'Service';
		}
	}

	function formatSource(s: Service): string {
		if (s.type === 'quadlet') {
			return s.source || `${s.name}.container`;
		}
		if (s.type === 'application' && s.source) {
			return s.branch ? `${s.source} · ${s.branch}` : s.source;
		}
		if (s.image) return s.image;
		if (s.source) return s.source;
		return '—';
	}

	function getServiceDomain(s: Service): string | undefined {
		if (s.domain) return `${s.domain} :${s.port}`;
		const match = projectDomains.find((d) => d.serviceId === s.id);
		if (match) return `${match.hostname} :${match.containerPort}`;
		return s.port ? `:${s.port}` : undefined;
	}
</script>

<section class="flex flex-col gap-4">
	<!-- Services Content -->
	{#if filteredServices.length === 0 && viewMode !== 'topology'}
		<!-- Contextual Empty State -->
		<div
			class="flex flex-col items-center justify-center gap-3 rounded-[var(--radius-card)] border border-dashed border-[var(--border)] bg-[var(--bg-panel)] p-8 text-center"
		>
			{#if selectedCategory === 'quadlet'}
				<div
					class="mb-1 flex h-10 w-10 items-center justify-center rounded-full bg-[rgba(105,115,168,0.12)] text-[var(--accent)]"
				>
					<FileText size={20} />
				</div>
				<div class="flex max-w-md flex-col gap-1">
					<span class="text-sm font-semibold text-[var(--text-primary)]">
						No Quadlet services found
					</span>
					<p class="m-0 text-xs leading-relaxed text-[var(--text-tertiary)]">
						Quadlet enables declarative systemd container services (<code
							class="text-[var(--accent)]"
						>
							.container
						</code>) that auto-start on host boot, restart cleanly, and integrate natively into
						systemd journal logging.
					</p>
				</div>
				<Button variant="primary" size="sm" onclick={() => oncreateService('quadlet')} class="mt-1">
					<Plus size={13} /> Deploy Quadlet Service
				</Button>
			{:else if selectedCategory === 'compose'}
				<div
					class="mb-1 flex h-10 w-10 items-center justify-center rounded-full bg-[var(--bg-surface)] text-[var(--text-secondary)]"
				>
					<Stack size={20} />
				</div>
				<div class="flex max-w-md flex-col gap-1">
					<span class="text-sm font-semibold text-[var(--text-primary)]">
						No Compose stacks found
					</span>
					<p class="m-0 text-xs leading-relaxed text-[var(--text-tertiary)]">
						Deploy multi-container workloads using Compose YAML or Kubernetes manifests.
					</p>
				</div>
				<Button variant="primary" size="sm" onclick={() => oncreateService('compose')} class="mt-1">
					<Plus size={13} /> Deploy Compose Stack
				</Button>
			{:else if selectedCategory === 'database'}
				<div
					class="mb-1 flex h-10 w-10 items-center justify-center rounded-full bg-[var(--bg-surface)] text-[var(--text-secondary)]"
				>
					<Database size={20} />
				</div>
				<div class="flex max-w-md flex-col gap-1">
					<span class="text-sm font-semibold text-[var(--text-primary)]">
						No Databases deployed
					</span>
					<p class="m-0 text-xs leading-relaxed text-[var(--text-tertiary)]">
						Deploy PostgreSQL, Redis, MySQL, or MongoDB with persistent storage.
					</p>
				</div>
				<Button
					variant="primary"
					size="sm"
					onclick={() => oncreateService('database')}
					class="mt-1"
				>
					<Plus size={13} /> Deploy Database
				</Button>
			{:else}
				<div class="flex max-w-md flex-col gap-1">
					<span class="text-sm font-semibold text-[var(--text-primary)]">No services found</span>
					<p class="m-0 text-xs leading-relaxed text-[var(--text-tertiary)]">
						Deploy your first service to this project.
					</p>
				</div>
				<Button
					variant="secondary"
					size="sm"
					onclick={() => oncreateService('application')}
					class="mt-1"
				>
					<Plus size={13} /> Create your first service
				</Button>
			{/if}
		</div>
	{:else if viewMode === 'cards'}
		<!-- Cards View (Default) -->
		<div class="grid grid-cols-1 gap-3.5 md:grid-cols-2 xl:grid-cols-3">
			{#each filteredServices as svc}
				{@const domainInfo = getServiceDomain(svc)}
				{@const sourceInfo = formatSource(svc)}
				{@const categoryLabel = getCategoryLabel(svc)}
				<LayerCard
					as="a"
					href="/projects/{project.id}/services/{svc.id}"
					class="group hover:border-kumo-line-hover flex h-full cursor-pointer flex-col justify-between gap-4 p-4 text-inherit no-underline transition-colors"
				>
					<div class="flex flex-col gap-2.5">
						<!-- Top Row: Name + Status on left, Category Chip on right -->
						<div class="flex items-start justify-between gap-2">
							<div class="flex min-w-0 items-center gap-2">
								<span
									class="truncate text-sm font-medium text-[var(--text-primary)] transition-colors group-hover:text-[var(--accent)]"
								>
									{svc.name}
								</span>
								<StatusBadge status={svc.status} size="sm" />
							</div>
							<Badge
								size="sm"
								variant={svc.type === 'quadlet' || svc.type === 'kubernetes'
									? 'neutral'
									: 'outline'}
							>
								{categoryLabel}
							</Badge>
						</div>

						<!-- Middle: Description or Source snippet -->
						{#if svc.description}
							<p class="m-0 line-clamp-2 text-xs leading-relaxed text-[var(--text-secondary)]">
								{svc.description}
							</p>
						{:else if sourceInfo && sourceInfo !== '—'}
							<p class="m-0 truncate text-xs font-[var(--font-mono)] text-[var(--text-tertiary)]">
								{sourceInfo}
							</p>
						{/if}
					</div>

					<!-- Bottom Row: Domain / Port info on left, Container info / Arrow on right -->
					<div
						class="flex items-center justify-between border-t border-[var(--border-subtle)] pt-2.5 text-xs text-[var(--text-tertiary)]"
					>
						{#if domainInfo}
							<div
								class="flex items-center gap-1 truncate text-[11px] font-[var(--font-mono)] text-[var(--text-secondary)] group-hover:text-[var(--text-primary)]"
							>
								<ArrowUpRight size={12} class="shrink-0 text-[var(--text-tertiary)]" />
								<span class="truncate">{domainInfo}</span>
							</div>
						{:else if sourceInfo && sourceInfo !== '—'}
							<span
								class="truncate text-[11px] font-[var(--font-mono)] text-[var(--text-tertiary)]"
							>
								{sourceInfo}
							</span>
						{:else}
							<span class="text-[11px] text-[var(--text-tertiary)]">Internal service</span>
						{/if}

						<div class="flex shrink-0 items-center gap-1 text-[11px] text-[var(--text-tertiary)]">
							{#if svc.replicas && svc.replicas > 1}
								<span>{svc.replicas} replicas</span>
							{:else if svc.workloads && svc.workloads.length > 1}
								<span>{svc.workloads.length} containers</span>
							{/if}
							<ArrowRight
								size={12}
								class="ml-0.5 text-[var(--text-tertiary)] opacity-0 transition-opacity group-hover:opacity-100"
							/>
						</div>
					</div>
				</LayerCard>
			{/each}
		</div>
	{:else if viewMode === 'table'}
		<!-- Table / List View -->
		<LayerCard class="divide-y divide-kumo-line overflow-hidden p-0">
			{#each filteredServices as svc}
				{@const domainInfo = getServiceDomain(svc)}
				{@const sourceInfo = formatSource(svc)}
				{@const categoryLabel = getCategoryLabel(svc)}
				<a
					href="/projects/{project.id}/services/{svc.id}"
					class="group flex w-full cursor-pointer items-center justify-between border-0 bg-transparent p-4 text-left text-inherit no-underline transition-colors hover:bg-[var(--bg-hover)]"
				>
					<div class="flex min-w-0 flex-1 flex-col gap-2 sm:flex-row sm:items-center sm:gap-6">
						<!-- Name + Status -->
						<div class="flex min-w-[160px] items-center gap-2.5">
							<span
								class="text-sm font-medium text-[var(--text-primary)] transition-colors group-hover:text-[var(--accent)]"
							>
								{svc.name}
							</span>
							<StatusBadge status={svc.status} size="sm" />
						</div>

						<!-- Category Badge -->
						<div class="min-w-[110px]">
							<Badge
								size="sm"
								variant={svc.type === 'quadlet' || svc.type === 'kubernetes'
									? 'neutral'
									: 'outline'}
							>
								{categoryLabel}
							</Badge>
						</div>

						<!-- Source / Image -->
						<div
							class="max-w-[260px] min-w-[160px] overflow-hidden text-ellipsis whitespace-nowrap"
						>
							<span class="text-[11px] font-[var(--font-mono)] text-[var(--text-tertiary)]">
								{sourceInfo}
							</span>
						</div>

						<!-- Public Endpoint / Port -->
						{#if domainInfo}
							<div
								class="flex items-center gap-1 text-xs font-[var(--font-mono)] text-[var(--text-secondary)]"
							>
								<ArrowUpRight size={13} class="text-[var(--text-tertiary)]" />
								<span>{domainInfo}</span>
							</div>
						{/if}
					</div>

					<span
						class="pl-3 text-[var(--text-tertiary)] opacity-0 transition-opacity group-hover:opacity-100"
					>
						<ArrowRight size={14} />
					</span>
				</a>
			{/each}
		</LayerCard>
	{:else if viewMode === 'topology'}
		<!-- Full-Bleed Project Topology Canvas -->
		<div
			class="relative -mx-4 -mt-3 -mb-28 flex h-[calc(100dvh-108px)] min-h-[560px] overflow-hidden bg-[var(--bg-canvas)] select-none md:-mx-6 md:-mb-6"
		>
			<TopologyCanvas
				graph={projectTopologyGraph}
				selectedItem={topoSelectedItem}
				onselect={(item) => (topoSelectedItem = item)}
			/>

			<!-- Floating Controls in Project Canvas (Top-Left) -->
			<div class="pointer-events-auto absolute top-3 left-3 z-10 flex items-center gap-2">
				<div
					class="flex items-center gap-2 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)]/90 px-3 py-1.5 text-xs shadow-xs backdrop-blur-md"
				>
					<ShareNetwork size={14} class="text-[var(--accent)]" />
					<span class="font-semibold text-[var(--text-primary)]">{project.name} Architecture</span>
					<span class="text-[var(--text-tertiary)]">·</span>
					<span class="text-[11px] text-[var(--text-tertiary)]">
						{projectTopologyGraph.nodes.length} nodes · {projectTopologyGraph.edges.length} links
					</span>
				</div>
			</div>

			<!-- Floating Controls in Project Canvas (Bottom-Right on mobile, Top-Right on desktop) -->
			<div
				class="pointer-events-auto absolute right-3 bottom-3 z-10 flex items-center gap-2 sm:top-3 sm:bottom-auto"
			>
				<a
					href="/topology?project={project.id}"
					class="flex items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)]/90 px-2.5 py-1.5 text-xs text-[var(--text-secondary)] no-underline shadow-xs backdrop-blur-md transition-colors hover:border-[var(--accent)] hover:text-[var(--text-primary)]"
				>
					<CornersOut size={13} />
					<span>Fullscreen</span>
				</a>
			</div>

			<!-- Inspector Drawer if node is clicked -->
			{#if topoSelectedItem}
				<div
					class="pointer-events-auto absolute top-0 right-0 bottom-0 z-20 flex h-full w-80 flex-col shadow-2xl sm:w-88"
				>
					<TopologyInspector
						selected={topoSelectedItem}
						onclose={() => (topoSelectedItem = null)}
					/>
				</div>
			{/if}
		</div>
	{/if}
</section>
