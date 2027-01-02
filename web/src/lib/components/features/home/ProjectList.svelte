<script lang="ts">
	import { goto } from '$app/navigation';
	import { Badge, Button, Empty, LayerCard, StatusBadge } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import { formatMemory, pluralize } from '$lib/utils/format';
	import { ArrowRight } from 'phosphor-svelte';
	import type { Deployment, Domain, Project, Service } from '$lib/types';
	import { rankHomeProjects } from './home-helpers';

	interface Props {
		projects: Project[];
		services: Service[];
		deployments: Deployment[];
		domains: Domain[];
		class?: string;
	}

	let { projects, services, deployments, domains, class: className = '' }: Props = $props();

	let ranked = $derived(rankHomeProjects(projects, services, deployments, domains, 6));
</script>

<LayerCard class={cn('flex flex-col overflow-hidden p-0', className)}>
	<div
		class="flex items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-3"
	>
		<div class="flex items-center gap-2">
			<h2 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Projects</h2>
			<Badge variant="neutral" class="text-[11px] tabular-nums">{ranked.total}</Badge>
		</div>
		{#if ranked.total > 0}
			<button
				type="button"
				onclick={() => goto('/projects')}
				class="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-xs whitespace-nowrap text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
			>
				View all ({ranked.total})
				<ArrowRight size={12} />
			</button>
		{/if}
	</div>

	<div class="p-4">
		{#if ranked.total === 0}
			<Empty
				size="sm"
				title="No projects yet"
				description="Create a project to group services, deployments, and domains."
			>
				{#snippet contents()}
					<Button variant="primary" size="sm" onclick={() => goto('/projects/new')}>
						New project
					</Button>
				{/snippet}
			</Empty>
		{:else}
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				{#each ranked.visible as item (item.project.id)}
					<button
						type="button"
						onclick={() => goto(`/projects/${item.project.id}`)}
						class="flex cursor-pointer flex-col justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] p-3.5 text-left transition-colors hover:border-[var(--border)] hover:bg-[var(--bg-table-row-hover)]"
					>
						<div class="flex items-start justify-between gap-2">
							<span class="truncate text-[13px] font-semibold text-[var(--text-primary)]">
								{item.project.name}
							</span>
							<StatusBadge status={item.derivedStatus} size="sm" />
						</div>
						<div
							class="flex items-center justify-between gap-2 text-xs text-[var(--text-tertiary)] tabular-nums"
						>
							<span class="truncate">
								{item.runningServices}/{item.totalServices}
								{pluralize(item.totalServices, 'service')} · {item.domainCount}
								{pluralize(item.domainCount, 'domain')}
							</span>
							<span class="shrink-0 text-[var(--text-muted)]">
								{item.project.cpu.toFixed(1)}% · {formatMemory(item.project.memory)}
							</span>
						</div>
					</button>
				{/each}
			</div>
		{/if}
	</div>
</LayerCard>
