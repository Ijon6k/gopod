<script lang="ts">
	import { goto } from '$app/navigation';
	import { Button, PageHeader, SkeletonCard } from '$lib/components/ui';
	import { authStore } from '$lib/stores/auth.svelte';
	import {
		server,
		services,
		deployments,
		projects,
		domains,
		containers,
		cpuHistory,
		memoryHistory,
		storageHistory,
		dataStore
	} from '$lib/data';
	import { engineLabel, engineVersionLabel } from '$lib/utils/engine';
	import HomeKpiRow from '$lib/components/features/home/HomeKpiRow.svelte';
	import NeedsAttention from '$lib/components/features/home/NeedsAttention.svelte';
	import ProjectList from '$lib/components/features/home/ProjectList.svelte';
	import ActiveDomainsCard from '$lib/components/features/home/ActiveDomainsCard.svelte';
	import RecentDeployments from '$lib/components/features/home/RecentDeployments.svelte';
	import QuickActionsCard from '$lib/components/features/home/QuickActionsCard.svelte';
	import OnboardingCard from '$lib/components/features/home/OnboardingCard.svelte';
	import { detectHomeIncidents } from '$lib/components/features/home/home-helpers';

	let booted = $derived(Boolean(server?.hostname));

	let totalServices = $derived(services.length);
	let runningServices = $derived(
		services.filter((s) => s.status === 'running' || s.status === 'healthy').length
	);
	let degradedServices = $derived(
		services.filter(
			(s) => s.status === 'failed' || s.status === 'degraded' || s.status === 'unhealthy'
		).length
	);
	let inFlight = $derived(
		deployments.filter((d) => d.status === 'building' || d.status === 'deploying').length
	);

	let incidents = $derived(detectHomeIncidents({ containers, services, deployments, projects }));

	let freshInstall = $derived(projects.length === 0 && deployments.length === 0);

	function shortUptime(raw?: string): string {
		if (!raw) return '';
		const cleaned = raw
			.replace(/\s*\([^)]*\)\s*/g, ' ')
			.replace(/\s*\d+(?:\.\d+)?s\b/g, '')
			.replace(/^0h\s*/, '')
			.replace(/\s+/g, ' ')
			.trim();
		return cleaned || '< 1m';
	}

	let hostMeta = $derived(
		[
			server.hostname,
			[engineLabel(server), engineVersionLabel(server)].filter(Boolean).join(' '),
			server.rootless ? 'Rootless' : 'Root',
			server.uptime ? `up ${shortUptime(server.uptime)}` : ''
		]
			.filter(Boolean)
			.join(' · ')
	);

	$effect(() => {
		if (!authStore.isAuthenticated) return;
		dataStore.startStreamingStats();
		return () => dataStore.stopStreamingStats();
	});
</script>

<svelte:head>
	<title>Overview — GOPOD</title>
</svelte:head>

<div class="flex w-full flex-col gap-4">
	<PageHeader title="Overview">
		{#snippet meta()}
			{#if booted}
				<span
					class="inline-flex min-w-0 items-center gap-2 text-xs text-[var(--text-tertiary)] sm:whitespace-nowrap"
				>
					<span
						class="size-1.5 shrink-0 animate-pulse rounded-full bg-[var(--status-green)]"
						aria-hidden="true"
					></span>
					<span class="truncate">{hostMeta}</span>
				</span>
			{/if}
		{/snippet}
		{#snippet actions()}
			<Button variant="primary" size="sm" onclick={() => goto('/projects/new')}>New project</Button>
		{/snippet}
	</PageHeader>

	{#if booted}
		<!-- Row 1: 4 Flat KPI Cards -->
		<HomeKpiRow
			{server}
			{runningServices}
			{totalServices}
			degradedServices={incidents.length}
			{cpuHistory}
			{memoryHistory}
			{storageHistory}
		/>

		<!-- Row 2: Dynamic Needs Attention Strip -->
		<NeedsAttention {incidents} inFlightDeployments={inFlight} />

		<!-- Row 3: Split Bento Grid (7 : 5) -->
		{#if freshInstall}
			<OnboardingCard />
		{:else}
			<div class="grid grid-cols-12 items-start gap-4">
				<div class="col-span-12 flex flex-col gap-4 lg:col-span-7">
					<ProjectList {projects} {services} {deployments} {domains} />
					<ActiveDomainsCard {domains} {projects} {services} />
				</div>
				<div class="col-span-12 flex flex-col gap-4 lg:col-span-5">
					<RecentDeployments {deployments} />
					<QuickActionsCard
						{server}
						{containers}
						projectsCount={projects.length}
						domainsCount={domains.length}
					/>
				</div>
			</div>
		{/if}
	{:else}
		<div class="flex flex-col gap-4">
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
				<SkeletonCard lines={2} class="min-h-[96px]" />
				<SkeletonCard lines={2} class="min-h-[96px]" />
				<SkeletonCard lines={2} class="min-h-[96px]" />
				<SkeletonCard lines={2} class="min-h-[96px]" />
			</div>
			<SkeletonCard lines={1} class="min-h-[44px]" />
			<div class="grid grid-cols-12 gap-4">
				<SkeletonCard lines={5} class="col-span-12 min-h-[260px] lg:col-span-7" />
				<SkeletonCard lines={5} class="col-span-12 min-h-[260px] lg:col-span-5" />
			</div>
		</div>
	{/if}
</div>
