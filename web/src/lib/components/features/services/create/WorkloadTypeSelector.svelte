<script lang="ts">
	import type { ServiceType } from '$lib/types';
	import { GitBranch, Database, Stack, FileText, Check } from 'phosphor-svelte';

	export type WorkloadChoice = 'application' | 'quadlet' | 'compose' | 'database';

	interface Props {
		selected: WorkloadChoice;
		onselect: (choice: WorkloadChoice) => void;
	}

	let { selected, onselect }: Props = $props();

	const options = [
		{
			id: 'application' as const,
			title: 'Application',
			description: 'Deploy from Git, container image, or static files.',
			icon: GitBranch
		},
		{
			id: 'compose' as const,
			title: 'Stack',
			description: 'Compose YAML, Kubernetes manifest, or Podman pod.',
			icon: Stack
		},
		{
			id: 'quadlet' as const,
			title: 'Quadlet',
			description: 'Systemd-supervised container unit.',
			icon: FileText
		},
		{
			id: 'database' as const,
			title: 'Database',
			description: 'Managed database with persistent storage.',
			icon: Database
		}
	];

	let active = $derived(options.find((o) => o.id === selected) ?? options[0]);
</script>

<div class="flex flex-col gap-2.5">
	<div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
		{#each options as opt (opt.id)}
			{@const Icon = opt.icon}
			{@const isSelected = selected === opt.id}
			<button
				type="button"
				onclick={() => onselect(opt.id)}
				aria-pressed={isSelected}
				class="group flex min-h-[44px] cursor-pointer items-center gap-2 rounded-[var(--radius-sm)] border px-2.5 py-2 text-left transition-colors {isSelected
					? 'border-[var(--accent)] bg-[var(--accent-muted)] text-[var(--text-primary)]'
					: 'border-[var(--border)] bg-[var(--bg-panel)] text-[var(--text-secondary)] hover:border-[var(--border-hover)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'}"
			>
				<Icon size={16} weight={isSelected ? 'fill' : 'regular'} class="shrink-0" />
				<span class="truncate text-xs font-medium">{opt.title}</span>
				{#if isSelected}
					<Check size={12} weight="bold" class="ml-auto shrink-0 text-[var(--accent)]" />
				{/if}
			</button>
		{/each}
	</div>
	<p class="m-0 text-[11px] leading-relaxed text-[var(--text-tertiary)]">
		{active.description}
	</p>
</div>
