<script lang="ts">
	import { dataStore } from '$lib/stores/data.svelte';
	import { engineLabel, engineVersionLabel } from '$lib/utils/engine';
	import { Cpu, HardDrive, Gauge, ShieldCheck, Pulse } from 'phosphor-svelte';
	import { isActive, isStopped, managedContainers } from './processManagerHelpers';

	interface Props {
		activeTab?: string;
		onSelectTab?: (tab: 'tree' | 'system' | 'storage' | 'charts') => void;
	}

	let { activeTab = '', onSelectTab }: Props = $props();

	let server = $derived(dataStore.server);
	let containers = $derived(dataStore.containers);

	let workloads = $derived(managedContainers(containers));
	let activeContainers = $derived(workloads.filter(isActive).length);
	let stoppedContainers = $derived(workloads.filter(isStopped).length);
	let failedContainers = $derived(workloads.filter((c) => c.status === 'failed').length);

	const memPercent = $derived(((server.memoryUsed / (server.memory || 1)) * 100).toFixed(0));
	const swapPercent = $derived.by(() => {
		const totalBytesGB = server.swapTotal ?? 0;
		const usedMB = server.swapUsed ?? 0;
		if (totalBytesGB <= 0) return 0;
		const totalMB = totalBytesGB * 1024;
		return Math.min(100, Math.max(0, (usedMB / totalMB) * 100));
	});
	const diskPercent = $derived(((server.storageUsed / (server.storage || 1)) * 100).toFixed(0));
</script>

