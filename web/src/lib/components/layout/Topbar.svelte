<script lang="ts">
	import { onMount } from 'svelte';
	import { cn } from '$lib/utils/cn';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { projects, services, getProjectDomains, dataStore } from '$lib/data';
	import { DropdownMenu, useSidebar } from 'kumo-svelte';
	import { Kbd, StatusBadge, Button, ConfirmDialog, Banner } from '$lib/components/ui';
	import CommandPaletteModal from './CommandPaletteModal.svelte';
	import MobileSearchBar from './MobileSearchBar.svelte';
	import CreateServiceModal from '$lib/components/features/services/create/CreateServiceModal.svelte';
	import { CreateProjectModal } from '$lib/components/features/projects';
	import { MagnifyingGlass, Plus, CaretDown, List, Trash, WarningCircle } from 'phosphor-svelte';

	let openCommandPalette = $state(false);
	let isCreateProjectOpen = $state(false);
	let isCreateServiceOpen = $state(false);
	let isDeleteProjectOpen = $state(false);
	let isMac = $state(false);
	const sidebar = useSidebar();

	onMount(() => {
		isMac =
			typeof navigator !== 'undefined' &&
			/(Mac|iPhone|iPod|iPad)/i.test(navigator.userAgent || navigator.platform || '');
	});

	function handleKeydown(e: KeyboardEvent) {
		if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
			e.preventDefault();
			if (window.matchMedia('(max-width: 767px)').matches) {
				document.getElementById('mobile-global-search')?.focus();
				return;
			}
			openCommandPalette = true;
		}
	}

	// Breadcrumb logic
	const labels: Record<string, string[]> = {
		'/': ['Home'],
		'/projects': ['Projects'],
		'/projects/new': ['Projects', 'New project'],
		'/projects/new-service': ['Projects', 'New service'],
		'/runtime': ['Runtime'],
		'/networking': ['Networking'],
		'/deployments': ['Deployments'],
		'/templates': ['Templates'],
		'/monitoring': ['Monitoring'],
		'/topology': ['Topology'],
		'/credentials': ['Credentials'],
		'/access': ['Access Control'],
		'/audit-log': ['Audit log'],
		'/settings': ['Settings']
	};

	let crumbs = $derived.by(() => {
		const pathname = page.url.pathname;
		const parts = pathname.split('/').filter(Boolean);
		const projectId =
			parts[0] === 'projects' && !['new', 'new-service'].includes(parts[1] ?? '')
				? parts[1]
				: undefined;
		const project = projects.find((p) => p.id === projectId);
		const serviceId = parts[2] === 'services' ? parts[3] : undefined;
		const service = services.find((s) => s.id === serviceId);

		if (labels[pathname])
			return { items: labels[pathname], project: undefined, service: undefined };

		if (project) {
			const items = [
				'Projects',
				project.name,
				...(parts[2] === 'new-service' ? ['New service'] : service ? [service.name] : [])
			];
			return { items, project, service };
		}

		const sectionKey = parts.length ? '/' + parts[0] : '/';
		if (labels[sectionKey]) {
			return { items: labels[sectionKey], project: undefined, service: undefined };
		}
		const fallback = parts.length ? parts[0].charAt(0).toUpperCase() + parts[0].slice(1) : 'Home';
		return { items: [fallback], project: undefined, service: undefined };
	});

	let projectServices = $derived(
		crumbs.project ? services.filter((s) => s.projectId === crumbs.project?.id) : []
	);
	let isProjectDetailPage = $derived(Boolean(crumbs.project && !crumbs.service));
	let projectDomains = $derived(crumbs.project ? getProjectDomains(crumbs.project.id) : []);
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- Level 1: Global Context - Sticky Docked Topbar (Flush Top) -->
<header
	class="relative flex h-12 w-full shrink-0 items-center justify-between gap-2 border-b border-[var(--border)] bg-[var(--bg-panel)] px-3 text-xs md:px-4"
