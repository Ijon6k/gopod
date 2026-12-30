<script lang="ts">
	import { goto } from '$app/navigation';
	import { Badge } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { CopyButton, StatusBadge } from '$lib/components/ui';
	import type { DomainRouteTrace } from '../layout/trace';
	import {
		Globe,
		Lock,
		LockOpen,
		ArrowSquareOut,
		Folder,
		Stack,
		Cube,
		ArrowRight
	} from 'phosphor-svelte';
	import type { TopologyNode } from '../types';

	interface Props {
		node: TopologyNode;
		raw?: any;
		trace?: DomainRouteTrace | null;
	}

	let { node, raw, trace }: Props = $props();
	let targetUrl = $derived(`${raw?.tls ? 'https' : 'http'}://${node.title}`);
</script>

<div
	class="flex flex-col gap-2.5 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-3 shadow-2xs"
>
	<div class="flex items-center justify-between text-xs font-semibold text-[var(--text-primary)]">
		<span class="flex items-center gap-1.5">
			<Globe size={14} class="text-[var(--accent)]" />
			<span>Ingress Endpoint</span>
		</span>
		<Badge variant={raw?.tls ? 'success' : 'secondary'} size="sm">
			{#if raw?.tls}
				<span class="inline-flex items-center gap-1"><Lock size={10} /> TLS Active</span>
			{:else}
				<span class="inline-flex items-center gap-1"><LockOpen size={10} /> HTTP Only</span>
			{/if}
		</Badge>
	</div>

	<div
		class="flex items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5"
	>
		<a
			href={targetUrl}
			target="_blank"
			rel="noreferrer"
			class="flex items-center gap-1 truncate font-mono text-xs text-[var(--accent)] hover:underline"
		>
			<span>{targetUrl}</span>
			<ArrowSquareOut size={12} class="shrink-0" />
		</a>
		<CopyButton text={targetUrl} size={13} />
	</div>

	<div class="grid grid-cols-2 gap-2 text-xs text-[var(--text-secondary)]">
		<div
			class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-2"
		>
			<span class="block text-[10px] text-[var(--text-tertiary)]">Upstream Port</span>
			<span class="font-mono text-[var(--text-primary)]">
				:{trace?.containerPort || raw?.containerPort || raw?.proxyPort || 80}
			</span>
		</div>
		<div
			class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-2"
		>
			<span class="block text-[10px] text-[var(--text-tertiary)]">Caddy TLS Gateway</span>
			<span class="font-mono text-[var(--text-primary)]">ports 80, 443</span>
		</div>
	</div>
</div>

<!-- Route Trace: Project -> Service -> Target Container :Port -->
{#if trace}
	<div
		class="flex flex-col gap-2 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-3 shadow-2xs"
	>
		<div class="flex items-center justify-between text-xs font-semibold text-[var(--text-primary)]">
			<span>Route Trace</span>
			<StatusBadge status={trace.liveStatus} size="sm" />
		</div>

		<div class="flex flex-col gap-1.5 text-xs">
			{#if trace.project}
				<button
					type="button"
					onclick={() => goto(`/projects/${trace.project!.id}`)}
					class="flex w-full cursor-pointer items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-left transition-colors hover:border-[var(--accent)]"
				>
					<span class="flex min-w-0 items-center gap-2 text-[var(--text-secondary)]">
						<Folder size={13} class="shrink-0 text-[var(--text-tertiary)]" />
						<span class="text-[11px] text-[var(--text-tertiary)]">Project</span>
					</span>
					<span class="truncate font-medium text-[var(--text-primary)]">{trace.project.name}</span>
				</button>
			{/if}

			{#if trace.service}
				<button
					type="button"
					onclick={() =>
						goto(`/projects/${trace.service!.projectId}/services/${trace.service!.id}`)}
					class="flex w-full cursor-pointer items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-left transition-colors hover:border-[var(--accent)]"
				>
					<span class="flex min-w-0 items-center gap-2 text-[var(--text-secondary)]">
						<Stack size={13} class="shrink-0 text-[var(--accent)]" />
						<span class="text-[11px] text-[var(--text-tertiary)]">Service</span>
					</span>
					<span class="truncate font-medium text-[var(--text-primary)]">{trace.service.name}</span>
				</button>
			{/if}

			<div
				class="flex items-center justify-between gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5"
			>
				<span class="flex min-w-0 items-center gap-2">
					<Cube size={13} class="shrink-0 text-[var(--status-green)]" />
					<span class="text-[11px] text-[var(--text-tertiary)]">Target</span>
				</span>
				<span class="truncate font-mono text-[11.5px] font-medium text-[var(--text-primary)]">
					{trace.targetLabel}:{trace.containerPort}
				</span>
			</div>
		</div>

		{#if trace.service}
			<Button
				variant="secondary"
				size="sm"
				class="mt-0.5 w-full justify-center"
				onclick={() =>
					goto(
						`/projects/${trace.service!.projectId}/services/${trace.service!.id}?tab=containers`
					)}
			>
				<span>Open Service Containers</span>
				<ArrowRight size={13} />
			</Button>
		{/if}
	</div>
{/if}

<div class="mt-2 flex flex-col gap-2">
	<Button
		variant="primary"
		size="sm"
		class="w-full justify-center"
		href={targetUrl}
		external={true}
	>
		<span>Visit Live Site</span>
		<ArrowSquareOut size={13} />
	</Button>
	<Button
		variant="secondary"
		size="sm"
		class="w-full justify-center"
		onclick={() => goto('/networking/domains')}
	>
		<span>Manage Domain Settings</span>
	</Button>
</div>
