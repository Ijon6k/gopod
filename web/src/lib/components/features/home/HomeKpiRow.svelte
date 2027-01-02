<script lang="ts">
	import { goto } from '$app/navigation';
	import { LayerCard } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import type { Server, TimeSeriesPoint } from '$lib/types';
	import MicroSparkline from './MicroSparkline.svelte';

	interface Props {
		server: Server;
		runningServices: number;
		totalServices: number;
		degradedServices: number;
		cpuHistory: TimeSeriesPoint[];
		memoryHistory: TimeSeriesPoint[];
		storageHistory: TimeSeriesPoint[];
		class?: string;
	}

	let {
		server,
		runningServices,
		totalServices,
		degradedServices,
		cpuHistory,
		memoryHistory,
		storageHistory,
		class: className = ''
	}: Props = $props();

	let memoryPct = $derived(
		server.memory > 0 ? Math.min(100, (server.memoryUsed / server.memory) * 100) : 0
	);
	let storagePct = $derived(
		server.storage > 0 ? Math.min(100, (server.storageUsed / server.storage) * 100) : 0
	);

	function loadTone(pct: number): 'green' | 'amber' | 'red' {
		if (pct > 85) return 'red';
		if (pct > 60) return 'amber';
		return 'green';
	}

	let hasStorageSeries = $derived(storageHistory.length >= 2);
</script>

<div class={cn('grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4', className)}>
	<LayerCard class="p-0 transition-colors hover:border-[var(--text-muted)]">
		<button
			type="button"
			onclick={() => goto('/projects')}
			class="flex h-full w-full cursor-pointer flex-col justify-between gap-2 border-0 bg-transparent p-4 text-left"
			aria-label="Open projects overview"
		>
			<div class="flex items-center justify-between gap-2">
				<span class="text-xs font-medium text-[var(--text-tertiary)]">Active Services</span>
				<span
					class={cn(
						'size-2 rounded-full',
						degradedServices > 0 ? 'bg-[var(--status-amber)]' : 'bg-[var(--status-green)]'
					)}
					aria-hidden="true"
				></span>
			</div>
			<div class="flex items-end justify-between gap-3">
				<div class="min-w-0">
					<div
						class="text-2xl font-semibold tracking-tight text-[var(--text-primary)] tabular-nums"
					>
						{runningServices}
						<span class="text-base font-normal text-[var(--text-muted)]">/ {totalServices}</span>
					</div>
					<div
						class={cn(
							'mt-0.5 truncate text-xs tabular-nums',
							degradedServices > 0 ? 'text-[var(--status-amber)]' : 'text-[var(--text-tertiary)]'
						)}
					>
						{#if degradedServices > 0}
							{degradedServices} need attention
						{:else if typeof server.containersRunning === 'number'}
							{server.containersRunning} containers running
						{:else}
							All tracked services
						{/if}
					</div>
				</div>
			</div>
		</button>
	</LayerCard>

	<LayerCard class="p-0 transition-colors hover:border-[var(--text-muted)]">
		<button
			type="button"
			onclick={() => goto('/monitoring')}
			class="flex h-full w-full cursor-pointer flex-col justify-between gap-2 border-0 bg-transparent p-4 text-left"
			aria-label="Open CPU monitoring"
		>
			<span class="text-xs font-medium text-[var(--text-tertiary)]">CPU Usage</span>
			<div class="flex items-end justify-between gap-3">
				<div class="min-w-0">
					<div
						class="text-2xl font-semibold tracking-tight text-[var(--text-primary)] tabular-nums"
					>
						{server.cpuUsage.toFixed(1)}%
					</div>
					<div class="mt-0.5 truncate text-xs text-[var(--text-tertiary)] tabular-nums">
						{server.vcpu} vCPUs
					</div>
				</div>
				<MicroSparkline points={cpuHistory} tone={loadTone(server.cpuUsage)} />
			</div>
		</button>
	</LayerCard>

	<LayerCard class="p-0 transition-colors hover:border-[var(--text-muted)]">
		<button
			type="button"
			onclick={() => goto('/monitoring')}
			class="flex h-full w-full cursor-pointer flex-col justify-between gap-2 border-0 bg-transparent p-4 text-left"
			aria-label="Open memory monitoring"
		>
			<span class="text-xs font-medium text-[var(--text-tertiary)]">Memory</span>
			<div class="flex items-end justify-between gap-3">
				<div class="min-w-0">
					<div
						class="text-2xl font-semibold tracking-tight text-[var(--text-primary)] tabular-nums"
					>
						{memoryPct.toFixed(0)}%
					</div>
					<div class="mt-0.5 truncate text-xs text-[var(--text-tertiary)] tabular-nums">
						{server.memoryUsed.toFixed(1)} / {server.memory.toFixed(0)} GB
					</div>
				</div>
				<MicroSparkline points={memoryHistory} tone={loadTone(memoryPct)} />
			</div>
		</button>
	</LayerCard>

	<LayerCard class="p-0 transition-colors hover:border-[var(--text-muted)]">
		<button
			type="button"
			onclick={() => goto('/monitoring')}
			class="flex h-full w-full cursor-pointer flex-col justify-between gap-2 border-0 bg-transparent p-4 text-left"
			aria-label="Open storage monitoring"
		>
			<span class="text-xs font-medium text-[var(--text-tertiary)]">Storage</span>
			<div class="flex items-end justify-between gap-3">
				<div class="min-w-0">
					<div
						class="text-2xl font-semibold tracking-tight text-[var(--text-primary)] tabular-nums"
					>
						{storagePct.toFixed(0)}%
					</div>
					<div class="mt-0.5 truncate text-xs text-[var(--text-tertiary)] tabular-nums">
						{server.storageUsed.toFixed(1)} / {server.storage.toFixed(0)} GB
					</div>
				</div>
				{#if hasStorageSeries}
					<MicroSparkline points={storageHistory} tone={loadTone(storagePct)} />
				{:else}
					<div
						class="mb-1 h-1.5 w-[72px] shrink-0 overflow-hidden rounded-full bg-[var(--bg-hover)]"
						aria-hidden="true"
					>
						<div
							class={cn(
								'h-full rounded-full transition-all',
								storagePct > 85
									? 'bg-[var(--status-red)]'
									: storagePct > 60
										? 'bg-[var(--status-amber)]'
										: 'bg-[var(--status-green)]'
							)}
							style={`width: ${storagePct.toFixed(1)}%`}
						></div>
					</div>
				{/if}
			</div>
		</button>
	</LayerCard>
</div>
