<script lang="ts">
	import { goto } from '$app/navigation';
	import { Empty, LayerCard } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import { formatTimeAgo } from '$lib/utils/format';
	import { ArrowRight } from 'phosphor-svelte';
	import type { Deployment } from '$lib/types';
	import { recentDeploymentsList } from './home-helpers';

	interface Props {
		deployments: Deployment[];
		class?: string;
	}

	let { deployments, class: className = '' }: Props = $props();

	let latest = $derived(recentDeploymentsList(deployments, 6));

	const GENERIC_VERSIONS = new Set(['compose', 'quadlet', 'image', 'latest']);

	function dotTone(status: string): string {
		switch (status.toLowerCase()) {
			case 'success':
			case 'running':
			case 'healthy':
				return 'bg-[var(--status-green)]';
			case 'failed':
			case 'error':
			case 'unhealthy':
				return 'bg-[var(--status-red)]';
			case 'building':
			case 'deploying':
			case 'starting':
				return 'bg-[var(--status-blue)]';
			case 'pending':
			case 'queued':
			case 'degraded':
				return 'bg-[var(--status-amber)]';
			default:
				return 'bg-[var(--status-gray)]';
		}
	}

	function versionLabel(d: Deployment): string {
		if (typeof d.number === 'number' && d.number > 0) return `#${d.number}`;
		if (d.commitHash) return d.commitHash.slice(0, 7);
		if (d.version && !GENERIC_VERSIONS.has(d.version.trim().toLowerCase())) return d.version;
		return '—';
	}

	function whenFor(d: Deployment): string {
		const ts = Date.parse(d.startedAt ?? '');
		return Number.isNaN(ts) ? d.timeAgo || '—' : formatTimeAgo(ts);
	}

	function rowHref(d: Deployment): string {
		if (d.projectId && d.serviceId) {
			return `/projects/${d.projectId}/services/${d.serviceId}?tab=deployments`;
		}
		return '/deployments';
	}
</script>

<LayerCard class={cn('flex flex-col overflow-hidden p-0', className)}>
	<div
		class="flex items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-3"
	>
		<h2 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Recent deployments</h2>
		<button
			type="button"
			onclick={() => goto('/deployments')}
			class="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-xs whitespace-nowrap text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
		>
			View all
			<ArrowRight size={12} />
		</button>
	</div>

	{#if latest.length === 0}
		<div class="p-4">
			<Empty
				size="sm"
				title="No deployments yet"
				description="Triggered deployments appear here."
			/>
		</div>
	{:else}
		<div class="flex flex-col divide-y divide-[var(--border-subtle)]">
			{#each latest as d (d.id)}
				<button
					type="button"
					onclick={() => goto(rowHref(d))}
					class="flex w-full cursor-pointer items-center justify-between gap-3 border-0 bg-[var(--bg-table-row)] px-4 py-3 text-left transition-colors hover:bg-[var(--bg-table-row-hover)]"
				>
					<div class="flex min-w-0 flex-1 items-center gap-2.5">
						<span class={cn('size-2 shrink-0 rounded-full', dotTone(d.status))} aria-hidden="true"
						></span>
						<div class="min-w-0 flex-1">
							<div class="truncate text-[13px] font-medium text-[var(--text-primary)]">
								{d.serviceName || d.projectName || d.serviceId}
							</div>
							{#if d.projectName && d.serviceName && d.projectName !== d.serviceName}
								<div class="truncate text-xs text-[var(--text-tertiary)]">{d.projectName}</div>
							{/if}
						</div>
					</div>
					<div class="flex shrink-0 items-center gap-2.5 tabular-nums">
						<span
							class="rounded-[var(--radius-sm)] bg-[var(--bg-hover)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--text-secondary)]"
						>
							{versionLabel(d)}
						</span>
						<span
							class="min-w-[54px] text-right text-xs whitespace-nowrap text-[var(--text-tertiary)]"
						>
							{whenFor(d)}
						</span>
					</div>
				</button>
			{/each}
		</div>
	{/if}
</LayerCard>
