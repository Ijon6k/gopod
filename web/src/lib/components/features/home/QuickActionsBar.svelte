<script lang="ts">
	import { goto } from '$app/navigation';
	import { Button } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import { ChartLineUp, Cube, Graph, Plus, Stack } from 'phosphor-svelte';
	import type { Container, Server } from '$lib/types';

	interface Props {
		server: Server;
		containers: Container[];
		class?: string;
	}

	let { server, containers, class: className = '' }: Props = $props();

	let runningContainers = $derived(
		typeof server.containersRunning === 'number'
			? server.containersRunning
			: containers.filter((c) => c.status === 'running').length
	);
</script>

<div
	class={cn(
		'flex flex-col gap-2.5 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] px-3 py-2 sm:flex-row sm:items-center sm:justify-between',
		className
	)}
>
	<div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
		<Button
			variant="secondary"
			size="sm"
			class="min-h-[30px] justify-start gap-1.5 text-xs"
			onclick={() => goto('/projects/new')}
		>
			<Plus size={14} />
			New project
		</Button>
		<Button
			variant="secondary"
			size="sm"
			class="min-h-[30px] justify-start gap-1.5 text-xs"
			onclick={() => goto('/templates')}
		>
			<Stack size={14} />
			Browse templates
		</Button>
		<Button
			variant="secondary"
			size="sm"
			class="min-h-[30px] justify-start gap-1.5 text-xs"
			onclick={() => goto('/topology')}
		>
			<Graph size={14} />
			Topology map
		</Button>
		<Button
			variant="secondary"
			size="sm"
			class="min-h-[30px] justify-start gap-1.5 text-xs"
			onclick={() => goto('/monitoring')}
		>
			<ChartLineUp size={14} />
			Monitoring
		</Button>
	</div>

	<a
		href="/runtime/containers"
		class="inline-flex min-h-[28px] shrink-0 items-center gap-1.5 self-start rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] no-underline transition-colors hover:border-[var(--border)] hover:text-[var(--text-primary)] sm:self-auto"
	>
		<Cube size={14} class="text-[var(--status-green)]" />
		<span class="tabular-nums">{runningContainers}</span>
		running container{runningContainers === 1 ? '' : 's'}
	</a>
</div>
