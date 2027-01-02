<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { Badge, Button, LayerCard } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import { pluralize } from '$lib/utils/format';
	import { ArrowRight, X } from 'phosphor-svelte';
	import {
		loadDismissedIncidents,
		saveDismissedIncidents,
		type HomeIncident
	} from './home-helpers';

	interface Props {
		incidents: HomeIncident[];
		inFlightDeployments?: number;
		class?: string;
	}

	let { incidents, inFlightDeployments = 0, class: className = '' }: Props = $props();

	let dismissed = $state<Set<string>>(new Set());

	onMount(() => {
		dismissed = loadDismissedIncidents();
	});

	let visibleIncidents = $derived(incidents.filter((item) => !dismissed.has(item.fingerprint)));
	let dismissedActiveCount = $derived(incidents.length - visibleIncidents.length);
	let displayed = $derived(visibleIncidents.slice(0, 5));
	let hasCritical = $derived(visibleIncidents.some((item) => item.severity === 'critical'));

	function dismiss(fingerprint: string) {
		const next = new Set(dismissed);
		next.add(fingerprint);
		dismissed = next;
		saveDismissedIncidents(next);
	}

	function resetDismissed() {
		const activeKeys = new Set(incidents.map((item) => item.fingerprint));
		const next = new Set<string>();
		for (const key of dismissed) {
			if (!activeKeys.has(key)) next.add(key);
		}
		dismissed = next;
		saveDismissedIncidents(next);
	}
</script>

{#if visibleIncidents.length === 0}
	<LayerCard class={cn('flex flex-wrap items-center justify-between gap-3 px-4 py-2.5', className)}>
		<div class="flex min-w-0 items-center gap-2.5">
			<span class="size-2 shrink-0 rounded-full bg-[var(--status-green)]" aria-hidden="true"></span>
			<span class="text-[13px] font-medium text-[var(--text-primary)]">
				All systems operational
			</span>
			{#if inFlightDeployments > 0}
				<span class="text-xs text-[var(--text-tertiary)]">
					· {inFlightDeployments}
					{pluralize(inFlightDeployments, 'deployment')} in progress
				</span>
			{/if}
		</div>
		{#if dismissedActiveCount > 0}
			<Button variant="ghost" size="sm" class="min-h-[28px] text-xs" onclick={resetDismissed}>
				Reset dismissed ({dismissedActiveCount})
			</Button>
		{/if}
	</LayerCard>
{:else}
	<LayerCard class={cn('overflow-hidden p-0', className)}>
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-2.5"
		>
			<div class="flex items-center gap-2">
				<span
					class={cn(
						'size-2 shrink-0 rounded-full',
						hasCritical ? 'bg-[var(--status-red)]' : 'bg-[var(--status-amber)]'
					)}
					aria-hidden="true"
				></span>
				<h2 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">Needs attention</h2>
				<Badge variant={hasCritical ? 'error' : 'warning'} class="text-[11px] tabular-nums">
					{visibleIncidents.length}
				</Badge>
			</div>
			<div class="flex items-center gap-2">
				{#if dismissedActiveCount > 0}
					<Button variant="ghost" size="sm" class="min-h-[28px] text-xs" onclick={resetDismissed}>
						Reset dismissed ({dismissedActiveCount})
					</Button>
				{/if}
				{#if visibleIncidents.length > 5}
					<button
						type="button"
						onclick={() => goto('/deployments')}
						class="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
					>
						+{visibleIncidents.length - 5} more
						<ArrowRight size={12} />
					</button>
				{/if}
			</div>
		</div>

		<div class="divide-y divide-[var(--border-subtle)]">
			{#each displayed as item (item.fingerprint)}
				<div
					class="flex flex-col gap-2 bg-[var(--bg-table-row)] px-4 py-2.5 transition-colors hover:bg-[var(--bg-table-row-hover)] sm:flex-row sm:items-center sm:justify-between sm:gap-3"
				>
					<div class="flex min-w-0 flex-1 items-start gap-2.5">
						<span
							class={cn(
								'mt-1.5 size-2 shrink-0 rounded-full',
								item.severity === 'critical' ? 'bg-[var(--status-red)]' : 'bg-[var(--status-amber)]'
							)}
							aria-hidden="true"
						></span>
						<div class="min-w-0 flex-1">
							<div class="flex flex-wrap items-center gap-2">
								<span class="truncate text-[13px] font-medium text-[var(--text-primary)]">
									{item.title}
								</span>
								<Badge
									variant={item.severity === 'critical' ? 'error' : 'warning'}
									class="text-[11px]"
								>
									{item.badgeLabel}
								</Badge>
							</div>
							<p class="m-0 mt-0.5 truncate text-xs text-[var(--text-tertiary)]">
								{item.detail}
							</p>
						</div>
					</div>
					<div class="flex shrink-0 items-center justify-end gap-1 pl-4 sm:pl-0">
						<Button
							variant="ghost"
							size="sm"
							class="min-h-[28px] text-xs"
							onclick={() => goto(item.href)}
						>
							{item.actionLabel}
						</Button>
						<Button
							variant="ghost"
							size="sm"
							class="min-h-[28px] min-w-[28px] p-1.5 text-[var(--text-tertiary)] hover:text-[var(--text-primary)]"
							onclick={() => dismiss(item.fingerprint)}
							aria-label={`Dismiss ${item.title}`}
							title="Dismiss incident"
						>
							<X size={14} />
						</Button>
					</div>
				</div>
			{/each}
		</div>
	</LayerCard>
{/if}