<div class="flex w-full flex-col gap-3">
	<!-- Top Host Overview Grid -->
	<div class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 lg:grid-cols-4">
		<!-- 1. vCPU Cores -->
		<div
			class="flex flex-col justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-4"
		>
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">CPU Utilization</span>
				<div class="rounded bg-[var(--accent-muted)] p-1 text-[var(--accent)]">
					<Cpu size={15} />
				</div>
			</div>

			<div class="flex items-baseline justify-between gap-2">
				<strong
					class="text-2xl font-[var(--font-mono)] font-semibold text-[var(--text-primary)] tabular-nums"
				>
					{server.cpuUsage.toFixed(1)}%
				</strong>
				<span class="text-[11px] text-[var(--text-tertiary)] tabular-nums">
					{server.vcpu} vCPUs
				</span>
			</div>

			<!-- Mini Progress bar -->
			<div class="h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-surface)]">
				<div
					class="h-full rounded-full bg-[var(--accent)] transition-[width] duration-300"
					style="width: {server.cpuUsage}%;"
				></div>
			</div>

			<div
				class="flex items-center justify-between border-t border-[var(--border-subtle)] pt-1 text-[10.5px] text-[var(--text-tertiary)]"
			>
				<span>
					Load: <span class="font-mono text-[var(--text-secondary)]">
						{server.cpuUsage.toFixed(1)}% ({(server.cpuUsage / (server.vcpu || 1)).toFixed(1)}% /
						core)
					</span>
				</span>
				<span
					class="{server.cpuUsage > 80
						? 'text-[var(--status-red)]'
						: server.cpuUsage > 50
							? 'text-[var(--status-amber)]'
							: 'text-[var(--status-green)]'} font-medium"
				>
					{server.cpuUsage > 80 ? 'High' : server.cpuUsage > 50 ? 'Moderate' : 'Optimal'}
				</span>
			</div>
		</div>

		<!-- 2. Memory RAM -->
		<div
			class="flex flex-col justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-4"
		>
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Memory (RAM)</span>
				<div
					class="rounded p-1 {Number(memPercent) > 85
						? 'bg-[var(--status-red-muted)] text-[var(--status-red)]'
						: Number(memPercent) > 70
							? 'bg-[var(--status-amber-muted)] text-[var(--status-amber)]'
							: 'bg-[var(--status-green-muted)] text-[var(--status-green)]'}"
				>
					<Gauge size={15} />
				</div>
			</div>

			<div class="flex items-baseline justify-between gap-2">
				<strong
					class="text-2xl font-[var(--font-mono)] font-semibold text-[var(--text-primary)] tabular-nums"
				>
					{server.memoryUsed.toFixed(1)}
					<span class="text-xs font-normal text-[var(--text-tertiary)]">/ {server.memory} GB</span>
				</strong>
				<span class="text-[11px] font-[var(--font-mono)] text-[var(--text-secondary)] tabular-nums">
					{memPercent}%
				</span>
			</div>

			<!-- Memory Progress bar -->
			<div class="h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-surface)]">
				<div
					class="h-full rounded-full transition-[width] duration-300 {Number(memPercent) > 85
						? 'bg-[var(--status-red)]'
						: Number(memPercent) > 70
							? 'bg-[var(--status-amber)]'
							: 'bg-[var(--status-green)]'}"
					style="width: {memPercent}%;"
				></div>
			</div>

			<!-- Swap usage: thinner secondary bar below RAM -->
			{#if server.swapTotal != null && server.swapTotal > 0}
				<div
					class="flex flex-col gap-0.5"
					title="Swap usage"
					role="progressbar"
					aria-label="Swap usage"
					aria-valuemin="0"
					aria-valuemax="100"
					aria-valuenow={Math.round(swapPercent)}
				>
					<div class="h-1 w-full overflow-hidden rounded-full bg-[var(--bg-surface)]">
						<div
							class="h-full rounded-full bg-[var(--status-blue)] transition-[width] duration-300"
							style="width: {swapPercent}%;"
						></div>
					</div>
				</div>
			{/if}

			<div
				class="flex items-center justify-between border-t border-[var(--border-subtle)] pt-1 text-[10.5px] text-[var(--text-tertiary)]"
			>
				<span>
					Available: {server.memoryAvailable != null
						? server.memoryAvailable.toFixed(1)
						: (server.memory - server.memoryUsed).toFixed(1)} GB
				</span>
				<span>
					Swap: {server.swapUsed != null && server.swapUsed > 0
						? `${server.swapUsed.toFixed(0)} MB`
						: '0 MB'} used
				</span>
			</div>
		</div>

		<!-- 3. Disk Storage -->
		<button
			type="button"
			onclick={() => onSelectTab?.('storage')}
			class="group flex cursor-pointer flex-col justify-between gap-3 rounded-[var(--radius-card)] border bg-[var(--bg-panel)] p-4 text-left {activeTab ===
			'storage'
				? 'border-[var(--accent)] ring-1 ring-[var(--accent)]/30'
				: 'border-[var(--border)] hover:border-[var(--status-amber)]/60'}"
			title="Click to view detailed storage analysis & prune"
		>
			<div class="flex w-full items-center justify-between">
				<span
					class="text-xs font-medium text-[var(--text-secondary)] group-hover:text-[var(--text-primary)]"
				>
					Root Storage
				</span>
				<div class="rounded bg-[var(--status-amber-muted)] p-1 text-[var(--status-amber)]">
					<HardDrive size={15} />
				</div>
			</div>

			<div class="flex w-full items-baseline justify-between gap-2">
				<strong
					class="text-2xl font-[var(--font-mono)] font-semibold text-[var(--text-primary)] tabular-nums"
				>
					{server.storageUsed.toFixed(1)}
					<span class="text-xs font-normal text-[var(--text-tertiary)]">/ {server.storage} GB</span>
				</strong>
				<span class="text-[11px] font-[var(--font-mono)] text-[var(--text-secondary)] tabular-nums">
					{diskPercent}%
				</span>
			</div>

			<!-- Storage Progress bar -->
			<div class="h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-surface)]">
				<div
					class="h-full rounded-full bg-[var(--status-amber)] transition-[width] duration-300"
					style="width: {diskPercent}%;"
				></div>
			</div>

			<div
				class="flex w-full items-center justify-between border-t border-[var(--border-subtle)] pt-1 text-[10.5px] text-[var(--text-tertiary)]"
			>
				<span>Free: {(server.storage - server.storageUsed).toFixed(1)} GB</span>
				<span class="text-[var(--accent)] group-hover:underline">Analyze & Prune →</span>
			</div>
		</button>

		<!-- 4. Workloads & Engine Health -->
		<div
			class="flex flex-col justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-4"
		>
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Workloads & Health</span>
				<div class="rounded bg-[var(--accent-muted)] p-1 text-[var(--accent)]">
					<Pulse size={15} />
				</div>
			</div>

			<div class="flex items-baseline justify-between gap-2">
				<strong
					class="text-2xl font-[var(--font-mono)] font-semibold text-[var(--text-primary)] tabular-nums"
				>
					{activeContainers}
					<span class="text-xs font-normal text-[var(--text-tertiary)]">active</span>
				</strong>
				{#if failedContainers > 0}
					<span class="text-[11px] font-medium text-[var(--status-red)] tabular-nums">
						{failedContainers} failed
					</span>
				{:else if stoppedContainers > 0}
					<span class="text-[11px] font-medium text-[var(--status-amber)] tabular-nums">
						{stoppedContainers} stopped
					</span>
				{:else}
					<span class="text-[11px] font-medium text-[var(--status-green)]"> All healthy </span>
				{/if}
			</div>

			<div class="flex items-center gap-1.5 text-[11px]">
				<span class="h-2 w-2 shrink-0 rounded-full bg-[var(--status-green)]"></span>
				<span class="truncate text-[var(--text-secondary)]">
					{engineLabel(server)} v{engineVersionLabel(server)} ({server.rootless
						? 'Rootless'
						: 'Root'})
				</span>
			</div>

			<div
				class="flex items-center justify-between border-t border-[var(--border-subtle)] pt-1 text-[10.5px] text-[var(--text-tertiary)]"
			>
				{#if server.uptime}
					<span>Uptime: {server.uptime}</span>
				{/if}
				<span class="font-[var(--font-mono)]">{server.kernel.split('-')[0]}</span>
			</div>
		</div>
	</div>
</div>
