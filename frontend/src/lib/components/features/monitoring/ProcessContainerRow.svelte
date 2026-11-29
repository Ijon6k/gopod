<script lang="ts">
	import type { Container } from '$lib/types';
	import { StatusBadge } from '$lib/components/ui';
	import { Cube } from 'phosphor-svelte';

	interface Props {
		container: Container;
		isTree?: boolean;
		rowIndex?: number;
	}

	let { container: c, isTree = false, rowIndex = 0 }: Props = $props();
</script>

<tr
	class="group border-b border-[var(--border-subtle)] transition-colors hover:bg-[var(--bg-table-row-hover)] {rowIndex %
		2 ===
	1
		? 'bg-[var(--bg-table-row-alt)]'
		: 'bg-[var(--bg-table-row)]'}"
>
	<td class="px-3.5 py-2 align-middle text-[13px] whitespace-nowrap text-[var(--text-primary)]">
		<div class="flex min-w-0 items-center justify-between pr-2">
			{#if isTree}
				<div class="flex min-w-0 items-center gap-2 pl-14">
					<span class="font-mono text-[11px] text-[var(--text-tertiary)] select-none">└─</span>
					<Cube size={15} class="shrink-0 text-[var(--accent)]" />
					<div class="flex min-w-0 items-baseline gap-2">
						<span
							class="truncate font-mono text-[13px] font-medium text-[var(--text-primary)]"
							title={c.name}
						>
							{c.name}
						</span>
						{#if c.serviceName && c.serviceName.includes('(')}
							<span
								class="rounded bg-[var(--accent-muted)] px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--accent)]"
							>
								{c.serviceName.split('(')[1]?.replace(')', '') || ''}
							</span>
						{/if}
						<span
							class="truncate font-mono text-[11px] text-[var(--text-tertiary)]"
							title={c.image}
						>
							{c.image}
						</span>
					</div>
				</div>
			{:else}
				<div class="flex min-w-0 items-center gap-2">
					<Cube size={15} class="shrink-0 text-[var(--accent)]" />
					<div class="flex min-w-0 items-baseline gap-2">
						<span
							class="truncate font-mono text-[13px] font-medium text-[var(--text-primary)]"
							title={c.name}
						>
							{c.name}
						</span>
						<span class="truncate font-mono text-[11px] text-[var(--text-tertiary)]">
							{c.projectName} / {c.serviceName} • {c.image}
						</span>
					</div>
				</div>
			{/if}
		</div>
	</td>

	<td class="px-3.5 py-2 align-middle whitespace-nowrap">
		<StatusBadge status={c.status} size="sm" />
	</td>

	<!-- CPU utilization (numeric only) -->
	<td class="px-3.5 py-2 text-right align-middle font-mono whitespace-nowrap">
		<span class="text-[13px] font-medium text-[var(--text-primary)] tabular-nums">
			{c.cpu.toFixed(1)}%
		</span>
	</td>

	<!-- Memory (usage only, no total limit or bar) -->
	<td class="px-3.5 py-2 text-right align-middle font-mono whitespace-nowrap">
		<span class="text-[13px] font-medium text-[var(--text-primary)] tabular-nums">
			{c.memory} MB
		</span>
	</td>

	<td
		class="px-3.5 py-2 text-right align-middle font-mono text-[13px] whitespace-nowrap text-[var(--text-secondary)] tabular-nums"
	>
		{c.netTx || c.ports || '—'}
	</td>

	<td
		class="px-3.5 py-2 text-center align-middle font-mono text-[13px] whitespace-nowrap text-[var(--text-secondary)] tabular-nums"
	>
		{c.pids || 1}
	</td>
</tr>
