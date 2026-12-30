<script lang="ts">
	import type { Service } from '$lib/types';
	import { Badge, LayerCard } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { splitQuadletText } from '$lib/parsers/quadlet-units';
	import { FileCode, Cube, GitBranch, Network, Plugs, ArrowRight, Key } from 'phosphor-svelte';

	interface Props {
		service: Service;
		onOpenQuadlet?: () => void;
		onOpenContainers?: () => void;
		onOpenEnvironment?: () => void;
	}

	let { service, onOpenQuadlet, onOpenContainers, onOpenEnvironment }: Props = $props();

	let parsedUnits = $derived(splitQuadletText(service.quadletConfig || ''));
	let containerUnits = $derived(parsedUnits.filter((u) => u.name.endsWith('.container')));
	let podUnits = $derived(parsedUnits.filter((u) => u.name.endsWith('.pod')));
	let networkUnits = $derived(parsedUnits.filter((u) => u.name.endsWith('.network')));

	let originLabel = $derived.by(() => {
		if (
			service.sourceType === 'compose' ||
			Boolean(service.composeYaml?.trim()) ||
			Boolean(service.composePath?.trim())
		) {
			return 'Promoted from Compose';
		}
		if (service.sourceType === 'pod' || podUnits.length > 0) return 'Podman Pod Bundle';
		if (service.sourceType === 'database') return 'Database Workload';
		if (service.sourceType === 'git' || Boolean(service.source?.trim())) return 'Git Repository';
		return 'Declarative Quadlet Unit';
	});

	let networkTopologyLabel = $derived.by(() => {
		if (podUnits.length > 0) return 'Shared Pod namespace (.pod)';
		if (networkUnits.length > 0) {
			const firstNet = networkUnits[0].name.replace(/\.network$/, '-net');
			return `Isolated bridge (${firstNet})`;
		}
		return 'Default bridge (gopod-net)';
	});

	let publishedPorts = $derived.by(() => {
		const ports = new Set<string>();
		for (const unit of parsedUnits) {
			for (const line of unit.content.split('\n')) {
				const trimmed = line.trim();
				if (trimmed.toLowerCase().startsWith('publishport=')) {
					const val = trimmed
						.slice('publishport='.length)
						.trim()
						.replace(/^["']|["']$/g, '');
					if (val) ports.add(val);
				}
			}
		}
		return [...ports];
	});

	let gitSourceUrl = $derived((service.githubRepo || service.source || '').trim());
	let unitSummary = $derived.by(() => {
		const parts: string[] = [];
		const cCount = containerUnits.length || (parsedUnits.length === 0 ? 1 : 0);
		if (cCount > 0) parts.push(`${cCount} ${cCount === 1 ? 'container' : 'containers'}`);
		if (podUnits.length > 0) parts.push(`${podUnits.length} pod`);
		if (networkUnits.length > 0) parts.push(`${networkUnits.length} network`);
		return parts.join(' · ') || 'No units generated yet';
	});
</script>

<LayerCard class="w-full shadow-xs">
	<div class="flex flex-col gap-5 p-5">
		<div class="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
			<div class="flex flex-col gap-1">
				<div class="flex flex-wrap items-center gap-2">
					<FileCode size={16} class="text-[var(--accent)]" />
					<h3 class="text-sm font-semibold text-[var(--text-primary)]">Systemd Quadlet Overview</h3>
					<Badge variant="outline">{originLabel}</Badge>
				</div>
				<p class="text-xs text-[var(--text-tertiary)]">
					Declarative Podman units supervised by the host systemd user manager. Edit unit files,
					network aliases, and mounts in the Quadlet tab.
				</p>
			</div>

			<div class="flex flex-wrap items-center gap-2">
				{#if onOpenContainers}
					<Button variant="secondary" size="sm" onclick={onOpenContainers}>
						<Cube size={14} />
						<span>Containers</span>
					</Button>
				{/if}
				{#if onOpenEnvironment}
					<Button variant="secondary" size="sm" onclick={onOpenEnvironment}>
						<Key size={14} />
						<span>Environment</span>
					</Button>
				{/if}
				{#if onOpenQuadlet}
					<Button variant="primary" size="sm" onclick={onOpenQuadlet}>
						<span>Open Quadlet Units</span>
						<ArrowRight size={14} />
					</Button>
				{/if}
			</div>
		</div>

		<div class="grid grid-cols-1 gap-3 md:grid-cols-3">
			<div
				class="flex flex-col gap-1 rounded-lg border border-[var(--border)] bg-[var(--bg-surface)] p-3.5"
			>
				<div class="flex items-center gap-1.5 text-xs font-medium text-[var(--text-tertiary)]">
					<Cube size={14} />
					<span>Managed Units</span>
				</div>
				<div class="text-sm font-semibold text-[var(--text-primary)]">{unitSummary}</div>
			</div>

			<div
				class="flex flex-col gap-1 rounded-lg border border-[var(--border)] bg-[var(--bg-surface)] p-3.5"
			>
				<div class="flex items-center gap-1.5 text-xs font-medium text-[var(--text-tertiary)]">
					<Network size={14} />
					<span>Network Mode</span>
				</div>
				<div
					class="truncate text-xs font-[var(--font-mono)] font-medium text-[var(--text-primary)]"
				>
					{networkTopologyLabel}
				</div>
			</div>

			<div
				class="flex flex-col gap-1 rounded-lg border border-[var(--border)] bg-[var(--bg-surface)] p-3.5"
			>
				<div class="flex items-center gap-1.5 text-xs font-medium text-[var(--text-tertiary)]">
					<Plugs size={14} />
					<span>Published Ports</span>
				</div>
				<div class="flex flex-wrap items-center gap-1.5">
					{#if publishedPorts.length > 0}
						{#each publishedPorts as port (port)}
							<code
								class="rounded bg-[var(--bg-elevated)] px-1.5 py-0.5 text-xs font-[var(--font-mono)] text-[var(--text-primary)]"
							>
								{port}
							</code>
						{/each}
					{:else}
						<span class="text-xs text-[var(--text-tertiary)]">Internal network only</span>
					{/if}
				</div>
			</div>
		</div>

		{#if gitSourceUrl}
			<div
				class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--bg-surface)] px-3.5 py-2.5 text-xs"
			>
				<div class="flex flex-wrap items-center gap-2 text-[var(--text-secondary)]">
					<GitBranch size={14} class="text-[var(--text-tertiary)]" />
					<span class="font-medium text-[var(--text-primary)]">{gitSourceUrl}</span>
					{#if service.branch}
						<Badge variant="outline">{service.branch}</Badge>
					{/if}
					{#if service.composePath}
						<code class="font-[var(--font-mono)] text-[var(--text-tertiary)]">
							{service.composePath}
						</code>
					{/if}
				</div>
				<span class="text-[var(--text-tertiary)]">
					Env variables sync automatically to per-unit <code>.env</code> files on deploy.
				</span>
			</div>
		{/if}
	</div>
</LayerCard>
