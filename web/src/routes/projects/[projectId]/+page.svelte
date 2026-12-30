<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		StatusBadge,
		Tabs,
		ConfirmDialog,
		Banner,
		Button,
		SearchInput,
		Select
	} from '$lib/components/ui';
	import {
		getProjectById,
		getProjectServices,
		getProjectDomains,
		getProjectDeployments,
		dataStore
	} from '$lib/data';
	import CreateServiceModal from '$lib/components/features/services/create/CreateServiceModal.svelte';
	import {
		ProjectBackupsView,
		ProjectServicesTab,
		ProjectDeploymentsTab
	} from '$lib/components/features/projects';
	import type { WorkloadChoice } from '$lib/components/features/services/create/WorkloadTypeSelector.svelte';
	import {
		Plus,
		SpinnerGap,
		Trash,
		WarningCircle,
		SquaresFour,
		List,
		ShareNetwork
	} from 'phosphor-svelte';
	import type { Project } from '$lib/types';
	import { untrack } from 'svelte';
	import { api } from '$lib/api';

	let projectId = $derived(page.params.projectId ?? '');
	let directProject = $state<Project | null>(null);
	let isProjectLoading = $state(true);
	let lastResolvedProjectId = '';

	let project = $derived(directProject ?? (projectId ? getProjectById(projectId) : undefined));
	let services = $derived(projectId ? getProjectServices(projectId) : []);
	let projectDomains = $derived(projectId ? getProjectDomains(projectId) : []);
	let projectDeployments = $derived(projectId ? getProjectDeployments(projectId) : []);

	$effect(() => {
		const pId = projectId;
		if (!pId) return;

		let active = true;

		untrack(() => {
			if (lastResolvedProjectId === pId) return;
			lastResolvedProjectId = pId;

			async function resolveProject() {
				const existing = getProjectById(pId);
				if (existing) {
					directProject = existing;
					isProjectLoading = false;
					return;
				}

				isProjectLoading = true;
				try {
					const p = await api.projects.get(pId);
					if (!active) return;
					if (p) {
						const fullProj: Project = {
							id: p.id,
							name: p.name,
							description: p.description || '',
							status: 'healthy',
							services: [],
							domains: [],
							cpu: 0,
							memory: 0,
							memoryTotal: 0,
							createdAt: p.createdAt || new Date().toISOString()
						};
						directProject = fullProj;
						const idx = dataStore.projects.findIndex((item) => item.id === fullProj.id);
						if (idx >= 0) {
							dataStore.projects[idx] = fullProj;
						} else {
							dataStore.projects.push(fullProj);
						}
					}
				} catch {
					// Silently handle
				} finally {
					if (active) isProjectLoading = false;
				}
			}

			resolveProject();
		});

		return () => {
			active = false;
		};
	});

	let activeTab = $state<'services' | 'backups' | 'deployments'>('services');
	let searchQuery = $state('');
	let selectedCategory = $state<'all' | 'application' | 'quadlet' | 'compose' | 'database'>('all');
	let viewMode = $state<'cards' | 'table' | 'topology'>('cards');
	let projectTabs = $derived([
		{ id: 'services', label: `Services (${services.length})` },
		{ id: 'backups', label: 'Volumes & Backups' },
		{ id: 'deployments', label: `Deployments (${projectDeployments.length})` }
	]);

	const categoryFilterOptions = [
		{ label: 'All types', value: 'all' },
		{ label: 'Applications', value: 'application' },
		{ label: 'Compose & Stacks', value: 'compose' },
		{ label: 'Quadlet', value: 'quadlet' },
		{ label: 'Databases', value: 'database' }
	];

	let isCreateModalOpen = $state(false);
	let isDeleteProjectOpen = $state(false);
	let modalInitialType = $state<WorkloadChoice>('application');

	function handleCreateService(type: WorkloadChoice = 'application') {
		modalInitialType = type;
		isCreateModalOpen = true;
	}
</script>

<svelte:head>
	<title>{project?.name ?? 'Project'} — GOPOD</title>
</svelte:head>

