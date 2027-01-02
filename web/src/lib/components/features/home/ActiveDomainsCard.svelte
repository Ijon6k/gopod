<script lang="ts">
	import { goto } from '$app/navigation';
	import { Badge, Button, Empty, LayerCard } from '$lib/components/ui';
	import { cn } from '$lib/utils/cn';
	import { getDomainUrl } from '$lib/utils/domain';
	import { ArrowRight, ArrowSquareOut, LockSimple, LockSimpleOpen } from 'phosphor-svelte';
	import type { Domain, Project, Service } from '$lib/types';

	interface Props {
		domains: Domain[];
		projects: Project[];
		services: Service[];
		class?: string;
	}

	let { domains, projects, services, class: className = '' }: Props = $props();

	let projectNames = $derived(new Map(projects.map((p) => [p.id, p.name])));
	let serviceNames = $derived(new Map(services.map((s) => [s.id, s.name])));

	function domainTone(d: Domain): 'green' | 'amber' | 'red' {
		const s = (d.dnsStatus || d.dnsCheck?.status || d.status || '').toLowerCase();
		if (s === 'valid' || s === 'cloudflare' || s === 'local' || s === 'active') return 'green';
		if (s === 'pending' || s === '') return 'amber';
		return 'red';
	}

	let visibleDomains = $derived(
		[...domains]
			.sort((a, b) => {
				const rank = (d: Domain) => {
					const tone = domainTone(d);
					return tone === 'green' ? 0 : tone === 'amber' ? 1 : 2;
				};
				const sr = rank(a) - rank(b);
				if (sr !== 0) return sr;
				if (a.tls !== b.tls) return a.tls ? -1 : 1;
				return a.hostname.localeCompare(b.hostname);
			})
			.slice(0, 6)
	);

	function targetLabel(d: Domain): string {
		const svc = d.serviceName || serviceNames.get(d.serviceId) || '';
		const proj = d.projectName || projectNames.get(d.projectId) || '';
		if (svc && proj) return `${svc} · ${proj}`;
		return svc || proj || 'Unassigned';
	}
</script>

<LayerCard class={cn('flex flex-col overflow-hidden p-0', className)}>
	<div
		class="flex items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-3"
	>
		<div class="flex items-center gap-2">
			<h2 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Active domains</h2>
			<Badge variant="neutral" class="text-[11px] tabular-nums">{domains.length}</Badge>
		</div>
		{#if domains.length > 0}
			<button
				type="button"
				onclick={() => goto('/networking/domains')}
				class="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-xs whitespace-nowrap text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
			>
				View all ({domains.length})
				<ArrowRight size={12} />
			</button>
		{/if}
	</div>

	{#if domains.length === 0}
		<div class="p-4">
			<Empty
				size="sm"
				title="No domains configured"
				description="Route external traffic to your services with automatic HTTPS."
			>
				{#snippet contents()}
					<Button variant="secondary" size="sm" onclick={() => goto('/networking/domains')}>
						Add domain
					</Button>
				{/snippet}
			</Empty>
		</div>
	{:else}
		<div class="flex flex-col divide-y divide-[var(--border-subtle)]">
			{#each visibleDomains as d (d.id)}
				{@const url = getDomainUrl(d)}
				{@const tone = domainTone(d)}
				<div
					class="flex items-center justify-between gap-3 bg-[var(--bg-table-row)] px-4 py-2.5 transition-colors hover:bg-[var(--bg-table-row-hover)]"
				>
					<div class="min-w-0 flex-1">
						<div class="flex items-center gap-2">
							<span
								class={cn(
									'size-1.5 shrink-0 rounded-full',
									tone === 'green'
										? 'bg-[var(--status-green)]'
										: tone === 'amber'
											? 'bg-[var(--status-amber)]'
											: 'bg-[var(--status-red)]'
								)}
								aria-hidden="true"
							></span>
							<a
								href={url}
								target="_blank"
								rel="noopener noreferrer"
								class="inline-flex min-w-0 items-center gap-1 truncate text-[13px] font-medium text-[var(--text-primary)] no-underline hover:text-[var(--accent)]"
							>
								<span class="truncate">{d.hostname}</span>
								<ArrowSquareOut size={12} class="shrink-0 text-[var(--text-muted)]" />
							</a>
						</div>
						<div class="mt-0.5 truncate pl-3.5 text-xs text-[var(--text-tertiary)]">
							{targetLabel(d)}
							{#if d.targetPort || d.containerPort || d.proxyPort}
								· :{d.targetPort || d.containerPort || d.proxyPort}
							{/if}
						</div>
					</div>
					<div class="flex shrink-0 items-center gap-2">
						{#if d.uptime?.status === 'down'}
							<Badge variant="error" class="text-[11px]">Down</Badge>
						{:else if d.uptime?.status === 'up' && d.uptime.latencyMs}
							<span class="text-[11px] text-[var(--text-tertiary)] tabular-nums">
								{d.uptime.latencyMs}ms
							</span>
						{/if}
						<Badge variant={d.tls ? 'success' : 'neutral'} class="gap-1 text-[11px]">
							{#if d.tls}
								<LockSimple size={11} />
								TLS
							{:else}
								<LockSimpleOpen size={11} />
								HTTP
							{/if}
						</Badge>
					</div>
				</div>
			{/each}
		</div>
	{/if}
</LayerCard>