>
	<!-- Left section: Context Switcher & Breadcrumbs -->
	<div class="flex min-w-0 flex-1 items-center gap-2 sm:gap-3 md:flex-none">
		<!-- Mobile hamburger: opens Kumo offcanvas drawer -->
		<button
			type="button"
			onclick={() => sidebar.setOpenMobile(!sidebar.openMobile)}
			aria-label="Open navigation menu"
			class="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-md border border-[var(--border)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] md:hidden"
		>
			<List size={17} />
		</button>
		<MobileSearchBar />
		<!-- Breadcrumbs & Dynamic Switcher with Kumo DropdownMenu -->
		<nav class="hidden min-w-0 items-center gap-1 overflow-hidden md:flex" aria-label="Breadcrumbs">
			{#each crumbs.items as crumb, index}
				<span
					class={cn(
						'flex items-center gap-1 text-[13px] whitespace-nowrap text-[var(--text-tertiary)]',
						index === crumbs.items.length - 1 && 'font-medium text-[var(--text-primary)]'
					)}
				>
					{#if index > 0}
						<span class="text-[var(--text-muted)] select-none">/</span>
					{/if}

					{#if crumbs.project && crumb === crumbs.project.name}
						<DropdownMenu>
							<DropdownMenu.Trigger
								class="flex cursor-pointer items-center gap-1 rounded border-0 bg-transparent px-1 py-0.5 text-[13px] font-medium text-[var(--text-primary)] outline-none hover:bg-[var(--bg-hover)] hover:text-[var(--accent)]"
							>
								<span class="max-w-[120px] truncate sm:max-w-[160px]">{crumbs.project.name}</span>
								<CaretDown size={11} class="text-[var(--text-tertiary)]" />
							</DropdownMenu.Trigger>
							<DropdownMenu.Content class="w-48">
								{#each projects as item}
									<DropdownMenu.Item
										onclick={() => goto(`/projects/${item.id}`)}
										selected={item.id === crumbs.project?.id}
									>
										<span class="truncate text-xs">{item.name}</span>
									</DropdownMenu.Item>
								{/each}
								<DropdownMenu.Separator />
								<DropdownMenu.Item onclick={() => goto('/projects')}>
									<span class="text-xs">All projects</span>
								</DropdownMenu.Item>
								<DropdownMenu.Item onclick={() => (isCreateProjectOpen = true)}>
									<span class="flex items-center gap-1.5 text-xs font-medium text-[var(--accent)]">
										<Plus size={12} /> New project
									</span>
								</DropdownMenu.Item>
								{#if crumbs.project}
									<DropdownMenu.Item onclick={() => (isCreateServiceOpen = true)}>
										<span
											class="flex items-center gap-1.5 text-xs font-medium text-[var(--accent)]"
										>
											<Plus size={12} /> New service
										</span>
									</DropdownMenu.Item>
								{/if}
							</DropdownMenu.Content>
						</DropdownMenu>
					{:else if crumbs.service && crumb === crumbs.service.name}
						<DropdownMenu>
							<DropdownMenu.Trigger
								class="flex cursor-pointer items-center gap-1 rounded border-0 bg-transparent px-1 py-0.5 text-[13px] font-medium text-[var(--text-primary)] outline-none hover:bg-[var(--bg-hover)] hover:text-[var(--accent)]"
							>
								<span class="max-w-[120px] truncate sm:max-w-[160px]">{crumbs.service.name}</span>
								<CaretDown size={11} class="text-[var(--text-tertiary)]" />
							</DropdownMenu.Trigger>
							<DropdownMenu.Content class="w-52">
								{#each projectServices as item}
									<DropdownMenu.Item
										onclick={() => goto(`/projects/${crumbs.project?.id}/services/${item.id}`)}
										selected={item.id === crumbs.service?.id}
									>
										<div class="flex items-center gap-1.5 truncate text-xs">
											<span class="truncate">{item.name}</span>
											<span
												class="rounded border border-[var(--border)] bg-[var(--bg-surface)] px-1 font-mono text-[10px] text-[var(--text-muted)]"
											>
												{item.type}
											</span>
										</div>
									</DropdownMenu.Item>
								{/each}
								{#if projectServices.length === 0}
									<div class="px-2 py-1.5 text-xs text-[var(--text-muted)]">
										No services in project
									</div>
								{/if}
								<DropdownMenu.Separator />
								<DropdownMenu.Item onclick={() => (isCreateServiceOpen = true)}>
									<span class="flex items-center gap-1.5 text-xs font-medium text-[var(--accent)]">
										<Plus size={12} /> New service
									</span>
								</DropdownMenu.Item>
							</DropdownMenu.Content>
						</DropdownMenu>
					{:else}
						<span class="truncate">{crumb}</span>
					{/if}
				</span>
			{/each}
		</nav>

		{#if isProjectDetailPage && crumbs.project}
			<div class="hidden shrink-0 items-center gap-2 sm:flex">
				<StatusBadge status={crumbs.project.status} size="sm" />
				<span class="text-xs whitespace-nowrap text-[var(--text-tertiary)]">
					{projectServices.length}
					{projectServices.length === 1 ? 'service' : 'services'} · {projectDomains.length}
					{projectDomains.length === 1 ? 'domain' : 'domains'}
				</span>
			</div>
		{/if}
	</div>

	<!-- Right section: Quick Search (Cmd+K), Theme Toggle & Profile-free layout -->
	<div class="flex items-center gap-2">
		<!-- Unified Search Bar & Command Palette Trigger (Cmd+K / Ctrl+K) -->
		<button
			type="button"
			onclick={() => (openCommandPalette = true)}
			title="Search GOPOD ({isMac ? '⌘K' : 'Ctrl K'})"
			aria-label="Search GOPOD"
			class="group hidden h-8 w-8 cursor-pointer items-center justify-center rounded-md border border-kumo-line bg-kumo-control text-xs text-kumo-subtle shadow-xs transition-colors hover:border-kumo-focus hover:bg-kumo-base hover:text-kumo-default sm:flex sm:h-7.5 sm:w-[170px] sm:justify-between sm:px-2.5 md:w-[210px]"
		>
			<div class="flex items-center gap-2 truncate">
				<MagnifyingGlass
					size={15}
					class="shrink-0 text-kumo-muted transition-colors group-hover:text-kumo-default"
				/>
				<span class="hidden truncate text-xs font-normal sm:inline">Search…</span>
			</div>
			<Kbd
				class="hidden shrink-0 border-kumo-hairline bg-kumo-recessed text-[10px] text-kumo-subtle transition-colors group-hover:border-kumo-line group-hover:text-kumo-default sm:inline"
			>
				{isMac ? '⌘K' : 'Ctrl K'}
			</Kbd>
		</button>

		{#if isProjectDetailPage && crumbs.project}
			<Button
				variant="primary"
				size="sm"
				class="h-7.5 shrink-0 whitespace-nowrap"
				onclick={() => (isCreateServiceOpen = true)}
			>
				<Plus size={13} /> New service
			</Button>
			<button
				type="button"
				onclick={() => (isDeleteProjectOpen = true)}
				class="flex h-7.5 w-7.5 shrink-0 cursor-pointer items-center justify-center rounded-md border border-[var(--border)] bg-[var(--bg-surface)] text-[var(--text-tertiary)] transition-colors hover:border-[var(--status-red-muted)] hover:bg-[var(--status-red-muted)] hover:text-[var(--status-red)]"
				title="Delete project"
				aria-label="Delete project"
			>
				<Trash size={14} />
			</button>
		{/if}
	</div>
</header>

<CommandPaletteModal bind:open={openCommandPalette} />

{#if isCreateProjectOpen}
	<CreateProjectModal
		bind:open={isCreateProjectOpen}
		onclose={() => (isCreateProjectOpen = false)}
	/>
{/if}

{#if isCreateServiceOpen}
	<CreateServiceModal
		projectId={crumbs.project?.id}
		bind:open={isCreateServiceOpen}
		onclose={() => (isCreateServiceOpen = false)}
	/>
{/if}

{#if isProjectDetailPage && crumbs.project}
	{@const activeProject = crumbs.project}
	<ConfirmDialog
		open={isDeleteProjectOpen}
		title={`Delete Project "${activeProject.name}"?`}
		description={projectServices.length === 0
			? 'This action cannot be undone. This will permanently delete the project record and its configurations.'
			: undefined}
		confirmText="Delete Project"
		confirmDisabled={projectServices.length > 0}
		oncancel={() => (isDeleteProjectOpen = false)}
		onconfirm={async () => {
			await dataStore.deleteProject(activeProject.id);
			isDeleteProjectOpen = false;
			goto('/projects');
		}}
	>
		{#if projectServices.length > 0}
			<Banner variant="alert" size="sm" class="shadow-xs">
				{#snippet icon()}
					<WarningCircle size={18} weight="fill" class="text-kumo-warning shrink-0" />
				{/snippet}
				<div class="flex flex-col gap-1 text-xs">
					<strong class="text-kumo-warning font-semibold">
						Active services detected ({projectServices.length})
					</strong>
					<span class="text-kumo-warning/90 leading-relaxed">
						Safety policy: You have active services in this project. Please terminate and delete all
						services before deleting the project.
					</span>
				</div>
			</Banner>
		{/if}
	</ConfirmDialog>
{/if}
