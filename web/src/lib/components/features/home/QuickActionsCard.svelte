<script lang="ts">
	import { goto } from '$app/navigation';
	import { Button, LayerCard } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import { engineLabel } from '$lib/utils/engine';
	import { ChartLineUp, Graph, Plus, Stack } from 'phosphor-svelte';
	import type { Container, Server } from '$lib/types';

	interface Props {
		server: Server;
		containers: Container[];
		projectsCount: number;
		domainsCount: number;
		class?: string;
	}

	let { server, containers, projectsCount, domainsCount, class: className = '' }: Props = $props();

	let runningContainers = $derived(
		typeof server.containersRunning === 'number'
			? server.containersRunning
			: containers.filter((c) => c.status === 'running').length
	);

	let engineMode = $derived(`${engineLabel(server)} · ${server.rootless ? 'Rootless' : 'Root'}`);
</script>

<LayerCard class={cn('flex flex-col overflow-hidden p-0', className)}>
	<div
		class="flex items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-3"
	>
		<h2 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Runtime & quick actions</h2>
	</div>

	<div class="flex flex-col gap-3 p-4">
		<div class="grid grid-cols-2 gap-2.5">
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-3 py-2.5"
			>
				<div class="text-[11px] font-medium text-[var(--text-tertiary)]">Running containers</div>
				<div class="mt-0.5 text-base font-semibold text-[var(--text-primary)] tabular-nums">
					{runningContainers}
				</div>
			</div>
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-3 py-2.5"
			>
				<div class="text-[11px] font-medium text-[var(--text-tertiary)]">Active domains</div>
				<div class="mt-0.5 text-base font-semibold text-[var(--text-primary)] tabular-nums">
					{domainsCount}
				</div>
			</div>
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-3 py-2.5"
			>
				<div class="text-[11px] font-medium text-[var(--text-tertiary)]">Projects</div>
				<div class="mt-0.5 text-base font-semibold text-[var(--text-primary)] tabular-nums">
					{projectsCount}
				</div>
			</div>
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-3 py-2.5"
			>
				<div class="text-[11px] font-medium text-[var(--text-tertiary)]">Engine mode</div>
				<div class="mt-0.5 truncate text-[13px] font-semibold text-[var(--text-primary)]">
					{engineMode}
				</div>
			</div>
		</div>

		<div class="grid grid-cols-2 gap-2">
			<Button
				variant="secondary"
				size="sm"
				class="min-h-[34px] justify-start gap-2 text-xs"
				onclick={() => goto('/projects/new')}
			>
				<Plus size={14} />
				New project
			</Button>
			<Button
				variant="secondary"
				size="sm"
				class="min-h-[34px] justify-start gap-2 text-xs"
				onclick={() => goto('/templates')}
			>
				<Stack size={14} />
				Browse templates
			</Button>
			<Button
				variant="secondary"
				size="sm"
				class="min-h-[34px] justify-start gap-2 text-xs"
				onclick={() => goto('/topology')}
			>
				<Graph size={14} />
				Topology map
			</Button>
			<Button
				variant="secondary"
				size="sm"
				class="min-h-[34px] justify-start gap-2 text-xs"
				onclick={() => goto('/monitoring')}
			>
				<ChartLineUp size={14} />
				Monitoring
			</Button>
		</div>
	</div>
</LayerCard>