{#if isProjectLoading && !project}
	<div class="flex flex-col items-center justify-center gap-3 py-24 text-[var(--text-tertiary)]">
		<SpinnerGap size={24} class="animate-spin text-[var(--accent)]" />
		<span class="text-xs">Loading project…</span>
	</div>
{:else if project}
	<div class="flex w-full flex-col gap-4">
		<!-- Compact Project Header -->
		<div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
			<div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
				<h1 class="m-0 truncate text-lg font-semibold tracking-tight text-[var(--text-primary)]">
					{project.name}
				</h1>
				<StatusBadge status={project.status} size="sm" />
				<span class="text-xs text-[var(--text-tertiary)]">
					{services.length}
					{services.length === 1 ? 'service' : 'services'} · {projectDomains.length}
					{projectDomains.length === 1 ? 'domain' : 'domains'}
				</span>
			</div>

			<div class="flex shrink-0 flex-wrap items-center gap-2 sm:flex-nowrap">
				{#if activeTab === 'services'}
					<div class="w-44 shrink-0 sm:w-56">
						<SearchInput
							bind:value={searchQuery}
							placeholder="Search services…"
							class="w-full text-xs"
						/>
					</div>
					<Button
						variant="primary"
						size="sm"
						class="shrink-0 whitespace-nowrap"
						onclick={() => handleCreateService('application')}
					>
						<Plus size={13} /> New service
					</Button>
				{/if}
				<button
					type="button"
					onclick={() => (isDeleteProjectOpen = true)}
					class="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-md border border-[var(--border)] bg-[var(--bg-surface)] text-[var(--text-tertiary)] transition-colors hover:border-[var(--status-red-muted)] hover:bg-[var(--status-red-muted)] hover:text-[var(--status-red)]"
					title="Delete project"
					aria-label="Delete project"
				>
					<Trash size={14} />
				</button>
			</div>
		</div>

		<!-- Clean, Modular Confirm Dialog for Project Deletion -->
		<ConfirmDialog
			open={isDeleteProjectOpen}
			title={`Delete Project "${project.name}"?`}
			description={services.length === 0
				? 'This action cannot be undone. This will permanently delete the project record and its configurations.'
				: undefined}
			confirmText="Delete Project"
			confirmDisabled={services.length > 0}
			oncancel={() => (isDeleteProjectOpen = false)}
			onconfirm={async () => {
				await dataStore.deleteProject(project.id);
				isDeleteProjectOpen = false;
				goto('/projects');
			}}
		>
			{#if services.length > 0}
				<Banner variant="alert" size="sm" class="shadow-xs">
					{#snippet icon()}
						<WarningCircle size={18} weight="fill" class="text-kumo-warning shrink-0" />
					{/snippet}
					<div class="flex flex-col gap-1 text-xs">
						<strong class="text-kumo-warning font-semibold">
							Active services detected ({services.length})
						</strong>
						<span class="text-kumo-warning/90 leading-relaxed">
							Safety policy: You have active services in this project. Please terminate and delete
							all services before deleting the project.
						</span>
					</div>
				</Banner>
			{/if}
		</ConfirmDialog>

		<!-- Consolidated Tabs + Service Filter + View Switcher Row -->
		<div
			class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] pb-0"
		>
			<div class="min-w-0 flex-1 [&>*]:border-b-0">
				<Tabs tabs={projectTabs} bind:active={activeTab} />
			</div>

			{#if activeTab === 'services'}
				<div class="flex items-center gap-2 pb-1.5">
					<Select
						value={selectedCategory}
						onValueChange={(val) => {
							if (
								val === 'all' ||
								val === 'application' ||
								val === 'quadlet' ||
								val === 'compose' ||
								val === 'database'
							) {
								selectedCategory = val;
							}
						}}
						options={categoryFilterOptions}
						size="sm"
						class="w-36 text-xs"
					/>

					{#if services.length > 0}
						<div
							class="inline-flex items-center rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-shell)] p-0.5"
						>
							<button
								type="button"
								onclick={() => (viewMode = 'cards')}
								class="flex h-7 w-7 cursor-pointer items-center justify-center rounded-[calc(var(--radius-sm)-2px)] border-0 transition-colors {viewMode ===
								'cards'
									? 'bg-[var(--bg-surface)] font-medium text-[var(--text-primary)]'
									: 'bg-transparent text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
								title="Grid view"
								aria-label="Grid view"
							>
								<SquaresFour size={14} />
							</button>
							<button
								type="button"
								onclick={() => (viewMode = 'table')}
								class="flex h-7 w-7 cursor-pointer items-center justify-center rounded-[calc(var(--radius-sm)-2px)] border-0 transition-colors {viewMode ===
								'table'
									? 'bg-[var(--bg-surface)] font-medium text-[var(--text-primary)]'
									: 'bg-transparent text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
								title="List view"
								aria-label="List view"
							>
								<List size={14} />
							</button>
							<button
								type="button"
								onclick={() => (viewMode = 'topology')}
								class="flex h-7 w-7 cursor-pointer items-center justify-center rounded-[calc(var(--radius-sm)-2px)] border-0 transition-colors {viewMode ===
								'topology'
									? 'bg-[var(--bg-surface)] font-medium text-[var(--text-primary)]'
									: 'bg-transparent text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
								title="Topology view"
								aria-label="Topology view"
							>
								<ShareNetwork size={14} />
							</button>
						</div>
					{/if}
				</div>
			{/if}
		</div>

		{#if activeTab === 'services'}
			<!-- Services Inventory -->
			<ProjectServicesTab
				{project}
				{services}
				{projectDomains}
				{searchQuery}
				{selectedCategory}
				{viewMode}
				oncreateService={handleCreateService}
			/>

			<!-- Recent Deployments Preview (hidden in Topology mode for full canvas focus) -->
			{#if projectDeployments.length > 0 && viewMode !== 'topology'}
				<ProjectDeploymentsTab
					{project}
					deployments={projectDeployments}
					title="Recent deployments"
					limit={5}
				/>
			{/if}
		{:else if activeTab === 'backups'}
			<ProjectBackupsView projectId={project.id} />
		{:else if activeTab === 'deployments'}
			<ProjectDeploymentsTab
				{project}
				deployments={projectDeployments}
				title="All Project Deployments"
			/>
		{/if}
	</div>

	<!-- Create Service Modal -->
	<CreateServiceModal
		projectId={project.id}
		bind:open={isCreateModalOpen}
		initialType={modalInitialType}
		onclose={() => (isCreateModalOpen = false)}
	/>
{:else}
	<div class="py-12 text-center text-xs text-[var(--text-tertiary)]">Project not found.</div>
{/if}
